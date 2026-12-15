package appcore

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"finex/internal/export"
	"finex/internal/ledger"
	"finex/internal/money"
	"finex/internal/statement"
)

// BlockerView is a statement that stops its wallet's export. Its reasons are
// in StatementDetail.Blockers.
type BlockerView struct {
	StatementID int64
	Period      string // "From to To"
}

// WalletView is one row of the wallets overview.
type WalletView struct {
	AccountID, Wallet, Institution, Currency string
	Statements                               int
	From, To                                 string        // earliest From, latest To; "" when none
	Blockers                                 []BlockerView // one per statement; only those no missing statement explains
	Incomplete                               bool          // a missing statement between stored ones explains at least one blocker
	Unexported, Uncategorized                int           // every row not yet exported, whatever its date
	Exported                                 bool
	MaybeTransfers                           string // "" or how many rows could still be transfers to a wallet not imported yet; information only
	Next                                     string // the backfill prompt (BackfillView.Next); "" when the guide doesn't ask
	Missing                                  int    // missing periods not marked unavailable
	State                                    string // red, incomplete, uncategorized, nothing new or ready; the page's pill
}

// StatementDetail is one statement with the rows stored under it.
type StatementDetail struct {
	ID                                  int64
	From, To, Opening, Closing, RowsSum string // RowsSum: Opening + Σ rows, "" without Opening
	OffBy                               string // |RowsSum - Closing|, "" when they agree or a balance is missing
	Problems                            []string
	Blockers                            []string // why this statement stops its wallet's export, from export.Blockers; empty when it doesn't
	AcceptNote                          string
	Rows                                []TxnRow // Exported and Held are set only in WalletDetail's rows
}

// WalletDetailView is one wallet with every statement it holds, newest first.
type WalletDetailView struct {
	AccountID, Wallet, Currency string
	State                       string // red, incomplete, uncategorized, nothing new or ready, as in the wallets list
	StartingAmount              string // export.StartingAmount; "" when no opening balance is known
	Balance                     WalletBalance
	Statements                  []StatementBlock
	Backfill                    BackfillView
}

// WalletBalance is the wallet's balance as finex works it out: its starting
// amount plus every stored row. Every text is "" when no starting amount is known.
type WalletBalance struct {
	Amount        string
	Date          string // the newest statement's To
	Bank          string // the closing the newest statement gives; "" when it gives none
	OffBy         string // how far Amount is from Bank; "" when they agree or Bank is ""
	Accepted      bool   // OffBy is a gap the user accepted: nothing blocks the wallet
	Contributions bool   // an investment or mirrored wallet: money put in, not its value
}

// StatementBlock is one statement of a wallet with its rows in statement order.
type StatementBlock struct {
	ID                               int64
	From, To, File                   string
	Status                           string // "red" (blocks its wallet, or is off and not accepted), "accepted" (has a note) or "balanced"
	Opening, Closing, RowsSum, OffBy string // as in StatementDetail
	AcceptNote                       string // the user's note when accepted, else ""
	Rows                             []TxnRow
	FileSHA                          string // what RemoveFile takes; "" for a mirrored wallet's generated rows
	FileStatements, FileRows         int    // all the file holds, in any wallet
	CanOpen                          bool   // finex kept where the file was, for StoredTarget
	Auto                             bool   // committed by finex, from the statement folder
}

// RemovedFile is what RemoveFile deleted, for the toast.
type RemovedFile struct {
	Name             string
	Statements, Rows int
}

// TxnRow is one stored transaction. Exported is its export batch's date, or ""
// when it is not exported.
type TxnRow struct {
	ID                                  int64
	Date, Description, Amount, Category string
	Labels                              []string
	Exported                            string
	Held                                bool // in a saved export not yet confirmed; can't be edited
}

// ExportView is a built export as the page shows it.
type ExportView struct {
	AccountID, Wallet, Name string
	App                     string // the chosen format's name, e.g. "Spendee"
	Categories              bool   // the format imports categories, so NewCategories matters
	Rows                    int
	StartingAmount          string   // the wallet's starting amount; first export only, else ""
	Steps                   []string // the chosen format's import steps, between choosing the file and finishing
	NewCategories           []string
	MaybeTransfers          string // as WalletView.MaybeTransfers
	Saved                   bool
}

