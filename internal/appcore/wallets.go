package appcore

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"finex/internal/export"
	"finex/internal/export/spendee"
	"finex/internal/ledger"
	"finex/internal/money"
)

// BlockerView is one reason a statement stops its wallet's export.
type BlockerView struct {
	StatementID int64
	Reason      string
}

// WalletView is one row of the wallets overview.
type WalletView struct {
	AccountID, Wallet, Institution, Currency string
	Statements                               int
	From, To                                 string // earliest From, latest To; "" when none
	Blockers                                 []BlockerView
	Unexported, Uncategorized                int // every row not yet exported, whatever its date
	Exported                                 bool
}

// RowView is one stored row, with its amount as text.
type RowView struct{ Date, Description, Amount, Category string }

// StatementDetail is one statement with the rows stored under it.
type StatementDetail struct {
	ID                                  int64
	From, To, Opening, Closing, RowsSum string // RowsSum: Opening + Σ rows, "" without Opening
	Problems                            []string
	AcceptNote                          string
	Rows                                []RowView
}

// ExportView is a built export as the page shows it.
type ExportView struct {
	AccountID, Wallet, Name string
	Rows                    int // including the opening row
	Opening                 string
	Mapping                 []string // spendee.Mapping
	NewCategories           []string
	Saved                   bool
}

// walletsExport is the last build for one account, and whether it was saved.
type walletsExport struct {
	file  export.File
	saved bool
}

// ponytail: kept outside Core so this task leaves appcore.go alone; move it
// into a Core field when appcore.go is next edited. Inner maps are guarded by c.mu.
var walletsExports sync.Map // *Core → map[string]*walletsExport

// walletsBuilds returns c's builds by account ID. The caller holds c.mu.
func (c *Core) walletsBuilds() map[string]*walletsExport {
	m, _ := walletsExports.LoadOrStore(c, map[string]*walletsExport{})
	return m.(map[string]*walletsExport)
}

var errExportChanged = errors.New("The ledger changed since this export was built. Build it again.")

// Wallets lists every account with its coverage, blockers and row counts.
func (c *Core) Wallets() ([]WalletView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ready(); err != nil {
		return nil, err
	}
	accts, err := c.led.Accounts()
	if err != nil {
		return nil, c.fail("wallets", err)
	}
	out := []WalletView{}
	for _, a := range accts {
		w, err := c.walletView(a)
		if err != nil {
			return nil, c.fail("wallets", err)
		}
		out = append(out, w)
	}
	return out, nil
}

