package appcore

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"finex/internal/categorize"
	"finex/internal/ingest"
	"finex/internal/ledger"
	"finex/internal/money"
	"finex/internal/statement"
)

// maxExtract is how many files AddFiles prepares at once; pdftotext is the slow step.
const maxExtract = 4

// Choice is an account the user can pick for a statement.
type Choice struct{ ID, Wallet string }

// StatementView is one statement of a file, as the files screen shows it.
type StatementView struct {
	Index      int
	Account    string // identifier read from the file
	AccountID  string
	Candidates []Choice
	From, To   string // YYYY-MM-DD or ""
	IDMethod   string
	Rows       int
	Opening    string // amountText, "" when not printed
	Closing    string
	// In and Out sum the positive and negative rows (Out is negative);
	// InRows and OutRows count them, and a zero row counts in neither.
	In, Out         string
	InRows, OutRows int
	// RowsSum is Opening + Σ rows, "" without Opening. OffBy is
	// |RowsSum − Closing|, "" when either is missing or they agree.
	// Display only: Problems decides red.
	RowsSum, OffBy string
	Problems       []string
	Refused        string
	NeedsPeriod    bool
}

// FileView is one file in the files list. ID names the list entry for as long
// as it is in it, and is "" for a view Go doesn't keep: a repeat of a file
// already in the list. SHA is "" for a file that was never read.
type FileView struct {
	ID                string
	SHA, Name, Parser string // Parser: "<Institution> <Format>"
	// Status is duplicate, unsupported, error, needs-account, needs-period,
	// refused, red, balanced or committed.
	Status     string
	Message    string
	Statements []StatementView
	// Set when committed. Categorized counts rows across the whole ledger.
	New, AlreadyKnown, Categorized int
}

// StatementEdit is the user's account pick and period for one statement.
type StatementEdit struct {
	Index               int
	AccountID, From, To string
}

// fileEntry is one file in the list. The preview never leaves Go. src is where
// the file was read from, so a failed one can be read again.
type fileEntry struct {
	preview ingest.Preview
	view    FileView
	src     source
}

// set stores p and its fresh view, keeping the entry's name and ID.
func (e *fileEntry) set(c *Core, p ingest.Preview, accounts []ledger.Account) {
	name, id := e.view.Name, e.view.ID
	e.preview, e.view = p, c.fileView(p, accounts)
	e.view.Name, e.view.ID = name, id
}

// entry finds the file with that SHA; an empty SHA matches nothing. The caller holds c.mu.
func (c *Core) entry(sha string) (int, *fileEntry) {
	return c.find(sha, func(e *fileEntry) string { return e.view.SHA })
}

// entryByID finds the entry with that ID; an empty ID matches nothing. The caller holds c.mu.
func (c *Core) entryByID(id string) (int, *fileEntry) {
	return c.find(id, func(e *fileEntry) string { return e.view.ID })
}

func (c *Core) find(key string, of func(*fileEntry) string) (int, *fileEntry) {
	i := slices.IndexFunc(c.files, func(e *fileEntry) bool { return key != "" && of(e) == key })
	if i < 0 {
		return -1, nil
	}
	return i, c.files[i]
}

// newID returns an ID no entry has had. The caller holds c.mu.
func (c *Core) newID() string {
	c.lastID++
	return "f" + strconv.Itoa(c.lastID)
}

// prepare runs the parsers over f and returns the preview with its view,
// named name (a zip entry shows "<zip> › <entry>") and numbered id.
func (c *Core) prepare(f statement.File, name, id string, accounts []ledger.Account) (ingest.Preview, FileView) {
	p := ingest.Prepare(c.reg, c.led, f)
	v := c.fileView(p, accounts)
	v.Name, v.ID = name, id
	return p, v
}