// walletsExport is the last build for one account, and whether it was saved.
type walletsExport struct {
	file  export.File
	saved bool
}

var errExportChanged = errors.New("The ledger changed since this export was built. Build it again.")

// Wallets lists every account with its coverage, blockers and row counts.
func (c *Core) Wallets() ([]WalletView, error) {
	return call(c, "wallets", func() ([]WalletView, error) {
		accts, err := c.led.Accounts()
		if err != nil {
			return nil, err
		}
		out := []WalletView{}
		for _, a := range accts {
			w, _, err := c.walletView(a)
			if err != nil {
				return nil, err
			}
			out = append(out, w)
		}
		return out, nil
	})
}

// walletView returns the account's row of the wallets list and the backfill
// guide it was built from.
func (c *Core) walletView(a ledger.Account) (WalletView, BackfillView, error) {
	w := WalletView{AccountID: a.ID, Wallet: a.Wallet, Institution: a.Institution, Currency: a.Currency, Blockers: []BlockerView{}}
	var b BackfillView
	sts, err := c.led.Statements(a.ID)
	if err != nil {
		return w, b, err
	}
	w.Statements = len(sts)
	if len(sts) > 0 {
		to := sts[0].To
		for _, s := range sts {
			if s.To.After(to) {
				to = s.To
			}
		}
		w.From, w.To = sts[0].From.Format(time.DateOnly), to.Format(time.DateOnly) // sts sorted by From
	}
	txns, err := c.led.Txns(a.ID)
	if err != nil {
		return w, b, err
	}
	for _, x := range txns {
		if x.BatchID == 0 {
			w.Unexported++
			if x.Category == "" {
				w.Uncategorized++
			}
		}
	}
	if w.Exported, err = c.led.HasBatch(a.ID); err != nil {
		return w, b, err
	}
	if b, err = c.backfillView(a); err != nil {
		return w, b, err
	}
	w.Next = b.Next
	var gaps []string // To of each unmarked missing period between stored statements
	for _, m := range b.Missing {
		if m.Unavailable {
			continue
		}
		w.Missing++
		if len(sts) > 0 && m.From > day(sts[0].To) && m.To < day(sts[len(sts)-1].From) {
			gaps = append(gaps, m.To)
		}
	}
	bs, err := export.Blockers(c.led, a)
	if err != nil {
		return w, b, err
	}
	for _, x := range bs {
		if gapExplains(x, sts, gaps) {
			w.Incomplete = true
		} else if !slices.ContainsFunc(w.Blockers, func(v BlockerView) bool { return v.StatementID == x.StatementID }) {
			w.Blockers = append(w.Blockers, BlockerView{x.StatementID, x.Period})
		}
	}
	n, err := export.MaybeTransfers(c.led, a)
	w.MaybeTransfers = maybeTransfersText(n)
	// An unknown stored format counts as importing categories; Build refuses
	// it anyway, and the page still lists the wallets so it can be changed.
	f, ferr := c.exportFormat()
	w.State = walletState(w, ferr != nil || f.Categories)
	return w, b, err
}

// gapExplains reports whether a missing statement accounts for blocker x: a
// final mismatch when any gap exists, or a chain break on the statement that
// starts the day after a gap. gaps holds the dates the gaps end on.
func gapExplains(x export.Blocker, sts []ledger.Statement, gaps []string) bool {
	switch x.Kind {
	case export.KindFinal:
		return len(gaps) > 0
	case export.KindChain:
		i := slices.IndexFunc(sts, func(s ledger.Statement) bool { return s.ID == x.StatementID })
		return i >= 0 && slices.Contains(gaps, day(sts[i].From.AddDate(0, 0, -1)))
	}
	return false
}

// walletsAccount looks up a non-blank account ID. The caller holds c.mu.
func (c *Core) walletsAccount(id string) (ledger.Account, error) {
	if strings.TrimSpace(id) == "" {
		return ledger.Account{}, errors.New("Pick a wallet first.")
	}
	a, ok, err := c.led.Account(id)
	if err != nil {
		return a, err
	}
	if !ok {
		return a, errors.New("That wallet doesn't exist any more.")
	}
	return a, nil
}

