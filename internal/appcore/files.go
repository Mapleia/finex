package appcore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"finex/internal/debuglog"
	"finex/internal/ingest"
	"finex/internal/ledger"
	"finex/internal/statement"
)

// maxExtract is how many files are read at once, across all calls; pdftotext
// is the slow step.
const maxExtract = 4

// extractTimeout caps reading one file. A variable so tests can lower it.
var extractTimeout = 60 * time.Second

// Choice is an account the user can pick for a statement.
type Choice struct{ ID, Wallet string }

// StatementView is one statement of a file, as the files screen shows it.
type StatementView struct {
	Index      int
	Account    string // identifier read from the file
	AccountID  string
	Candidates []Choice
	From, To   string // YYYY-MM-DD or ""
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
	Known          int // rows AccountID's wallet already has
}

// FileView is one file in the files list. ID names the list entry for as long
// as it is in it, and is "" for a view Go doesn't keep: a dropped repeat of a
// file already in the list. A repeat found once read, as on a restore or a
// retry, keeps its ID. SHA is "" for a file never read, and while a restored
// or retried file is read.
type FileView struct {
	ID                string
	SHA, Name, Parser string // Parser: "<Institution> <Format>"
	// Status is reading, duplicate, unsupported, error, needs-account,
	// needs-period, refused, red, balanced or committed.
	Status     string
	Message    string
	Statements []StatementView
	// CanOpen is whether ListedTarget has a file to look for; false while reading.
	CanOpen bool
	Auto    bool // committed by finex, from the statement folder
	// Waiting is why finex leaves a file from the statement folder to the user
	// (ingest.Hold's reason), or "" when nothing holds it or it is settled.
	Waiting string
	// Set when committed, which has no Message. Categorized and Paired count
	// rows across the whole ledger.
	AlreadyKnown, Categorized, Paired int
}

// StatementEdit is the user's account pick and period for one statement.
type StatementEdit struct {
	Index               int
	AccountID, From, To string
}

// fileEntry is one file in the list. The preview never leaves Go. src is where
// the file was read from, so a failed one can be read again. edits are the
// user's edits, the latest per statement, applied again after a re-read.
// folder marks a file from the statement folder. failed is why finex's own
// commit of it failed, shown until the user edits or commits it.
type fileEntry struct {
	preview ingest.Preview
	view    FileView
	src     source
	edits   []ledger.PendingEdit
	folder  bool
	failed  string
}