// AddFiles reads and prepares the files at paths, at most maxExtract at a
// time, and adds them to the list. A .zip is opened in memory and each file in
// it is added as if it had been dropped. It emits "file:prepared" with each
// view as it is ready and returns the views in paths' order, a zip's files in
// its entry order.
func (c *Core) AddFiles(paths []string) []FileView {
	c.mu.Lock()
	defer c.mu.Unlock()
	var items []intake
	for _, p := range paths {
		items = append(items, c.intake(p)...)
	}
	views := make([]FileView, len(items))
	previews := make([]ingest.Preview, len(items))
	// Every view with an ID is kept, failed ones too, so they can be retried.
	defer func() {
		for i, v := range views {
			if v.ID == "" {
				continue
			}
			e := &fileEntry{previews[i], v, items[i].src}
			if j, _ := c.entry(v.SHA); j >= 0 {
				c.files[j] = e // the committed entry of a re-drop
			} else {
				c.files = append(c.files, e)
			}
		}
	}()
	done := func(i int, v FileView) {
		views[i] = v
		c.emit("file:prepared", v)
	}
	fail := func(i int, id, msg string) {
		v := errView(items[i].name, msg)
		v.ID = id
		done(i, v)
	}
	if err := c.ready(); err != nil {
		for i := range items {
			fail(i, c.newID(), err.Error())
		}
		return views
	}

	// A committed entry doesn't block a re-drop: Prepare asks the ledger.
	seen := map[string]string{} // SHA -> name, pending or earlier in this drop
	for _, e := range c.files {
		if e.view.Status != "committed" {
			seen[e.view.SHA] = e.view.Name
		}
	}
	type job struct {
		i  int
		id string
		f  statement.File
	}
	var jobs []job
	for i, it := range items {
		if it.err != "" {
			fail(i, c.newID(), it.err)
			continue
		}
		v := FileView{Name: it.name, Statements: []StatementView{}}
		sha := ledger.FileSHA(it.data)
		if first, ok := seen[sha]; ok {
			v.Status, v.Message = "duplicate", fmt.Sprintf("The same file is already in the list, as %q.", first)
			done(i, v)
			continue
		}
		seen[sha] = v.Name
		jobs = append(jobs, job{i, c.newID(), statement.NewFile(it.file, it.data, c.cfg.PDF)})
	}
	if len(jobs) == 0 {
		return views
	}
	accounts, err := c.led.Accounts()
	if err != nil {
		msg := c.fail("add files", err).Error()
		for _, j := range jobs {
			fail(j.i, j.id, msg)
		}
		return views
	}

	ch := make(chan job)
	var wg sync.WaitGroup
	for range min(maxExtract, len(jobs)) {
		wg.Go(func() {
			for j := range ch {
				previews[j.i], views[j.i] = c.prepare(j.f, items[j.i].name, j.id, accounts)
				c.emit("file:prepared", views[j.i])
			}
		})
	}
	for _, j := range jobs {
		ch <- j
	}
	close(ch)
	wg.Wait()
	return views
}

// errView is the view of a file that could not be prepared.
func errView(name, msg string) FileView {
	return FileView{Name: name, Status: "error", Message: msg, Statements: []StatementView{}}
}

// readFile reads a dropped path; a folder is refused.
func (c *Core) readFile(path string) ([]byte, error) {
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return nil, errors.New("This is a folder. Drop the files inside it instead.")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		c.fail("read file", err)
		return nil, errors.New("This file can't be read.")
	}
	return data, nil
}

// fileView builds the page's view of p; accounts give the candidates' wallets.
func (c *Core) fileView(p ingest.Preview, accounts []ledger.Account) FileView {
	v := FileView{SHA: p.SHA, Name: p.Name, Statements: []StatementView{}}
	if parser, ok := c.reg.ByID(p.ParserID); ok {
		v.Parser = parser.Institution + " " + parser.Format
	}
	switch {
	case p.Duplicate != nil:
		v.Status, v.Message = "duplicate", fmt.Sprintf("This file is already in the ledger, as %q.", p.Duplicate.Name)
		return v
	case p.Unsupported != "":
		v.Status, v.Message = "unsupported", sentence(errors.New(p.Unsupported)).Error()
		return v
	case p.Err != "":
		v.Status, v.Message = "error", c.fail("prepare "+p.ParserID, errors.New(p.Err)).Error()
		return v
	}
	wallets := map[string]string{}
	for _, a := range accounts {
		wallets[a.ID] = a.Wallet
	}
	for i, pl := range p.Statements {
		sv := StatementView{Index: i, Account: pl.St.Account, AccountID: pl.AccountID, Candidates: []Choice{},
			From: day(pl.St.From), To: day(pl.St.To), IDMethod: pl.St.IDMethod, Rows: len(pl.St.Txns),
			Problems: append([]string{}, pl.Problems...), Refused: pl.Refused, NeedsPeriod: pl.NeedsPeriod}
		for _, id := range pl.Candidates {
			if w, ok := wallets[id]; ok {
				sv.Candidates = append(sv.Candidates, Choice{id, w})
			}
		}
		if err := statementSums(&sv, pl.St); err != nil {
			v.Status, v.Message = "error", sentence(err).Error()
			return v
		}
		v.Statements = append(v.Statements, sv)
	}
	v.Status, v.Message = fileStatus(v.Statements)
	return v
}