// walletsStatement returns the account's statement with the given ID.
func (c *Core) walletsStatement(accountID string, id int64) (ledger.Account, ledger.Statement, error) {
	a, err := c.walletsAccount(accountID)
	if err != nil {
		return a, ledger.Statement{}, err
	}
	sts, err := c.led.Statements(a.ID)
	if err != nil {
		return a, ledger.Statement{}, err
	}
	for _, s := range sts {
		if s.ID == id {
			return a, s, nil
		}
	}
	return a, ledger.Statement{}, errors.New("That statement isn't in this wallet.")
}

// StatementDetail returns one of the account's statements with its rows. The
// id must belong to the account.
func (c *Core) StatementDetail(accountID string, id int64) (StatementDetail, error) {
	return call(c, "statement detail", func() (StatementDetail, error) {
		a, s, err := c.walletsStatement(accountID, id)
		if err != nil {
			return StatementDetail{}, err
		}
		return c.walletsDetail(a, s)
	})
}

func (c *Core) walletsDetail(a ledger.Account, s ledger.Statement) (StatementDetail, error) {
	d := StatementDetail{ID: s.ID, From: s.From.Format(time.DateOnly), To: s.To.Format(time.DateOnly),
		Problems: append([]string{}, s.Problems...), Blockers: []string{}, AcceptNote: s.AcceptNote}
	bs, err := export.Blockers(c.led, a)
	if err != nil {
		return d, err
	}
	for _, x := range bs {
		if x.StatementID == s.ID {
			d.Blockers = append(d.Blockers, x.Reason)
		}
	}
	text, err := currencyText(a.Currency)
	if err != nil {
		return d, err
	}
	txns, err := c.led.Txns(a.ID)
	if err != nil {
		return d, err
	}
	xs := slices.DeleteFunc(txns, func(x ledger.Txn) bool { return x.StatementID != s.ID })
	var sum money.Minor
	d.Rows, sum = txnRows(xs, text)
	d.Opening, d.Closing, d.RowsSum, d.OffBy = statementFigures(s.Opening, s.Closing, sum, text)
	return d, nil
}

// statementFigures formats a statement's printed balances with its row sum
// and OffBy; each is "" when it doesn't apply.
func statementFigures(opening, closing *money.Minor, rows money.Minor, text func(money.Minor) string) (openingText, closingText, rowsSum, offBy string) {
	show := func(m *money.Minor) string {
		if m == nil {
			return ""
		}
		return text(*m)
	}
	openingText, closingText = show(opening), show(closing)
	if opening != nil {
		s := *opening + rows
		rowsSum = text(s)
		if closing != nil && s != *closing {
			offBy = text(max(s-*closing, *closing-s))
		}
	}
	return openingText, closingText, rowsSum, offBy
}

// txnRows formats xs as page rows, in order, and returns the sum of their amounts.
func txnRows(xs []ledger.Txn, text func(money.Minor) string) ([]TxnRow, money.Minor) {
	rows := make([]TxnRow, len(xs))
	var sum money.Minor
	for i, x := range xs {
		sum += x.Amount
		rows[i] = TxnRow{ID: x.ID, Date: x.Date.Format(time.DateOnly), Description: x.Description,
			Amount: text(x.Amount), Category: x.Category, Labels: append([]string{}, x.Labels...), Held: x.Held}
	}
	return rows, sum
}

// WalletDetail returns every statement of the account with its rows, newest
// first. It reads only.
func (c *Core) WalletDetail(accountID string) (WalletDetailView, error) {
	return call(c, "wallet detail", func() (WalletDetailView, error) {
		a, err := c.walletsAccount(accountID)
		if err != nil {
			return WalletDetailView{}, err
		}
		return c.walletDetail(a)
	})
}