// set stores p and its fresh view, keeping the entry's name, ID and failed
// commit. The caller then calls setWaiting.
func (e *fileEntry) set(c *Core, p ingest.Preview, accounts []ledger.Account) {
	name, id := e.view.Name, e.view.ID
	e.preview, e.view = p, c.fileView(p, accounts)
	e.view.Name, e.view.ID = name, id
	if e.failed != "" {
		e.view.Message = e.failed
	}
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

// pdf is cfg.PDF bound to ctx, or nil without a PDF reader.
func (c *Core) pdf(ctx context.Context) func([]byte, string) (string, error) {
	if c.cfg.PDF == nil {
		return nil
	}
	return func(data []byte, mode string) (string, error) { return c.cfg.PDF(ctx, data, mode) }
}

// msgListNotStored is the step of a "Not saved" error when the list can't be stored.
const msgListNotStored = "the files list couldn't be stored"

// errReading refuses a change to an entry whose file is still being read.
var errReading = errors.New("This file is still being read.")

// listed refuses an entry that isn't in the list (nil) or is still being read.
func listed(e *fileEntry) error {
	switch {
	case e == nil:
		return errors.New("This file isn't in the list.")
	case e.view.Status == "reading":
		return errReading
	}
	return nil
}

// job is one entry's file to read outside c.mu: the entry's ID and what was
// read from its source.
type job struct {
	id string
	it intake
}

// readingView is the view of an entry whose file is being read.
func readingView(id, name string) FileView {
	return FileView{ID: id, Name: name, Status: "reading", Statements: []StatementView{}}
}

// AddFiles reads the files at paths and adds them to the list. A .zip is
// opened in memory and each file in it is added as if it had been dropped.
// Each file is listed at once as reading and emitted as "file:prepared";
// once read, without holding c.mu, it is emitted again. Before Boot, each
// gets an error view without an ID, which isn't listed. AddFiles returns the
// views in paths' order, a zip's files in its entry order, once all are read. A failed save of the list is sent as
// "file:notsaved".
func (c *Core) AddFiles(paths []string) []FileView {
	var items []intake
	for _, p := range paths {
		items = append(items, c.intake(p)...)
	}
	c.mu.Lock()
	views, jobs := c.queue(items)
	if c.ready() != nil {
		c.mu.Unlock()
		return views
	}
	err := c.savePending()
	if err != nil {
		c.tellNotSaved(err)
	}
	c.loading.Add(1)
	c.mu.Unlock()
	defer c.loading.Done()
	got := c.load(jobs, err != nil)
	for i, v := range views {
		if n, ok := got[v.ID]; ok {
			views[i] = n
		}
	}
	return views
}

// queue adds items to the list, as reading entries with new IDs, emits their
// views and returns them with the jobs that read them. An item that can't be
// read is an error entry. Views Go doesn't keep get no ID: every item before
// Boot, and a repeat of a file listed, earlier in items, or still being read
// from the same source. A file taking a committed entry's SHA takes its
// place. The caller holds c.mu.
func (c *Core) queue(items []intake) ([]FileView, []job) {
	notReady := c.ready()
	seen := map[string]string{} // SHA -> name; a committed entry doesn't block a re-drop
	for _, e := range c.files {
		if e.view.SHA != "" && e.view.Status != "committed" {
			seen[e.view.SHA] = e.view.Name
		}
	}
	views := make([]FileView, len(items))
	var jobs []job
	for i, it := range items {
		name := it.src.name()
		v, keep := readingView("", name), notReady == nil
		switch {
		case !keep:
			v = errView(name, notReady.Error())
		case it.err != "":
			v = errView(name, it.err)
		default:
			sha := ledger.FileSHA(it.data)
			first, ok := seen[sha]
			if j := slices.IndexFunc(c.files, func(e *fileEntry) bool { return e.view.Status == "reading" && e.src == it.src }); !ok && j >= 0 {
				first, ok = c.files[j].view.Name, true // a restored or retried entry, SHA not known yet
			}
			if ok {
				v.Status, v.Message, keep = "duplicate", fmt.Sprintf("The same file is already in the list, as %q.", first), false
			} else {
				seen[sha], v.SHA = name, sha
			}
		}
		if keep {
			v.ID = c.newID()
			e := &fileEntry{view: v, src: it.src}
			if j, _ := c.entry(v.SHA); j >= 0 {
				c.files[j] = e // the committed entry of a re-drop
			} else {
				c.files = append(c.files, e)
			}
			if v.Status == "reading" {
				jobs = append(jobs, job{v.ID, it})
			}
		}
		views[i] = v
		c.emit("file:prepared", v)
	}
	return views, jobs
}

// load reads jobs outside c.mu, and settles each result under c.mu as it
// lands, saving the list each time. A failed save is sent as "file:notsaved"
// once, and not at all when told is true. It returns the settled views by ID. The caller has counted the call in c.loading.
func (c *Core) load(jobs []job, told bool) map[string]FileView {
	got := map[string]FileView{}
	ch := make(chan job)
	var wg sync.WaitGroup
	for range min(maxExtract, len(jobs)) {
		wg.Go(func() {
			for j := range ch {
				p, msg := c.read(j)
				c.mu.Lock()
				if e := c.settle(j, p, msg); e != nil {
					c.emit("file:prepared", e.view)
					got[j.id] = e.view
					if err := c.savePending(); err != nil && !told {
						told = true
						c.tellNotSaved(err)
					}
				}
				c.mu.Unlock()
			}
		})
	}
	for _, j := range jobs {
		ch <- j
	}
	close(ch)
	wg.Wait()
	return got
}

// read parses j's file without c.mu, once one of c.slots is free. It returns
// the preview, or the message of an error entry: the item's own error, a read
// that took longer than extractTimeout, or a parser panic. It returns as soon
// as the app closes, even if the parser ignores the context.
func (c *Core) read(j job) (ingest.Preview, string) {
	if j.it.err != "" {
		return ingest.Preview{}, j.it.err
	}
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	case <-c.ctx.Done():
		return ingest.Preview{}, "The app is closing."
	}
	ctx, cancel := context.WithTimeout(c.ctx, extractTimeout)
	defer cancel()
	type result struct {
		p   ingest.Preview
		msg string
	}
	done := make(chan result, 1)
	// ponytail: a parser that ignores ctx runs on after read gives up, outside
	// the slot limit; give parsers a ctx if hung ones ever pile up.
	go func() {
		var r result
		r.msg = c.guard("read file", func() { r.p = ingest.Parse(c.reg, statement.NewFile(j.it.file, j.it.data, c.pdf(ctx))) })
		done <- r
	}()
	select {
	case r := <-done:
		if ctx.Err() == nil {
			return r.p, r.msg
		}
	case <-ctx.Done():
	}
	return ingest.Preview{}, "Reading this file took too long."
}