func (c *Core) walletView(a ledger.Account) (WalletView, error) {
	w := WalletView{AccountID: a.ID, Wallet: a.Wallet, Institution: a.Institution, Currency: a.Currency, Blockers: []BlockerView{}}
	sts, err := c.led.Statements(a.ID)
	if err != nil {
		return w, err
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
	bs, err := export.Blockers(c.led, a.ID)
	if err != nil {
		return w, err
	}
	for _, b := range bs {
		w.Blockers = append(w.Blockers, BlockerView{b.StatementID, b.Reason})
	}
	txns, err := c.led.Txns(a.ID)
	if err != nil {
		return w, err
	}
	for _, x := range txns {
		if x.BatchID == 0 {
			w.Unexported++
			if x.Category == "" {
				w.Uncategorized++
			}
		}
	}
	w.Exported, err = c.led.HasBatch(a.ID)
	return w, err
}

// walletsAccount looks up a non-blank account ID. The caller holds c.mu.
func (c *Core) walletsAccount(id string) (ledger.Account, error) {
	if strings.TrimSpace(id) == "" {
		return ledger.Account{}, errors.New("Pick a wallet first.")
	}
	a, ok, err := c.led.Account(id)
	if err != nil {
		return a, c.fail("account", err)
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
		return a, ledger.Statement{}, c.fail("statements", err)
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
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ready(); err != nil {
		return StatementDetail{}, err
	}
	a, s, err := c.walletsStatement(accountID, id)
	if err != nil {
		return StatementDetail{}, err
	}
	d, err := c.walletsDetail(a, s)
	if err != nil {
		return StatementDetail{}, c.fail("statement detail", err)
	}
	return d, nil
}

func (c *Core) walletsDetail(a ledger.Account, s ledger.Statement) (StatementDetail, error) {
	d := StatementDetail{ID: s.ID, From: s.From.Format(time.DateOnly), To: s.To.Format(time.DateOnly),
		Problems: slices.Concat([]string{}, s.Problems), AcceptNote: s.AcceptNote, Rows: []RowView{}}
	dec, ok := money.Decimals(a.Currency)
	if !ok {
		return d, fmt.Errorf("unknown currency %q", a.Currency)
	}
	text := func(m money.Minor) string { return money.Format(m, dec) }
	txns, err := c.led.Txns(a.ID)
	if err != nil {
		return d, err
	}
	var sum money.Minor
	for _, x := range txns {
		if x.StatementID != s.ID {
			continue
		}
		sum += x.Amount
		d.Rows = append(d.Rows, RowView{x.Date.Format(time.DateOnly), x.Description, text(x.Amount), x.Category})
	}
	if s.Opening != nil {
		d.Opening, d.RowsSum = text(*s.Opening), text(*s.Opening+sum)
	}
	if s.Closing != nil {
		d.Closing = text(*s.Closing)
	}
	return d, nil
}

// AcceptStatement records note for one of the account's statements, which
// clears its blockers. The id must belong to the account; the note must not
// be blank.
func (c *Core) AcceptStatement(accountID string, id int64, note string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ready(); err != nil {
		return err
	}
	if strings.TrimSpace(note) == "" {
		return errors.New("Write a note saying why this statement is accepted.")
	}
	if _, _, err := c.walletsStatement(accountID, id); err != nil {
		return err
	}
	if err := c.led.Accept(id, note); err != nil {
		return c.fail("accept statement", err)
	}
	return nil
}

// walletsBuild runs export.Build for the account. The caller holds c.mu.
func (c *Core) walletsBuild(accountID string) (ledger.Account, export.File, error) {
	a, err := c.walletsAccount(accountID)
	if err != nil {
		return a, export.File{}, err
	}
	f, err := export.Build(c.led, a, c.cfg.Now())
	var blocked *export.BlockedError
	if errors.As(err, &blocked) || errors.Is(err, export.ErrUncategorized) || errors.Is(err, export.ErrNothing) {
		return a, f, sentence(errors.New(strings.TrimPrefix(err.Error(), "export: ")))
	}
	if err != nil {
		return a, f, c.fail("build export", err)
	}
	return a, f, nil
}

// sameBuild reports whether two builds would write the same file for the
// same rows and flag the same new categories.
func sameBuild(a, b export.File) bool {
	return bytes.Equal(a.CSV, b.CSV) && slices.Equal(a.TxnIDs, b.TxnIDs) && slices.Equal(a.NewCategories, b.NewCategories)
}

// BuildExport builds the account's Spendee file and keeps it for SaveExport
// and ConfirmExport, replacing any earlier build.
func (c *Core) BuildExport(accountID string) (ExportView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ready(); err != nil {
		return ExportView{}, err
	}
	builds := c.walletsBuilds()
	delete(builds, accountID)
	a, f, err := c.walletsBuild(accountID)
	if err != nil {
		return ExportView{}, err
	}
	v := ExportView{AccountID: f.AccountID, Wallet: f.Wallet, Name: f.Name, Rows: len(f.TxnIDs),
		Mapping: slices.Clone(spendee.Mapping), NewCategories: slices.Concat([]string{}, f.NewCategories)}
	if f.Opening != nil {
		v.Rows++
		if v.Opening, err = amountText(*f.Opening, a.Currency); err != nil {
			return ExportView{}, c.fail("build export", err)
		}
	}
	builds[accountID] = &walletsExport{file: f}
	return v, nil
}

// SaveExport writes the kept build to the path pick returns, after checking
// a fresh build still matches it. New categories need newCategoriesOK. pick
// returning "" means the user cancelled: (false, nil).
func (c *Core) SaveExport(accountID string, newCategoriesOK bool, pick func(defaultName string) string) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ready(); err != nil {
		return false, err
	}
	kept, ok := c.walletsBuilds()[accountID]
	if !ok {
		return false, errors.New("Build the export first.")
	}
	_, f, err := c.walletsBuild(accountID)
	if err != nil {
		return false, err
	}
	if !sameBuild(f, kept.file) {
		return false, errExportChanged
	}
	if len(f.NewCategories) > 0 && !newCategoriesOK {
		return false, errors.New(`Check the new category names and tick "These names are right".`)
	}
	path := pick(f.Name)
	if path == "" {
		return false, nil
	}
	if err := os.WriteFile(path, f.CSV, 0o644); err != nil {
		return false, c.fail("save export", err)
	}
	kept.saved = true
	return true, nil
}

// ConfirmExport records the saved build as imported into Spendee, after
// checking a fresh build still matches it, and adds its new categories to
// the list.
func (c *Core) ConfirmExport(accountID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ready(); err != nil {
		return err
	}
	builds := c.walletsBuilds()
	kept, ok := builds[accountID]
	if !ok || !kept.saved {
		return errors.New("Save the file first, then import it into Spendee.")
	}
	_, f, err := c.walletsBuild(accountID)
	if err != nil {
		return err
	}
	if !sameBuild(f, kept.file) {
		return errExportChanged
	}
	if err := export.Confirm(c.led, filepath.Join(c.cfg.DataDir, "backups"), f, c.cfg.Now()); err != nil {
		return c.fail("confirm export", err)
	}
	delete(builds, accountID)
	if err := c.appendCategories(f.NewCategories...); err != nil {
		return c.fail("confirm export categories", err)
	}
	return nil
}