// fileStatus is the first status that applies, with its message.
func fileStatus(sts []StatementView) (string, string) {
	has := func(f func(StatementView) bool) bool { return slices.ContainsFunc(sts, f) }
	switch {
	case len(sts) == 0:
		return "balanced", "No transactions in this file."
	case has(func(s StatementView) bool { return s.AccountID == "" }):
		return "needs-account", "Pick the account for each statement."
	case has(func(s StatementView) bool { return s.From == "" || s.To == "" }):
		return "needs-period", "Set the period of each statement."
	case has(func(s StatementView) bool { return s.Refused != "" }):
		return "refused", "A statement can't be added. The reason is shown with it."
	case has(func(s StatementView) bool { return len(s.Problems) > 0 }):
		return "red", "The balances don't add up. You can still commit it; its wallet stays red until you accept it."
	}
	return "balanced", ""
}

func day(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.DateOnly)
}

// statementSums fills sv's balances and the sums of st's rows.
func statementSums(sv *StatementView, st statement.Statement) error {
	text, err := currencyText(st.Currency)
	if err != nil {
		return err
	}
	in, out := st.Flow()
	for _, x := range st.Txns {
		switch {
		case x.Amount > 0:
			sv.InRows++
		case x.Amount < 0:
			sv.OutRows++
		}
	}
	sv.Opening, sv.Closing, sv.RowsSum, sv.OffBy = statementFigures(st.Opening, st.Closing, in+out, text)
	sv.In, sv.Out = text(in), text(out)
	return nil
}

// rowsSumOffBy returns Opening + rows, and its absolute difference from
// Closing. rowsSum is nil without an opening; offBy is nil without a closing
// or when the two agree.
func rowsSumOffBy(opening, closing *money.Minor, rows money.Minor) (rowsSum, offBy *money.Minor) {
	if opening == nil {
		return nil, nil
	}
	s := *opening + rows
	rowsSum = &s
	if closing != nil && s != *closing {
		d := max(s-*closing, *closing-s)
		offBy = &d
	}
	return rowsSum, offBy
}

// EditFile applies the page's edits to the stored preview and re-checks it.
func (c *Core) EditFile(sha string, edits []StatementEdit) (FileView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ready(); err != nil {
		return FileView{}, err
	}
	_, e := c.entry(sha)
	if e == nil {
		return FileView{}, errors.New("This file isn't in the list.")
	}
	switch e.view.Status {
	case "committed", "duplicate", "unsupported", "error":
		return FileView{}, errors.New("Only a file waiting to be committed can be edited.")
	}
	p := e.preview
	p.Statements = slices.Clone(p.Statements)
	for _, ed := range edits {
		if ed.Index < 0 || ed.Index >= len(p.Statements) {
			return FileView{}, fmt.Errorf("This file has no statement %d.", ed.Index+1)
		}
		pl := &p.Statements[ed.Index]
		from, err := editDate(ed.From, pl.St.From, pl.NeedsPeriod)
		if err != nil {
			return FileView{}, fmt.Errorf("Statement %d: %w", ed.Index+1, err)
		}
		to, err := editDate(ed.To, pl.St.To, pl.NeedsPeriod)
		if err != nil {
			return FileView{}, fmt.Errorf("Statement %d: %w", ed.Index+1, err)
		}
		if !from.IsZero() && !to.IsZero() && from.After(to) {
			return FileView{}, fmt.Errorf("Statement %d: the period ends before it starts.", ed.Index+1)
		}
		pl.AccountID, pl.St.From, pl.St.To = strings.TrimSpace(ed.AccountID), from, to
	}
	p = ingest.Revise(c.reg, c.led, p)
	if p.Err != "" {
		return FileView{}, c.fail("revise file", errors.New(p.Err))
	}
	accounts, err := c.led.Accounts()
	if err != nil {
		return FileView{}, c.fail("edit file", err)
	}
	e.set(c, p, accounts)
	return e.view, nil
}