// guard runs fn. If fn panics, guard logs the panic's type and site under
// step and returns an error entry's message; else "".
func (c *Core) guard(step string, fn func()) (msg string) {
	defer func() {
		if r := recover(); r != nil {
			c.Log.Printf("%s panic: %s at %s", debuglog.Safe(step), debuglog.Safe(fmt.Sprintf("%T", r)), debuglog.Safe(panicSite()))
			msg = "This file couldn't be read: a parser failed. The debug log has the details."
		}
	}()
	fn()
	return ""
}

// panicSite names where a recovered panic happened: up to five frames as
// "function file:line", innermost first, with no values, so it can't quote
// statement data. Call it from the deferred function that recovers.
func panicSite() string {
	pc := make([]uintptr, 32)
	frames := runtime.CallersFrames(pc[:runtime.Callers(1, pc)])
	var site []string
	panicked := false
	for f, more := frames.Next(); more && len(site) < 5; f, more = frames.Next() {
		if strings.HasPrefix(f.Function, "runtime.") {
			panicked = panicked || f.Function == "runtime.gopanic"
			continue
		}
		if panicked {
			site = append(site, fmt.Sprintf("%s %s:%d", f.Function, filepath.Base(f.File), f.Line))
		}
	}
	return strings.Join(site, " < ")
}

// settle applies a read result to the entry with j's ID, if it is still listed
// and reading and the app isn't closing. A repeat of a listed file becomes a
// duplicate that keeps its ID; any other preview is checked against the
// ledger (a panic there makes an error entry), takes over from a committed entry with its SHA, and gets the
// entry's edits again. It returns the entry, whose view the caller emits, or
// nil. The caller holds c.mu.
func (c *Core) settle(j job, p ingest.Preview, msg string) *fileEntry {
	_, e := c.entryByID(j.id)
	if e == nil || e.view.Status != "reading" || c.ready() != nil {
		return nil
	}
	name := j.it.src.name()
	accounts, err := c.led.Accounts()
	if msg == "" && err != nil {
		msg = c.fail("read file", err).Error()
	}
	if msg == "" {
		p.Source = ledger.FileSource{Path: j.it.src.path, Entry: j.it.src.entry}
		msg = c.guard("check file", func() { p = ingest.Check(c.reg, c.led, p) })
	}
	v := errView(name, msg)
	if msg == "" {
		v = c.fileView(p, accounts)
		if i := slices.IndexFunc(c.files, func(o *fileEntry) bool {
			return o != e && o.view.SHA == v.SHA && o.view.Status != "committed" && o.view.Status != "reading"
		}); i >= 0 {
			v = FileView{Status: "duplicate", Statements: []StatementView{},
				Message: fmt.Sprintf("The same file is already in the list, as %q.", c.files[i].view.Name)}
		} else if !settled(v.Status) {
			c.files = slices.DeleteFunc(c.files, func(o *fileEntry) bool { return o.view.SHA == v.SHA && o.view.Status == "committed" })
		}
	}
	v.ID, v.Name = j.id, name
	*e = fileEntry{preview: p, view: v, src: j.it.src, edits: e.edits, folder: e.folder}
	c.reapply(e, accounts)
	c.setWaiting(e)
	return e
}