func (c *Core) walletDetail(a ledger.Account) (WalletDetailView, error) {
	v := WalletDetailView{AccountID: a.ID, Wallet: a.Wallet, Currency: a.Currency, Statements: []StatementBlock{}}
	text, err := currencyText(a.Currency)
	if err != nil {
		return v, err
	}
	w, guide, err := c.walletView(a)
	if err != nil {
		return v, err
	}
	v.State, v.Backfill = w.State, guide
	start, err := export.StartingAmount(c.led, a)
	if err != nil {
		return v, err
	}
	if start != nil {
		v.StartingAmount = text(*start)
	}
	red := map[int64]bool{}
	for _, b := range w.Blockers {
		red[b.StatementID] = true
	}
	sts, err := c.led.Statements(a.ID)
	if err != nil {
		return v, err
	}
	files, err := c.led.StatementFiles(a.ID)
	if err != nil {
		return v, err
	}
	dates, err := c.led.BatchDates(a.ID)
	if err != nil {
		return v, err
	}
	txns, err := c.led.Txns(a.ID)
	if err != nil {
		return v, err
	}
	base, err := export.BalanceStart(c.led, a, sts, txns)
	if err != nil {
		return v, err
	}
	v.Balance = walletBalance(a, base, sts, txns, text)
	v.Balance.Accepted = v.Balance.OffBy != "" && len(w.Blockers) == 0 && !w.Incomplete
	byStatement := map[int64][]ledger.Txn{}
	for _, x := range txns {
		byStatement[x.StatementID] = append(byStatement[x.StatementID], x)
	}
	for i := len(sts) - 1; i >= 0; i-- { // Statements sorts oldest first
		s := sts[i]
		b := StatementBlock{ID: s.ID, From: s.From.Format(time.DateOnly), To: s.To.Format(time.DateOnly),
			File: files[s.ID].Name, FileStatements: files[s.ID].Statements, FileRows: files[s.ID].Rows, Rows: []TxnRow{}}
		if !files[s.ID].Generated {
			b.FileSHA = files[s.ID].SHA
			b.CanOpen, b.Auto = files[s.ID].Path != "", files[s.ID].Auto
		}
		b.AcceptNote = s.AcceptNote
		xs := byStatement[s.ID]
		slices.SortStableFunc(xs, func(p, q ledger.Txn) int { return p.Position - q.Position })
		var sum money.Minor
		b.Rows, sum = txnRows(xs, text)
		for i, x := range xs {
			if x.BatchID != 0 {
				at, ok := dates[x.BatchID]
				if !ok {
					return v, fmt.Errorf("transaction %d is in unknown batch %d", x.ID, x.BatchID)
				}
				b.Rows[i].Exported = at.Format(time.DateOnly)
			}
		}
		b.Opening, b.Closing, b.RowsSum, b.OffBy = statementFigures(s.Opening, s.Closing, sum, text)
		b.Status = blockStatus(red[s.ID], s.AcceptNote != "", b.OffBy != "")
		v.Statements = append(v.Statements, b)
	}
	return v, nil
}

// walletBalance works out a's balance from export.BalanceStart and its rows,
// and compares it with the statement whose period ends last. Of several ending
// that day it takes one that disagrees, else one that prints a closing.
func walletBalance(a ledger.Account, start *money.Minor, sts []ledger.Statement, txns []ledger.Txn, text func(money.Minor) string) WalletBalance {
	if start == nil || len(sts) == 0 {
		return WalletBalance{}
	}
	var sum money.Minor
	for _, x := range txns {
		sum += x.Amount
	}
	rank := func(s ledger.Statement) int {
		switch {
		case s.Closing == nil:
			return 0
		case *s.Closing == *start+sum:
			return 1
		}
		return 2
	}
	newest := slices.MaxFunc(sts, func(p, q ledger.Statement) int {
		return cmp.Or(p.To.Compare(q.To), rank(p)-rank(q))
	})
	b := WalletBalance{Date: newest.To.Format(time.DateOnly), Contributions: a.Kind == statement.Investment || a.Kind == statement.Mirrored}
	_, b.Bank, b.Amount, b.OffBy = statementFigures(start, newest.Closing, sum, text)
	return b
}

// blockStatus is a statement's tag: "red" for a blocker, or for a row sum that
// is off with no note; else "accepted" when it has a note; else "balanced".
func blockStatus(blocker, accepted, off bool) string {
	switch {
	case blocker, off && !accepted:
		return "red"
	case accepted:
		return "accepted"
	}
	return "balanced"
}

// walletState is the state of a wallet's row: WalletView.State. categories is
// whether the chosen format imports them; only then do uncategorized rows
// block. The page maps these five strings to labels in wallets.ts
// STATE_LABELS; rename both together.
func walletState(w WalletView, categories bool) string {
	switch {
	case len(w.Blockers) > 0:
		return "red"
	case w.Incomplete:
		return "incomplete"
	case categories && w.Uncategorized > 0:
		return "uncategorized"
	case w.Unexported == 0:
		return "nothing new"
	}
	return "ready"
}