// editDate parses a period date the user set. A period the parser read
// can't be changed, so text must then be "" or that date.
func editDate(text string, have time.Time, editable bool) (time.Time, error) {
	text = strings.TrimSpace(text)
	if !editable {
		if text == "" || text == day(have) {
			return have, nil
		}
		return have, errors.New("the period comes from the file and can't be changed.")
	}
	if text == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.DateOnly, text)
	if err != nil {
		return time.Time{}, fmt.Errorf("%q isn't a date like 2024-01-31.", text)
	}
	return t, nil
}

// CommitFile stores a red or balanced file, then runs the saved rules and the
// automatic pairing over the ledger, all in one transaction. An error means
// nothing was stored and the file can be committed again.
func (c *Core) CommitFile(sha string) (FileView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ready(); err != nil {
		return FileView{}, err
	}
	_, e := c.entry(sha)
	if e == nil {
		return FileView{}, errors.New("This file isn't in the list.")
	}
	if s := e.view.Status; s != "red" && s != "balanced" {
		return FileView{}, errors.New("Only a balanced or red file can be committed.")
	}
	var res ledger.IngestResult
	var n, paired int
	err := c.atomic(func() error {
		var err error
		if res, err = ingest.Commit(c.reg, c.led, e.preview, c.cfg.Now()); err != nil {
			return err
		}
		if n, err = categorize.ApplyRules(c.led); err != nil {
			return notSaved("the rules couldn't run", err)
		}
		paired, err = c.pairAll()
		return err
	})
	if err != nil {
		return FileView{}, c.fail("commit file", err)
	}
	v := &e.view
	v.Status, v.New, v.AlreadyKnown, v.Categorized = "committed", res.New, res.AlreadyKnown, n
	v.Message = fmt.Sprintf("New rows: %d, already stored: %d, categorized by rules: %d, paired as transfers: %d.", res.New, res.AlreadyKnown, n, paired)
	return *v, nil
}

// DiscardFile removes the entry with that ID from the list. It writes nothing to the ledger.
func (c *Core) DiscardFile(id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ready(); err != nil {
		return err
	}
	i, _ := c.entryByID(id)
	if i < 0 {
		return errors.New("This file isn't in the list.")
	}
	c.files = slices.Delete(c.files, i, i+1)
	return nil
}

// PendingFiles returns the list, in drop order. Files not yet settled are
// revised first, so accounts added or changed since the drop show up.
func (c *Core) PendingFiles() []FileView {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ready() == nil {
		c.reviseFiles()
	}
	out := make([]FileView, 0, len(c.files))
	for _, e := range c.files {
		out = append(out, e.view)
	}
	return out
}

// reviseFiles re-checks every unsettled entry against the ledger. An entry
// whose revise fails keeps its view. The caller holds c.mu.
func (c *Core) reviseFiles() {
	accounts, err := c.led.Accounts()
	if err != nil {
		c.fail("pending files", err)
		return
	}
	for _, e := range c.files {
		switch e.view.Status {
		case "committed", "duplicate", "unsupported", "error":
			continue
		}
		p := ingest.Revise(c.reg, c.led, e.preview)
		if p.Err != "" {
			c.fail("revise file", errors.New(p.Err))
			continue
		}
		e.set(c, p, accounts)
	}
}

// RetryFile reads an error or unsupported entry again from where it came from
// and prepares it in its place. It writes nothing to the ledger. A source that
// has gone becomes the entry's new error.
func (c *Core) RetryFile(id string) (FileView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ready(); err != nil {
		return FileView{}, err
	}
	i, e := c.entryByID(id)
	if e == nil {
		return FileView{}, errors.New("This file isn't in the list.")
	}
	if s := e.view.Status; s != "error" && s != "unsupported" {
		return FileView{}, errors.New("Only a file that failed or isn't supported can be tried again.")
	}
	it := c.reintake(e.src, e.view.Name)
	p, v := ingest.Preview{}, errView(it.name, it.err)
	v.ID = id
	if it.err == "" {
		sha := ledger.FileSHA(it.data)
		for j, o := range c.files {
			if j != i && o.view.SHA == sha && o.view.Status != "committed" {
				return FileView{}, fmt.Errorf("The same file is already in the list, as %q.", o.view.Name)
			}
		}
		accounts, err := c.led.Accounts()
		if err != nil {
			return FileView{}, c.fail("retry file", err)
		}
		p, v = c.prepare(statement.NewFile(it.file, it.data, c.cfg.PDF), it.name, id, accounts)
	}
	*e = fileEntry{p, v, it.src}
	return v, nil
}