// tellNotSaved logs a failed save of the list and sends it to the page as
// "file:notsaved", for a caller with no error to return. The files stay
// listed for this session.
func (c *Core) tellNotSaved(err error) {
	c.fail("save files", err)
	c.emit("file:notsaved", notSaved(msgListNotStored, err).Error())
}

// errView is the view of a file that could not be prepared.
func errView(name, msg string) FileView {
	return FileView{Name: name, Status: "error", Message: msg, Statements: []StatementView{}}
}

// readFile reads a dropped path; a folder is refused. A read error gives the
// system's cause without the path, which the card already names. It is logged
// unless quiet is set.
func (c *Core) readFile(path string, quiet bool) ([]byte, error) {
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return nil, errors.New("This is a folder. Drop the files inside it instead.")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if !quiet {
			c.fail("read file", err)
		}
		var pe *os.PathError
		if errors.As(err, &pe) {
			err = pe.Err
		}
		return nil, sentence(fmt.Errorf("This file can't be read: %w", err))
	}
	return data, nil
}

// fileView builds the page's view of p; accounts give the candidates' wallets.
func (c *Core) fileView(p ingest.Preview, accounts []ledger.Account) FileView {
	v := FileView{SHA: p.SHA, Name: p.Name, Statements: []StatementView{}, CanOpen: p.SHA != "" && p.Source.Path != ""}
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
			From: day(pl.St.From), To: day(pl.St.To), Rows: len(pl.St.Txns),
			Problems: append([]string{}, pl.Problems...), Refused: pl.Refused, NeedsPeriod: pl.NeedsPeriod, Known: pl.Known}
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

// EditFile applies the page's edits to the stored preview, re-checks it and
// stores the edits so they survive a restart.
func (c *Core) EditFile(sha string, edits []StatementEdit) (FileView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ready(); err != nil {
		return FileView{}, err
	}
	_, e := c.entry(sha)
	if err := listed(e); err != nil {
		return FileView{}, err
	}
	accounts, err := c.led.Accounts()
	if err != nil {
		return FileView{}, c.fail("edit file", err)
	}
	old := *e
	if err := c.edit(e, edits, accounts); err != nil {
		return FileView{}, err
	}
	if err := c.savePending(); err != nil {
		*e = old
		c.fail("edit file save", err)
		return FileView{}, notSaved(msgListNotStored, err)
	}
	return e.view, nil
}

// settled reports whether an entry with that status can't be edited or
// revised: it is final, or its file is still being read.
func settled(status string) bool {
	switch status {
	case "committed", "duplicate", "unsupported", "error", "reading":
		return true
	}
	return false
}

// edit applies edits to e's preview, re-checks it and records them in
// e.edits. On an error e is unchanged. The caller holds c.mu.
func (c *Core) edit(e *fileEntry, edits []StatementEdit, accounts []ledger.Account) error {
	if settled(e.view.Status) {
		return errors.New("Only a file waiting to be committed can be edited.")
	}
	p := e.preview
	p.Statements = slices.Clone(p.Statements)
	var done []ledger.PendingEdit
	for _, ed := range edits {
		if ed.Index < 0 || ed.Index >= len(p.Statements) {
			return fmt.Errorf("This file has no statement %d.", ed.Index+1)
		}
		pl := &p.Statements[ed.Index]
		from, err := editDate(ed.From, pl.St.From, pl.NeedsPeriod)
		if err != nil {
			return fmt.Errorf("Statement %d: %w", ed.Index+1, err)
		}
		to, err := editDate(ed.To, pl.St.To, pl.NeedsPeriod)
		if err != nil {
			return fmt.Errorf("Statement %d: %w", ed.Index+1, err)
		}
		if !from.IsZero() && !to.IsZero() && from.After(to) {
			return fmt.Errorf("Statement %d: the period ends before it starts.", ed.Index+1)
		}
		pl.AccountID, pl.St.From, pl.St.To = strings.TrimSpace(ed.AccountID), from, to
		done = append(done, ledger.PendingEdit{Index: ed.Index, AccountID: pl.AccountID, From: day(from), To: day(to)})
	}
	p = ingest.Revise(c.reg, c.led, p)
	if p.Err != "" {
		return c.fail("revise file", errors.New(p.Err))
	}
	e.failed = ""
	e.set(c, p, accounts)
	c.setWaiting(e)
	kept := slices.Clone(e.edits) // a copy, so a caller's saved entry keeps its own
	for _, d := range done {
		kept = append(slices.DeleteFunc(kept, func(x ledger.PendingEdit) bool { return x.Index == d.Index }), d)
	}
	e.edits = kept
	return nil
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
	return call(c, "commit file", func() (FileView, error) {
		_, e := c.entry(sha)
		if err := listed(e); err != nil {
			return FileView{}, err
		}
		if s := e.view.Status; s != "red" && s != "balanced" {
			return FileView{}, errors.New("Only a balanced or red file can be committed.")
		}
		return c.commit(e, false)
	})
}