// AcceptStatement accepts one of the account's statements with a non-blank
// note, clearing its blockers. A statement that is not a blocker is refused.
func (c *Core) AcceptStatement(accountID string, id int64, note string) error {
	return callErr(c, "accept statement", func() error {
		if strings.TrimSpace(note) == "" {
			return errors.New("Write a note saying why this statement is accepted.")
		}
		a, s, err := c.walletsStatement(accountID, id)
		if err != nil {
			return err
		}
		bs, err := export.Blockers(c.led, a)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(bs, func(b export.Blocker) bool { return b.StatementID == s.ID }) {
			return fmt.Errorf("Statement %s to %s has nothing to accept.", s.From.Format(time.DateOnly), s.To.Format(time.DateOnly))
		}
		return c.led.Accept(id, note)
	})
}

// walletsBuild runs export.Build for the account in the chosen format. The
// caller holds c.mu.
func (c *Core) walletsBuild(accountID string) (ledger.Account, export.Format, export.File, error) {
	a, err := c.walletsAccount(accountID)
	if err != nil {
		return a, export.Format{}, export.File{}, c.fail("build export", err)
	}
	format, err := c.exportFormat()
	if err != nil {
		return a, format, export.File{}, c.fail("build export", err)
	}
	f, err := export.Build(c.led, a, c.cfg.Now(), format)
	var blocked *export.BlockedError
	if errors.As(err, &blocked) || errors.Is(err, export.ErrUncategorized) || errors.Is(err, export.ErrNothing) {
		return a, format, f, sentence(errors.New(strings.TrimPrefix(err.Error(), "export: ")))
	}
	if err != nil {
		return a, format, f, c.fail("build export", err)
	}
	return a, format, f, nil
}

// sameBuild reports whether two builds have the same CSV, rows and new categories.
func sameBuild(a, b export.File) bool {
	return bytes.Equal(a.CSV, b.CSV) && slices.Equal(a.TxnIDs, b.TxnIDs) && slices.Equal(a.NewCategories, b.NewCategories)
}

// BuildExport builds the account's file in the chosen format and keeps it for SaveExport
// and ConfirmExport, replacing any earlier build.
func (c *Core) BuildExport(accountID string) (ExportView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ready(); err != nil {
		return ExportView{}, err
	}
	delete(c.exports, accountID)
	if err := c.holdSaved(); err != nil {
		return ExportView{}, c.fail("build export", err)
	}
	a, format, f, err := c.walletsBuild(accountID)
	if err != nil {
		return ExportView{}, err
	}
	v := ExportView{AccountID: f.AccountID, Wallet: f.Wallet, Name: f.Name, App: format.Name, Categories: format.Categories,
		Rows: len(f.TxnIDs), Steps: format.StepsFor(f.Wallet), NewCategories: append([]string{}, f.NewCategories...),
		MaybeTransfers: maybeTransfersText(f.MaybeTransfers)}
	if !f.Anchor.IsZero() { // first export
		var m money.Minor
		if f.Opening != nil {
			m = *f.Opening
		}
		if v.StartingAmount, err = amountText(m, a.Currency); err != nil {
			return ExportView{}, c.fail("build export", err)
		}
	}
	c.exports[accountID] = &walletsExport{file: f}
	return v, nil
}