// commit is CommitFile's write for e; auto marks the file as committed by
// finex. It returns e's view, which leaves the list when HideCommitted is on.
// On an error e is unchanged. The caller holds c.mu and has checked e.
func (c *Core) commit(e *fileEntry, auto bool) (FileView, error) {
	p := e.preview
	p.Source.Auto = auto
	var res ledger.IngestResult
	var n, paired int
	err := c.atomic(func() error {
		var err error
		if res, err = ingest.Commit(c.reg, c.led, p, c.cfg.Now()); err != nil {
			return err
		}
		if err := c.led.DeletePendingFile(e.view.ID); err != nil {
			return err
		}
		paired, n, err = c.pairAll()
		return err
	})
	if err != nil {
		return FileView{}, err
	}
	v := &e.view
	v.Status, v.Message, v.Waiting, v.Auto = "committed", "", "", auto
	v.AlreadyKnown, v.Categorized, v.Paired = res.AlreadyKnown, n, paired
	c.dropCommitted()
	return *v, nil
}

// SetHideCommitted stores the setting; turning it on drops the files already
// committed from the list.
func (c *Core) SetHideCommitted(on bool) error {
	return callErr(c, "set hide committed", func() error {
		v := ""
		if on {
			v = "on"
		}
		if err := c.led.SetSetting(hideCommittedKey, v); err != nil {
			return err
		}
		c.boot.HideCommitted = on
		c.dropCommitted()
		return nil
	})
}

// dropCommitted removes committed entries from the list when HideCommitted is
// on. They are already gone from the stored list. The caller holds c.mu.
func (c *Core) dropCommitted() {
	if c.boot.HideCommitted {
		c.files = slices.DeleteFunc(c.files, func(e *fileEntry) bool { return e.view.Status == "committed" })
	}
}

// DiscardFile removes the entry with that ID from the list, and from the
// stored list. It writes nothing else to the ledger.
func (c *Core) DiscardFile(id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ready(); err != nil {
		return err
	}
	i, e := c.entryByID(id)
	if err := listed(e); err != nil {
		return err
	}
	if err := c.led.DeletePendingFile(id); err != nil {
		c.fail("discard file", err)
		return notSaved(msgListNotStored, err)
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
		c.tellUnwatched()
	}
	out := make([]FileView, 0, len(c.files))
	for _, e := range c.files {
		out = append(out, e.view)
	}
	return out
}

// reviseFiles re-checks every unsettled entry against the ledger, matching
// statements that have no account to the one that now fits, unless the user
// set that statement's account. An entry whose revise fails keeps its view.
// The caller holds c.mu.
func (c *Core) reviseFiles() {
	accounts, err := c.led.Accounts()
	if err != nil {
		c.fail("pending files", err)
		return
	}
	for _, e := range c.files {
		if settled(e.view.Status) {
			continue
		}
		var picked []int // every edit sets its statement's account
		for _, ed := range e.edits {
			picked = append(picked, ed.Index)
		}
		p := ingest.Rematch(c.reg, c.led, e.preview, picked)
		if p.Err != "" {
			c.fail("revise file", errors.New(p.Err))
			continue
		}
		e.set(c, p, accounts)
	}
	for _, e := range c.files { // once every file has its wallet
		c.setWaiting(e)
	}
}

// RetryFile reads an error or unsupported entry again from where it came from
// and prepares it in its place, with the user's stored edits. The entry is
// reading meanwhile, and c.mu isn't held. It writes nothing to the ledger but
// the stored list. A source that has gone becomes the entry's new error.
func (c *Core) RetryFile(id string) (FileView, error) {
	c.mu.Lock()
	_, e := c.entryByID(id)
	err := c.ready()
	if err == nil {
		err = listed(e)
	}
	if err == nil && e.view.Status != "error" && e.view.Status != "unsupported" {
		err = errors.New("Only a file that failed or isn't supported can be tried again.")
	}
	if err != nil {
		c.mu.Unlock()
		return FileView{}, err
	}
	old := *e
	e.view = readingView(id, e.view.Name)
	c.emit("file:prepared", e.view)
	c.loading.Add(1)
	c.mu.Unlock()
	defer c.loading.Done()

	j := job{id, pick(c.intake(old.src.path), old.src)}
	p, msg := c.read(j)
	c.mu.Lock()
	defer c.mu.Unlock()
	files := slices.Clone(c.files) // settle may drop a stale committed entry
	if e = c.settle(j, p, msg); e == nil {
		if err := c.ready(); err != nil {
			return FileView{}, err
		}
		return FileView{}, errors.New("This file isn't in the list.")
	}
	c.emit("file:prepared", e.view)
	if err := c.savePending(); err != nil {
		*e, c.files = old, files
		c.emit("file:prepared", old.view)
		c.fail("retry file save", err)
		return FileView{}, notSaved(msgListNotStored, err)
	}
	return e.view, nil
}

// reapply applies e's stored edits to its fresh preview one by one, as
// EditFile does, and drops each that no longer applies, such as one naming a
// removed account. A settled entry keeps them for a retry. The caller holds c.mu.
func (c *Core) reapply(e *fileEntry, accounts []ledger.Account) {
	if settled(e.view.Status) {
		return
	}
	edits := e.edits
	e.edits = nil
	for _, ed := range edits {
		if ed.AccountID != "" && !slices.ContainsFunc(accounts, func(a ledger.Account) bool { return a.ID == ed.AccountID }) {
			continue
		}
		if err := c.edit(e, []StatementEdit{StatementEdit(ed)}, accounts); err != nil {
			c.fail("reapply edit", err)
		}
	}
}

// savePending stores the list's unsettled entries, in order, so they survive
// a restart. The caller holds c.mu.
func (c *Core) savePending() error {
	var fs []ledger.PendingFile
	for _, e := range c.files {
		if e.view.Status != "committed" && e.src.path != "" { // a blank path can't be read again
			fs = append(fs, ledger.PendingFile{ID: e.view.ID, Path: e.src.path, Entry: e.src.entry, Folder: e.folder, Edits: e.edits})
		}
	}
	return c.led.SavePendingFiles(fs)
}

// restoreFiles lists the stored entries as reading when the app starts, under
// their stored IDs and with their edits, and returns the jobs that read them
// again; each job's item holds only its source. The caller holds c.mu and
// c.files is empty. It returns false when the stored list can't be read.
func (c *Core) restoreFiles() ([]job, bool) {
	stored, err := c.led.PendingFiles()
	if err != nil {
		c.fail("restore files", err)
		return nil, false
	}
	jobs := make([]job, len(stored))
	for i, f := range stored {
		s := source{f.Path, f.Entry}
		v := readingView(f.ID, s.name())
		c.files = append(c.files, &fileEntry{view: v, src: s, edits: f.Edits, folder: f.Folder})
		c.emit("file:prepared", v)
		jobs[i] = job{f.ID, intake{src: s}}
		if n, err := strconv.Atoi(strings.TrimPrefix(f.ID, "f")); err == nil {
			c.lastID = max(c.lastID, n)
		}
	}
	return jobs, true
}

// reread reads each job's source again, without c.mu; a zip is read once
// for all its entries.
func (c *Core) reread(jobs []job) {
	read := map[string][]intake{}
	for i := range jobs {
		s := jobs[i].it.src
		if _, ok := read[s.path]; !ok {
			read[s.path] = c.intake(s.path)
		}
		jobs[i].it = pick(read[s.path], s)
	}
}