// SaveExport writes the kept build to the path pick returns, after checking
// a fresh build still matches it. New categories need newCategoriesOK. pick
// runs without c.mu, so other calls go on while the dialog is open; the
// checks run again once it returns. pick returning "" means the user
// cancelled: it returns false. Writing the file, holding its rows and pairing
// are one unit (see writeExport); an error means none of them happened.
func (c *Core) SaveExport(accountID string, newCategoriesOK bool, pick func(defaultName string) string) (bool, error) {
	c.mu.Lock()
	kept, err := c.savable(accountID, newCategoriesOK)
	c.mu.Unlock()
	if err != nil {
		return false, err
	}
	path := pick(kept.file.Name)
	if path == "" {
		return false, nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if kept, err = c.savable(accountID, newCategoriesOK); err != nil {
		return false, err
	}
	if err := c.writeExport(kept, path); err != nil {
		return false, c.fail("save export", err)
	}
	return true, nil
}

// savable returns the account's kept build once a fresh build still matches
// it and its new categories, if any, are OK. The caller holds c.mu.
func (c *Core) savable(accountID string, newCategoriesOK bool) (*walletsExport, error) {
	if err := c.ready(); err != nil {
		return nil, err
	}
	kept, ok := c.exports[accountID]
	if !ok {
		return nil, errors.New("Build the export first.")
	}
	_, _, f, err := c.walletsBuild(accountID)
	if err != nil {
		return nil, err
	}
	if !sameBuild(f, kept.file) {
		return nil, errExportChanged
	}
	if len(f.NewCategories) > 0 && !newCategoriesOK {
		return nil, errors.New(`Check the new category names and tick "These names are right".`)
	}
	return kept, nil
}

// writeExport writes kept's CSV to path and holds its rows. A file write
// can't join a transaction, so the CSV goes to a temp file beside path first;
// then holding, pairing and renaming the temp file into place run in one
// transaction, the rename last, so a failed rename rolls the rest back. A
// file already at path is first moved aside to a second temp name. It is
// deleted once the commit succeeds, and put back if anything fails. The
// caller holds c.mu.
func (c *Core) writeExport(kept *walletsExport, path string) error {
	tmp, err := writeTemp(path, func(w io.Writer) error { _, err := w.Write(kept.file.CSV); return err })
	if err != nil {
		return err
	}
	defer os.Remove(tmp) // gone already once renamed
	was, renamed, old := kept.saved, false, tmp+".old"
	kept.saved = true
	err = c.atomic(func() error {
		if err := c.holdSaved(); err != nil {
			return notSaved("its rows couldn't be held", err)
		}
		if _, _, err := c.pairAll(); err != nil {
			return err
		}
		if fi, err := os.Stat(path); err == nil && fi.Mode().IsRegular() {
			if err := os.Rename(path, old); err != nil {
				return notSaved("the file couldn't be written", err)
			}
		}
		if err := os.Rename(tmp, path); err != nil {
			return notSaved("the file couldn't be written", err)
		}
		renamed = true
		return nil
	})
	if err == nil {
		os.Remove(old)
		return nil
	}
	kept.saved = was
	if renamed {
		os.Remove(path)
	}
	os.Rename(old, path) // fails, harmlessly, when nothing was moved aside
	return err
}

// writeTemp creates a temp file beside path, fills it, closes it and returns
// its name. On an error the file is already removed; otherwise the caller
// renames or removes it.
func writeTemp(path string, fill func(io.Writer) error) (string, error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return "", err
	}
	err = fill(tmp)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp.Name())
		return "", err
	}
	return tmp.Name(), nil
}

// holdSaved marks the rows of every saved, unconfirmed export as held, so
// pairing leaves them as they are in the file. It first forgets a saved
// export with a row no longer stored. The caller holds c.mu.
func (c *Core) holdSaved() error {
	var ids []int64
	for id, e := range c.exports {
		if !e.saved {
			continue
		}
		txns, err := c.led.Txns(e.file.AccountID)
		if err != nil {
			return err
		}
		stored := map[int64]bool{}
		for _, x := range txns {
			stored[x.ID] = true
		}
		if slices.ContainsFunc(e.file.TxnIDs, func(t int64) bool { return !stored[t] }) {
			delete(c.exports, id)
			continue
		}
		ids = append(ids, e.file.TxnIDs...)
	}
	return c.led.Hold(ids)
}

// ConfirmExport records the saved build as imported and adds its new
// categories to the list. The user has already imported that file, so it is
// recorded as saved, not rebuilt; ConfirmBatch refuses ids that are gone or
// already exported. It backs the ledger up first; then recording, adding the
// categories, resetting the held rows and pairing are one transaction. An
// error means nothing was recorded and Confirm can be retried.
func (c *Core) ConfirmExport(accountID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ready(); err != nil {
		return err
	}
	kept, ok := c.exports[accountID]
	if !ok || !kept.saved {
		return errors.New("Save the file first, then import it.")
	}
	f := kept.file
	// VACUUM INTO can't run inside a transaction, so the backup comes first.
	if _, err := c.led.Backup(c.BackupDir(), c.cfg.Now()); err != nil {
		return c.fail("confirm export", fmt.Errorf("backup before confirming: %w", err))
	}
	err := c.atomic(func() error {
		if err := export.Confirm(c.led, f, c.cfg.Now()); err != nil {
			return err
		}
		delete(c.exports, accountID)
		if err := c.led.AddCategories(f.NewCategories...); err != nil {
			return notSaved("its new categories couldn't be added to the list", err)
		}
		if err := c.holdSaved(); err != nil {
			return notSaved("the saved exports' rows couldn't be held", err)
		}
		_, _, err := c.pairAll()
		return err
	})
	if err != nil {
		c.exports[accountID] = kept
		return c.fail("confirm export", err)
	}
	return nil
}

// SaveSheet writes every row of every wallet as one spreadsheet CSV to the
// path pick returns, and returns false when pick returns "" (cancelled). It
// reads the ledger and changes nothing in it, and leaves any kept build as it
// is. As in SaveExport, pick runs without c.mu. The file goes to a temp file
// beside path and is renamed into place, so a failed write leaves any file
// already at path alone.
func (c *Core) SaveSheet(pick func(defaultName string) string) (bool, error) {
	n, err := call(c, "save sheet", func() (int, error) { return export.Sheet(c.led, io.Discard) })
	if err != nil {
		return false, err
	}
	if n == 0 {
		return false, errors.New("Nothing to export.")
	}
	path := pick("finex " + c.cfg.Now().Format(time.DateOnly) + ".csv")
	if path == "" {
		return false, nil
	}
	err = callErr(c, "save sheet", func() error {
		tmp, err := writeTemp(path, func(w io.Writer) error {
			n, err := export.Sheet(c.led, w)
			if err == nil && n == 0 { // emptied while the dialog was open
				err = errors.New("Nothing to export.")
			}
			return err
		})
		if err != nil {
			return err
		}
		defer os.Remove(tmp) // gone already once renamed
		return os.Rename(tmp, path)
	})
	return err == nil, err
}

// ResetExports forgets every export, so each wallet's next file starts from
// its first row, then runs the rules and pairing over the reopened rows in the
// same transaction. It backs the ledger up to
// backups\finex-before-export-reset-* first and changes nothing if that fails. Built and saved exports are
// dropped, so a file made before the reset can't be confirmed after it. It
// returns the backup's path.
func (c *Core) ResetExports() (string, error) {
	return call(c, "reset exports", func() (string, error) {
		backup, err := c.led.BackupExportReset(c.BackupDir(), c.cfg.Now())
		if err != nil {
			return "", fmt.Errorf("backup before reset: %w", err)
		}
		// The reopened rows get the current rules and pairing, as any change
		// that can move a category does; all in one transaction.
		if err := c.atomic(func() error {
			if err := c.led.ResetExports(); err != nil {
				return err
			}
			_, _, err := c.pairAll()
			return err
		}); err != nil {
			return "", err
		}
		c.exports = map[string]*walletsExport{}
		return backup, nil
	})
}

// RemoveFile deletes the ingested file sha with its statements and rows (see
// ledger.RemoveFile), then runs the rules and pairing in the same transaction.
// It backs the ledger up to backups\finex-before-remove-file-* first and
// changes nothing if that fails. Every unsaved build is dropped, since the
// removal can change any wallet's next file. Saved ones stay, so an export
// already imported can still be confirmed: the ledger refuses to remove their
// rows.
func (c *Core) RemoveFile(sha string) (RemovedFile, error) {
	return call(c, "remove file", func() (RemovedFile, error) {
		if _, err := c.led.BackupRemoveFile(c.BackupDir(), c.cfg.Now()); err != nil {
			return RemovedFile{}, fmt.Errorf("backup before removing: %w", err)
		}
		var res ledger.RemovedFile
		if err := c.atomic(func() (err error) {
			if res, err = c.led.RemoveFile(sha); err != nil {
				return err
			}
			_, _, err = c.pairAll()
			return err
		}); err != nil {
			return RemovedFile{}, err
		}
		maps.DeleteFunc(c.exports, func(_ string, e *walletsExport) bool { return !e.saved })
		return RemovedFile(res), nil
	})
}
