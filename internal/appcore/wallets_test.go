package appcore

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"finex/internal/export"
	"finex/internal/ingest"
	"finex/internal/ledger"
	"finex/internal/ledger/ledgertest"
	"finex/internal/money"
	"finex/internal/statement"
)

const walletsJan = "statement_11111111_CAD_2024-01-01_2024-01-31.csv"

func walletsFixture(name string) string {
	return filepath.Join("..", "parsers", "wise", "testdata", name)
}

func walletsAccount(id, match string) ledger.Account {
	return ledger.Account{ID: id, Institution: "Wise", Kind: statement.Multicurrency,
		Formats: []string{"wise-balance-csv"}, Currency: "CAD", Wallet: "Wise " + id, Match: match}
}

// walletsCategorizeAll gives every unexported row of the account the category cat.
func walletsCategorizeAll(t *testing.T, c *Core, accountID, cat string) {
	t.Helper()
	for _, x := range ledgertest.Txns(t, c.led, accountID) {
		if x.BatchID == 0 {
			ledgertest.SetCategory(t, c.led, x.ID, cat)
		}
	}
}

// walletsReady adds account "a" with the January Wise fixture, all in "Food".
func walletsReady(t *testing.T, c *Core) {
	t.Helper()
	addTestAccount(t, c, walletsAccount("a", "11111111"))
	ingestFixture(t, c, walletsFixture(walletsJan))
	if err := c.led.AddCategories("Food"); err != nil {
		t.Fatal(err)
	}
	walletsCategorizeAll(t, c, "a", "Food")
}

// walletsIngestRed commits the January fixture with a wrong closing, so the
// stored statement has a problem.
func walletsIngestRed(t *testing.T, c *Core) {
	t.Helper()
	data, err := os.ReadFile(walletsFixture(walletsJan))
	if err != nil {
		t.Fatal(err)
	}
	p := ingest.Prepare(c.reg, c.led, statement.NewFile(walletsJan, data, c.pdf(context.Background())))
	if len(p.Statements) != 1 {
		t.Fatalf("Prepare: %d statements, Err %q", len(p.Statements), p.Err)
	}
	wrong := money.Minor(99999)
	p.Statements[0].St.Closing = &wrong
	if _, err := ingest.Commit(c.reg, c.led, p, c.cfg.Now()); err != nil {
		t.Fatal(err)
	}
}

func walletByID(t *testing.T, c *Core, id string) WalletView {
	t.Helper()
	ws, err := c.Wallets()
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range ws {
		if w.AccountID == id {
			return w
		}
	}
	t.Fatalf("Wallets() has no %q", id)
	return WalletView{}
}

func TestWalletsShowsBlocker(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, walletsAccount("a", "11111111"))
	walletsIngestRed(t, c)

	w := walletByID(t, c, "a")
	// The statement has two reasons (problems and the closing balance) but is listed once.
	if len(w.Blockers) != 1 || w.Blockers[0].Period != "2024-01-01 to 2024-01-31" {
		t.Fatalf("Blockers = %+v, want one for 2024-01-01 to 2024-01-31", w.Blockers)
	}
	if w.Statements != 1 || w.From != "2024-01-01" || w.To != "2024-01-31" || w.Unexported == 0 || w.Exported {
		t.Errorf("WalletView = %+v", w)
	}
	d, err := c.StatementDetail("a", w.Blockers[0].StatementID)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Blockers) != 2 || d.Blockers[0] != "problems not accepted" || !strings.HasPrefix(d.Blockers[1], "rows add up to ") {
		t.Errorf("StatementDetail.Blockers = %q", d.Blockers)
	}
	if d.ID != w.Blockers[0].StatementID || len(d.Rows) == 0 || len(d.Problems) == 0 {
		t.Errorf("StatementDetail = %+v", d)
	}
	if d.Closing != "999.99" || d.RowsSum == "" || d.RowsSum == d.Closing {
		t.Errorf("Closing %q, RowsSum %q: want 999.99 and a different sum", d.Closing, d.RowsSum)
	}
	sts, err := c.led.Statements("a")
	if err != nil || len(sts) != 1 || sts[0].Opening == nil {
		t.Fatalf("Statements = %+v, %v", sts, err)
	}
	txns, err := c.led.Txns("a")
	if err != nil {
		t.Fatal(err)
	}
	sum := *sts[0].Opening
	for _, x := range txns {
		sum += x.Amount
	}
	want := money.Format(max(sum-99999, 99999-sum), 2)
	if d.OffBy != want || d.OffBy == "" || d.OffBy[0] == '-' {
		t.Errorf("OffBy = %q, want %q", d.OffBy, want)
	}
}

func TestAcceptStatementWrongAccount(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, walletsAccount("a", "11111111"))
	addTestAccount(t, c, walletsAccount("b", "33333333"))
	walletsIngestRed(t, c)
	id := walletByID(t, c, "a").Blockers[0].StatementID

	if err := c.AcceptStatement("b", id, "checked with the bank"); err == nil {
		t.Error("accepting account a's statement under b: no error")
	}
	if err := c.AcceptStatement("a", id, "   "); err == nil {
		t.Error("blank note: no error")
	}
	if _, err := c.StatementDetail("b", id); err == nil {
		t.Error("StatementDetail of a's statement under b: no error")
	}
	if len(walletByID(t, c, "a").Blockers) == 0 {
		t.Fatal("a refused accept cleared the blocker")
	}
	if err := c.AcceptStatement("a", id, "checked with the bank"); err != nil {
		t.Fatal(err)
	}
	if bs := walletByID(t, c, "a").Blockers; len(bs) != 0 {
		t.Errorf("after accept, Blockers = %+v", bs)
	}
}

func TestAcceptStatementRefusesNonBlocker(t *testing.T) {
	c, _ := newTestCore(t)
	detailTwo(t, c)
	v, err := c.WalletDetail("a")
	if err != nil {
		t.Fatal(err)
	}
	feb, jan := v.Statements[0], v.Statements[1]
	err = c.AcceptStatement("a", jan.ID, "just in case")
	if err == nil || err.Error() != "Statement 2026-01-01 to 2026-01-31 has nothing to accept." {
		t.Errorf("accepting balanced January: err = %v", err)
	}
	if v, err = c.WalletDetail("a"); err != nil || v.Statements[1].Status != "balanced" || v.Statements[1].AcceptNote != "" {
		t.Errorf("January after the refused accept = %+v, err %v; want balanced with no note", v.Statements[1], err)
	}
	if err := c.AcceptStatement("a", feb.ID, "checked by hand"); err != nil {
		t.Fatalf("accepting the blocker: %v", err)
	}
	if err := c.AcceptStatement("a", feb.ID, "again"); err == nil {
		t.Error("accepting an already accepted statement: no error")
	}
	if v, err = c.WalletDetail("a"); err != nil || v.Statements[0].AcceptNote != "checked by hand" {
		t.Errorf("the second accept replaced the note: %+v, err %v", v.Statements[0], err)
	}
}

func TestExportRoundTrip(t *testing.T) {
	c, _ := newTestCore(t)
	walletsReady(t, c)

	v, err := c.BuildExport("a")
	if err != nil {
		t.Fatal(err)
	}
	if v.Wallet != "Wise a" || v.Rows == 0 || len(v.Steps) == 0 || v.Saved {
		t.Errorf("ExportView = %+v", v)
	}
	built := slices.Clone(c.exports["a"].file.CSV)

	path := filepath.Join(t.TempDir(), "out.csv")
	var offered string
	saved, err := c.SaveExport("a", false, func(name string) string { offered = name; return path })
	if err != nil || !saved {
		t.Fatalf("SaveExport = %v, %v", saved, err)
	}
	if offered != v.Name {
		t.Errorf("pick got %q, want %q", offered, v.Name)
	}
	disk, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(disk, built) {
		t.Fatalf("file on disk differs from the build (err %v)", err)
	}
	if err := c.ConfirmExport("a"); err != nil {
		t.Fatal(err)
	}
	backups, _ := os.ReadDir(filepath.Join(c.cfg.DataDir, "backups"))
	if len(backups) != 1 {
		t.Errorf("%d backups, want 1", len(backups))
	}
	if w := walletByID(t, c, "a"); w.Unexported != 0 || !w.Exported {
		t.Errorf("after confirm, WalletView = %+v", w)
	}
	if err := c.ConfirmExport("a"); err == nil {
		t.Error("second ConfirmExport: no error")
	}
}

// TestConfirmExportRecordsSavedBuild: Confirm comes after the import, so it
// records the file that was saved, even if the ledger changed since.
func TestConfirmExportRecordsSavedBuild(t *testing.T) {
	c, _ := newTestCore(t)
	walletsReady(t, c)
	savedExport(t, c)
	saved := slices.Clone(c.exports["a"].file.TxnIDs)
	txns, _ := c.led.Txns("a")
	ledgertest.SetCategory(t, c.led, txns[0].ID, "Groceries")
	if err := c.ConfirmExport("a"); err != nil {
		t.Fatalf("ConfirmExport after a recategorization: %v", err)
	}
	after, _ := c.led.Txns("a")
	var exported []int64
	for _, x := range after {
		if x.BatchID != 0 {
			exported = append(exported, x.ID)
		}
	}
	slices.Sort(exported)
	slices.Sort(saved)
	if !slices.Equal(exported, saved) {
		t.Errorf("exported ids %v, want the saved build's %v", exported, saved)
	}
	if got, _ := c.led.Categories(); slices.Contains(got, "Groceries") {
		t.Errorf("Categories() = %q; Groceries wasn't in the saved file", got)
	}
}

func TestSaveExportRefusesChangedLedger(t *testing.T) {
	c, _ := newTestCore(t)
	walletsReady(t, c)
	if _, err := c.BuildExport("a"); err != nil {
		t.Fatal(err)
	}
	txns, _ := c.led.Txns("a")
	ledgertest.SetCategory(t, c.led, txns[0].ID, "Food", "moved")
	path := filepath.Join(t.TempDir(), "out.csv")
	if _, err := c.SaveExport("a", false, func(string) string { return path }); err == nil {
		t.Error("SaveExport after a recategorization: no error")
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("the file was written")
	}
}

// TestSaveExportDialogHoldsNoLock: other calls run while the save dialog is
// open, and a change made meanwhile refuses the save.
func TestSaveExportDialogHoldsNoLock(t *testing.T) {
	c, _ := newTestCore(t)
	walletsReady(t, c)
	if _, err := c.BuildExport("a"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "out.csv")
	_, err := c.SaveExport("a", false, func(string) string {
		listed := make(chan struct{})
		go func() { c.PendingFiles(); close(listed) }()
		select {
		case <-listed:
		case <-time.After(2 * time.Second):
			t.Error("another call waited for the save dialog")
		}
		txns, _ := c.led.Txns("a")
		if err := c.led.SetCategoryEach([]ledger.CategoryChange{{ID: txns[0].ID, Category: "Food", Labels: []string{"moved"}}}); err != nil {
			t.Error(err)
		}
		return path
	})
	if err == nil {
		t.Error("SaveExport after a change made during the dialog: no error")
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("the file was written")
	}
}

func TestSaveExportNeedsNewCategoryOK(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, walletsAccount("a", "11111111"))
	if err := c.led.AddCategories("Food"); err != nil {
		t.Fatal(err)
	}
	opening, closing := money.Minor(10000), money.Minor(12500)
	day := time.Date(2024, 3, 5, 0, 0, 0, 0, time.UTC)
	st := statement.Statement{Account: "11111111", Currency: "CAD", Kind: statement.Multicurrency,
		From: time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2024, 3, 31, 0, 0, 0, 0, time.UTC),
		Opening: &opening, Closing: &closing,
		Txns: []statement.Txn{{Date: day, Amount: 2500, Description: "PAYROLL ACME", SourceID: "P-1"}}}
	if _, err := c.led.Ingest(ledger.FileRecord{SHA: "sev", Name: "sev.csv", ParserID: "wise-balance-csv", IngestedAt: c.cfg.Now()},
		[]ledger.StatementRecord{{AccountID: "a", IDMethod: "content", St: st}}); err != nil {
		t.Fatal(err)
	}
	walletsCategorizeAll(t, c, "a", "Severance")

	v, err := c.BuildExport("a")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Severance"}; !slices.Equal(v.NewCategories, want) || v.Rows != 1 || v.StartingAmount != "100.00" {
		t.Errorf("ExportView = %+v, want NewCategories %q, 1 row, starting amount 100.00", v, want)
	}
	path := filepath.Join(t.TempDir(), "out.csv")
	pick := func(string) string { return path }
	if _, err := c.SaveExport("a", false, pick); err == nil {
		t.Error("SaveExport without newCategoriesOK: no error")
	}
	if saved, err := c.SaveExport("a", true, pick); err != nil || !saved {
		t.Fatalf("SaveExport(true) = %v, %v", saved, err)
	}
	if err := c.ConfirmExport("a"); err != nil {
		t.Fatal(err)
	}
	got, _ := c.led.Categories()
	if !slices.Contains(got, "Severance") || slices.Contains(got, "Opening balance") {
		t.Errorf("Categories() = %q, want Severance added and no Opening balance", got)
	}
	if d, err := c.WalletDetail("a"); err != nil || d.StartingAmount != "100.00" {
		t.Errorf("WalletDetail after confirm: StartingAmount = %q, %v; want the stored 100.00", d.StartingAmount, err)
	}
}

func TestBuildExportUnknownAccount(t *testing.T) {
	c, _ := newTestCore(t)
	walletsReady(t, c)
	for _, id := range []string{"", "  ", "nope"} {
		if _, err := c.BuildExport(id); err == nil {
			t.Errorf("BuildExport(%q): no error", id)
		}
		if _, err := c.StatementDetail(id, 1); err == nil {
			t.Errorf("StatementDetail(%q): no error", id)
		}
		if _, err := c.WalletDetail(id); err == nil {
			t.Errorf("WalletDetail(%q): no error", id)
		}
	}
}

func TestBuildExportSentences(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, walletsAccount("a", "11111111"))
	ingestFixture(t, c, walletsFixture(walletsJan))
	_, err := c.BuildExport("a")
	if err == nil || err.Error() != "Uncategorized transactions: 4 of 4 rows have no category." {
		t.Errorf("BuildExport uncategorized = %v", err)
	}
}

func TestSaveExportCancelled(t *testing.T) {
	c, _ := newTestCore(t)
	walletsReady(t, c)
	if _, err := c.BuildExport("a"); err != nil {
		t.Fatal(err)
	}
	saved, err := c.SaveExport("a", false, func(string) string { return "" })
	if saved || err != nil {
		t.Errorf("SaveExport cancelled = %v, %v; want false, nil", saved, err)
	}
	if err := c.ConfirmExport("a"); err == nil {
		t.Error("ConfirmExport with nothing saved: no error")
	}
	if has, _ := c.led.HasBatch("a"); has {
		t.Error("a batch was recorded")
	}
}

// TestWalletsSetsState: each row of Wallets() carries the state the page
// shows, one wallet per state.
func TestWalletsSetsState(t *testing.T) {
	for _, tc := range []struct {
		state string
		core  func(t *testing.T) *Core
	}{
		{"uncategorized", func(t *testing.T) *Core {
			c, _ := newTestCore(t)
			addTestAccount(t, c, walletsAccount("a", "11111111"))
			ingestFixture(t, c, walletsFixture(walletsJan))
			return c
		}},
		{"ready", func(t *testing.T) *Core { // YNAB imports no categories
			c, _ := newTestCore(t)
			addTestAccount(t, c, walletsAccount("a", "11111111"))
			ingestFixture(t, c, walletsFixture(walletsJan))
			if err := c.SetExportFormat("ynab"); err != nil {
				t.Fatal(err)
			}
			return c
		}},
		{"nothing new", func(t *testing.T) *Core {
			c, _ := newTestCore(t)
			addTestAccount(t, c, walletsAccount("a", "11111111"))
			return c
		}},
		{"ready", func(t *testing.T) *Core {
			c, _ := newTestCore(t)
			walletsReady(t, c)
			return c
		}},
	} {
		t.Run(tc.state, func(t *testing.T) {
			if got := walletByID(t, tc.core(t), "a").State; got != tc.state {
				t.Errorf("State = %q, want %q", got, tc.state)
			}
		})
	}
}

func TestWalletsEmpty(t *testing.T) {
	c, _ := newTestCore(t)
	ws, err := c.Wallets()
	if err != nil || ws == nil || len(ws) != 0 {
		t.Errorf("Wallets() = %#v, %v; want an empty slice", ws, err)
	}
}

// walletsWiseCSV writes a one-row Wise statement for account 11111111 into a
// temp dir and returns its path. balance is the running balance after the row.
func walletsWiseCSV(t *testing.T, from, to, id, date, amount, balance string) string {
	t.Helper()
	head, err := os.ReadFile(walletsFixture(walletsJan))
	if err != nil {
		t.Fatal(err)
	}
	header, _, _ := bytes.Cut(head, []byte("\n"))
	row := id + "," + date + "," + date + " 09:00:00.000," + amount + ",CAD,Sample row,," + balance + ",,,,,,,,,,,,0.00,,,"
	path := filepath.Join(t.TempDir(), "statement_11111111_CAD_"+from+"_"+to+".csv")
	if err := os.WriteFile(path, []byte(string(header)+"\n"+row+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestConfirmExportSweepsRowsBeforeAnchor: an earlier statement committed
// between Save and Confirm of the first export holds rows that the saved
// opening already counts, so the next export must leave them out.
func TestConfirmExportSweepsRowsBeforeAnchor(t *testing.T) {
	c, _ := newTestCore(t)
	walletsReady(t, c)
	savedExport(t, c)
	first := c.exports["a"].file
	// December opens at 20.00 and closes at 0.00, where January opens.
	ingestFixture(t, c, walletsWiseCSV(t, "2023-12-01", "2023-12-31", "DEC-1", "15-12-2023", "-20.00", "0.00"))
	walletsCategorizeAll(t, c, "a", "Food")
	if err := c.ConfirmExport("a"); err != nil {
		t.Fatal(err)
	}

	// February continues from January's closing of 37.16.
	ingestFixture(t, c, walletsWiseCSV(t, "2024-02-01", "2024-02-29", "FEB-1", "02-02-2024", "-7.16", "30.00"))
	walletsCategorizeAll(t, c, "a", "Food")
	if _, err := c.BuildExport("a"); err != nil {
		t.Fatal(err)
	}
	next := c.exports["a"].file
	txns, err := c.led.Txns("a")
	if err != nil {
		t.Fatal(err)
	}
	amount := map[int64]money.Minor{}
	for _, x := range txns {
		amount[x.ID] = x.Amount
		if x.Date.Before(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)) && slices.Contains(next.TxnIDs, x.ID) {
			t.Error("the next export holds the December row, which the first opening already counts")
		}
	}
	var total money.Minor
	if first.Opening != nil {
		total = *first.Opening
	}
	for _, id := range slices.Concat(first.TxnIDs, next.TxnIDs) {
		total += amount[id]
	}
	sts, err := c.led.Statements("a")
	if err != nil {
		t.Fatal(err)
	}
	last := sts[len(sts)-1]
	if last.Closing == nil {
		t.Fatal("February has no closing")
	}
	if total != *last.Closing {
		t.Errorf("exported opening and rows sum to %d, want February's closing %d", total, *last.Closing)
	}
}

// TestEmptyListsAreNotNil checks that a statement without problems and an
// export without new categories send [] to the page, not null, and that a
// balanced statement has equal sums and no OffBy.
func TestEmptyListsAreNotNil(t *testing.T) {
	c, _ := newTestCore(t)
	walletsReady(t, c)
	sts, err := c.led.Statements("a")
	if err != nil || len(sts) != 1 {
		t.Fatalf("Statements = %d, %v", len(sts), err)
	}
	d, err := c.StatementDetail("a", sts[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if d.RowsSum == "" || d.RowsSum != d.Closing || d.OffBy != "" {
		t.Errorf("RowsSum %q, Closing %q, OffBy %q: want equal sums and no OffBy", d.RowsSum, d.Closing, d.OffBy)
	}
	if len(d.Problems) != 0 || d.Problems == nil {
		t.Errorf("StatementDetail.Problems = %#v, want empty and non-nil", d.Problems)
	}
	if len(d.Blockers) != 0 || d.Blockers == nil {
		t.Errorf("StatementDetail.Blockers = %#v, want empty and non-nil", d.Blockers)
	}
	v, err := c.BuildExport("a")
	if err != nil {
		t.Fatal(err)
	}
	if len(v.NewCategories) != 0 || v.NewCategories == nil {
		t.Errorf("ExportView.NewCategories = %#v, want empty and non-nil", v.NewCategories)
	}
}

// detailStatement is a synthetic CAD statement for account id with rows
// amounts; opening and closing are the printed balances.
func detailStatement(id string, from, to time.Time, opening, closing money.Minor, problems []string, amounts ...money.Minor) ledger.StatementRecord {
	var txns []statement.Txn
	for i, a := range amounts {
		d := from.AddDate(0, 0, i)
		txns = append(txns, statement.Txn{Date: d, Amount: a, Description: fmt.Sprintf("ROW %s %d", from.Format("0102"), i), SourceID: fmt.Sprintf("%s-%d", from.Format("0102"), i)})
	}
	return ledger.StatementRecord{AccountID: id, IDMethod: "content", Problems: problems,
		St: statement.Statement{Account: "11111111", Currency: "CAD", Kind: statement.Multicurrency, From: from, To: to,
			Opening: &opening, Closing: &closing, Txns: txns}}
}

func detailDay(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }

// detailTwo stores a balanced January and a red February for account "a".
func detailTwo(t *testing.T, c *Core) {
	t.Helper()
	addTestAccount(t, c, walletsAccount("a", "11111111"))
	jan := detailStatement("a", detailDay(1, 1), detailDay(1, 31), 10000, 7500, nil, -2000, -500)
	feb := detailStatement("a", detailDay(2, 1), detailDay(2, 28), 7500, 9999, []string{"closing doesn't match"}, -1000, 2000, -300)
	detailStore(t, c, jan, feb)
}

// detailStore stores each statement as a file of its own, named after its
// place in sts.
func detailStore(t *testing.T, c *Core, sts ...ledger.StatementRecord) {
	t.Helper()
	for i, st := range sts {
		f := ledger.FileRecord{SHA: fmt.Sprintf("sha%d", i), Name: fmt.Sprintf("stmt-%d.csv", i), ParserID: "wise-balance-csv", IngestedAt: c.cfg.Now()}
		if _, err := c.led.Ingest(f, []ledger.StatementRecord{st}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestWalletDetailNewestFirst(t *testing.T) {
	c, _ := newTestCore(t)
	detailTwo(t, c)
	txns, _ := c.led.Txns("a")
	ledgertest.SetCategory(t, c.led, txns[0].ID, "Food", "weekly", "cash")
	v, err := c.WalletDetail("a")
	if err != nil {
		t.Fatal(err)
	}
	if v.AccountID != "a" || v.Wallet != "Wise a" || v.Currency != "CAD" || v.State != "red" || v.StartingAmount != "100.00" {
		t.Errorf("header = %+v", v)
	}
	if len(v.Statements) != 2 || v.Statements[0].From != "2026-02-01" || v.Statements[1].From != "2026-01-01" {
		t.Fatalf("statements = %+v, want February then January", v.Statements)
	}
	jan := v.Statements[1]
	if jan.File != "stmt-0.csv" || jan.To != "2026-01-31" || jan.Status != "balanced" ||
		jan.Opening != "100.00" || jan.Closing != "75.00" || jan.RowsSum != "75.00" || jan.OffBy != "" {
		t.Errorf("January = %+v", jan)
	}
	if len(jan.Rows) != 2 || jan.Rows[0].Amount != "-20.00" || jan.Rows[0].Description != "ROW 0101 0" || jan.Rows[1].Amount != "-5.00" {
		t.Fatalf("January rows = %+v", jan.Rows)
	}
	if r := jan.Rows[0]; r.Category != "Food" || !slices.Equal(r.Labels, []string{"weekly", "cash"}) || r.Date != "2026-01-01" || r.ID == 0 {
		t.Errorf("January row 0 = %+v", r)
	}
	if r := jan.Rows[1]; r.Labels == nil || len(r.Labels) != 0 {
		t.Errorf("an unlabelled row's Labels = %#v, want empty and non-nil", r.Labels)
	}
}

// The wallet's balance is its starting amount plus every stored row, set
// against the newest statement's printed closing.
func TestWalletDetailBalance(t *testing.T) {
	c, _ := newTestCore(t)
	detailTwo(t, c)
	want := WalletBalance{Amount: "82.00", Date: "2026-02-28", Bank: "99.99", OffBy: "17.99"}
	if v, err := c.WalletDetail("a"); err != nil || v.Balance != want {
		t.Errorf("Balance = %+v, %v; want %+v", v.Balance, err, want)
	}
	// An export stores the starting amount; the balance doesn't change.
	txns, _ := c.led.Txns("a")
	opening := money.Minor(10000)
	if _, err := c.led.ConfirmBatch("a", []int64{txns[0].ID}, &opening, detailDay(1, 1), c.cfg.Now()); err != nil {
		t.Fatal(err)
	}
	if v, err := c.WalletDetail("a"); err != nil || v.Balance != want {
		t.Errorf("Balance after an export = %+v, %v; want %+v", v.Balance, err, want)
	}
}

// Once the user accepts the gap, the balance says so.
func TestWalletDetailBalanceAccepted(t *testing.T) {
	c, _ := newTestCore(t)
	detailTwo(t, c)
	if err := c.AcceptStatement("a", walletByID(t, c, "a").Blockers[0].StatementID, "Sample note"); err != nil {
		t.Fatal(err)
	}
	want := WalletBalance{Amount: "82.00", Date: "2026-02-28", Bank: "99.99", OffBy: "17.99", Accepted: true}
	if v, err := c.WalletDetail("a"); err != nil || v.Balance != want {
		t.Errorf("Balance = %+v, %v; want %+v", v.Balance, err, want)
	}
}

// An older statement stored between saving the first export and confirming it
// isn't in the budgeting app, whose starting amount already counts its rows.
// It closes away from the next opening, which doesn't change the app's figure.
func TestWalletDetailBalanceLateOlderStatement(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, walletsAccount("a", "11111111"))
	if err := c.led.AddCategories("Food"); err != nil {
		t.Fatal(err)
	}
	feb := detailStatement("a", detailDay(2, 1), detailDay(2, 28), 7500, 8200, nil, -1000, 1700)
	detailStore(t, c, feb)
	walletsCategorizeAll(t, c, "a", "Food")
	if _, err := c.BuildExport("a"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "out.csv")
	if saved, err := c.SaveExport("a", false, func(string) string { return path }); err != nil || !saved {
		t.Fatalf("SaveExport = %v, %v", saved, err)
	}
	jan := detailStatement("a", detailDay(1, 1), detailDay(1, 31), 10000, 7400, nil, -2600)
	if _, err := c.led.Ingest(ledger.FileRecord{SHA: "older", Name: "older.csv", ParserID: "wise-balance-csv", IngestedAt: c.cfg.Now()}, []ledger.StatementRecord{jan}); err != nil {
		t.Fatal(err)
	}
	if err := c.ConfirmExport("a"); err != nil {
		t.Fatal(err)
	}
	want := WalletBalance{Amount: "82.00", Date: "2026-02-28", Bank: "82.00"}
	if v, err := c.WalletDetail("a"); err != nil || v.Balance != want || v.StartingAmount != "75.00" {
		t.Errorf("Balance = %+v, starting amount %q, %v; want %+v and 75.00", v.Balance, v.StartingAmount, err, want)
	}
}

// Of several statements ending on the newest day, one that disagrees with the
// balance is shown, then one that prints a closing.
func TestWalletDetailBalanceSameEnd(t *testing.T) {
	for _, tc := range []struct {
		name          string
		first, second *money.Minor // printed closings
		bank, offBy   string
	}{
		{"second disagrees", new(money.Minor(8200)), new(money.Minor(9999)), "99.99", "17.99"},
		{"first prints none", nil, new(money.Minor(8200)), "82.00", ""},
	} {
		c, _ := newTestCore(t)
		addTestAccount(t, c, walletsAccount("a", "11111111"))
		whole := detailStatement("a", detailDay(2, 1), detailDay(2, 28), 7500, 0, nil, 700)
		half := detailStatement("a", detailDay(2, 15), detailDay(2, 28), 8200, 0, nil)
		whole.St.Closing, half.St.Closing = tc.first, tc.second
		detailStore(t, c, whole, half)
		want := WalletBalance{Amount: "82.00", Date: "2026-02-28", Bank: tc.bank, OffBy: tc.offBy}
		if v, err := c.WalletDetail("a"); err != nil || v.Balance != want {
			t.Errorf("%s: Balance = %+v, %v; want %+v", tc.name, v.Balance, err, want)
		}
	}
}

// Nothing to compare with, or no opening to start from, isn't an agreement.
func TestWalletDetailBalanceUnknown(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, walletsAccount("a", "11111111"))
	if v, err := c.WalletDetail("a"); err != nil || v.Balance != (WalletBalance{}) {
		t.Errorf("no statements: Balance = %+v, %v; want empty", v.Balance, err)
	}
	st := detailStatement("a", detailDay(1, 1), detailDay(1, 31), 10000, 7500, nil, -2500)
	st.St.Opening, st.St.Closing = nil, nil
	f := ledger.FileRecord{SHA: "sha", Name: "stmt.csv", ParserID: "wise-balance-csv", IngestedAt: c.cfg.Now()}
	if _, err := c.led.Ingest(f, []ledger.StatementRecord{st}); err != nil {
		t.Fatal(err)
	}
	if v, err := c.WalletDetail("a"); err != nil || v.Balance != (WalletBalance{}) {
		t.Errorf("no printed opening: Balance = %+v, %v; want empty", v.Balance, err)
	}
}

func TestWalletDetailExported(t *testing.T) {
	c, _ := newTestCore(t)
	detailTwo(t, c)
	txns, _ := c.led.Txns("a")
	at := time.Date(2026, 3, 5, 12, 0, 0, 0, time.UTC)
	if _, err := c.led.ConfirmBatch("a", []int64{txns[0].ID}, nil, detailDay(1, 1), at); err != nil {
		t.Fatal(err)
	}
	v, err := c.WalletDetail("a")
	if err != nil {
		t.Fatal(err)
	}
	jan := v.Statements[1]
	if jan.Rows[0].Exported != "2026-03-05" || jan.Rows[1].Exported != "" {
		t.Errorf("January Exported = %q, %q; want 2026-03-05 and empty", jan.Rows[0].Exported, jan.Rows[1].Exported)
	}
	for _, r := range v.Statements[0].Rows {
		if r.Exported != "" {
			t.Errorf("February row %d Exported = %q, want empty", r.ID, r.Exported)
		}
	}
}

func TestWalletDetailRedStatement(t *testing.T) {
	c, _ := newTestCore(t)
	detailTwo(t, c)
	v, err := c.WalletDetail("a")
	if err != nil {
		t.Fatal(err)
	}
	feb := v.Statements[0]
	// 75.00 - 10.00 + 20.00 - 3.00 = 82.00 against a printed 99.99.
	if feb.Status != "red" || feb.RowsSum != "82.00" || feb.Closing != "99.99" || feb.OffBy != "17.99" {
		t.Errorf("February = %+v", feb)
	}
	if v.Statements[1].Status != "balanced" {
		t.Errorf("January Status = %q, want balanced", v.Statements[1].Status)
	}
	if feb.AcceptNote != "" {
		t.Errorf("February AcceptNote = %q before accepting, want empty", feb.AcceptNote)
	}
	// A statement's detail lists only its own reasons.
	for i, wantN := range []int{2, 0} {
		if d, err := c.StatementDetail("a", v.Statements[i].ID); err != nil || len(d.Blockers) != wantN {
			t.Errorf("%s detail: Blockers %q, %v; want %d", v.Statements[i].From, d.Blockers, err, wantN)
		}
	}
	// Accepted: no longer a blocker, but it still doesn't add up.
	if err := c.AcceptStatement("a", feb.ID, "checked by hand"); err != nil {
		t.Fatal(err)
	}
	v, err = c.WalletDetail("a")
	if err != nil {
		t.Fatal(err)
	}
	if got := v.Statements[0]; got.Status != "accepted" || got.OffBy != "17.99" || got.AcceptNote != "checked by hand" || v.State == "red" {
		t.Errorf("after Accept: %+v, State %q", got, v.State)
	}
}

// A statement whose own arithmetic adds up but opens away from the previous
// closing is a blocker until accepted; then it is tagged accepted, with no Off by.
func TestWalletDetailAcceptedChainBreak(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, walletsAccount("a", "11111111"))
	jan := detailStatement("a", detailDay(1, 1), detailDay(1, 31), 10000, 7500, nil, -2500)
	feb := detailStatement("a", detailDay(2, 1), detailDay(2, 28), 8000, 7000, nil, -1000) // opens at 80.00, January closed at 75.00
	for i, st := range []ledger.StatementRecord{jan, feb} {
		f := ledger.FileRecord{SHA: fmt.Sprintf("sha%d", i), Name: fmt.Sprintf("stmt-%d.csv", i), ParserID: "wise-balance-csv", IngestedAt: c.cfg.Now()}
		if _, err := c.led.Ingest(f, []ledger.StatementRecord{st}); err != nil {
			t.Fatal(err)
		}
	}
	v, err := c.WalletDetail("a")
	if err != nil {
		t.Fatal(err)
	}
	if got := v.Statements[0]; got.Status != "red" || got.OffBy != "" || got.AcceptNote != "" {
		t.Fatalf("February before Accept = %+v, want red with no Off by", got)
	}
	if err := c.AcceptStatement("a", v.Statements[0].ID, "opening carried over by hand"); err != nil {
		t.Fatal(err)
	}
	if v, err = c.WalletDetail("a"); err != nil {
		t.Fatal(err)
	}
	if got := v.Statements[0]; got.Status != "accepted" || got.OffBy != "" || got.AcceptNote != "opening carried over by hand" {
		t.Errorf("February after Accept = %+v, want accepted with its note and no Off by", got)
	}
}

func TestWalletDetailEmptyAccount(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, walletsAccount("a", "11111111"))
	v, err := c.WalletDetail("a")
	if err != nil {
		t.Fatal(err)
	}
	if v.Statements == nil || len(v.Statements) != 0 || v.State != "nothing new" || v.StartingAmount != "" {
		t.Errorf("WalletDetail = %#v, want empty non-nil Statements, state nothing new and no starting amount", v)
	}
}

// TestRemoveAccountForgetsSavedExport: removing an account with a saved,
// unconfirmed export drops that export, so later builds don't hold its
// deleted rows.
func TestRemoveAccountForgetsSavedExport(t *testing.T) {
	c, _ := newTestCore(t)
	walletsReady(t, c)
	if _, err := c.BuildExport("a"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "out.csv")
	if _, err := c.SaveExport("a", false, func(string) string { return path }); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveAccount("a"); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.exports["a"]; ok {
		t.Error("the removed account's export is still kept")
	}
	if _, err := c.BuildExport("a"); err == nil || err.Error() != "That wallet doesn't exist any more." {
		t.Errorf("BuildExport after removal error = %v, want the missing wallet", err)
	}
}

// TestHoldSavedDropsExportsWithMissingRows: a saved export whose rows are gone
// is forgotten instead of failing every later hold.
func TestHoldSavedDropsExportsWithMissingRows(t *testing.T) {
	c, _ := newTestCore(t)
	walletsReady(t, c)
	c.exports["gone"] = &walletsExport{file: export.File{AccountID: "gone", TxnIDs: []int64{999}}, saved: true}
	c.mu.Lock()
	err := c.holdSaved()
	c.mu.Unlock()
	if err != nil {
		t.Errorf("holdSaved = %v, want the stale export dropped", err)
	}
	if _, ok := c.exports["gone"]; ok {
		t.Error("the stale export is still kept")
	}
}

// TestExportWritesRollBackWhenPairingFails: a failed SaveExport writes no
// file and holds no rows; a failed ConfirmExport records nothing and can be
// retried.
func TestExportWritesRollBackWhenPairingFails(t *testing.T) {
	c, _ := newTestCore(t)
	walletsReady(t, c)
	if _, err := c.BuildExport("a"); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	state := func() any {
		txns, err := c.led.Txns("a")
		if err != nil {
			t.Fatal(err)
		}
		has, err := c.led.HasBatch("a")
		if err != nil {
			t.Fatal(err)
		}
		files, _ := os.ReadDir(dir)
		return []any{txns, has, len(files)}
	}
	save := func() error {
		_, err := c.SaveExport("a", false, func(string) string { return filepath.Join(dir, "out.csv") })
		return err
	}
	wantRolledBack(t, c, state, save)
	if err := c.ConfirmExport("a"); err == nil {
		t.Error("ConfirmExport after a failed save: no error")
	}
	if err := save(); err != nil {
		t.Fatal(err)
	}
	wantRolledBack(t, c, state, func() error { return c.ConfirmExport("a") })
	if err := c.ConfirmExport("a"); err != nil {
		t.Fatalf("retried ConfirmExport: %v", err)
	}
	if has, _ := c.led.HasBatch("a"); !has {
		t.Error("the retried export wasn't recorded")
	}
}

// noHoldTrigger makes holding a row fail; failCommitOnHold lets it work but
// breaks a key that is checked only at COMMIT.
const (
	noHoldTrigger = `CREATE TRIGGER no_hold BEFORE UPDATE OF held ON txns WHEN NEW.held = 1
		BEGIN SELECT RAISE(ABORT, 'hold refused'); END`
	failCommitOnHold = `CREATE TABLE late (txn_id INTEGER REFERENCES txns(id) DEFERRABLE INITIALLY DEFERRED);
		CREATE TRIGGER late_key AFTER UPDATE OF held ON txns WHEN NEW.held = 1
		BEGIN INSERT INTO late VALUES (999999); END`
)

// TestSaveExportFailureLeavesNothing: when the rows can't be held, or the
// file can't be moved into place or the commit fails, SaveExport says so and leaves no file and
// no held row.
func TestSaveExportFailureLeavesNothing(t *testing.T) {
	cases := []struct {
		name string
		path func(t *testing.T, c *Core, dir string) string
		want string
	}{
		{"hold refused", func(t *testing.T, c *Core, dir string) string {
			execSQL(t, c, noHoldTrigger)
			return filepath.Join(dir, "out.csv")
		}, "Not saved: its rows couldn't be held: "},
		{"commit refused", func(t *testing.T, c *Core, dir string) string {
			execSQL(t, c, failCommitOnHold)
			return filepath.Join(dir, "out.csv")
		}, "Not saved: "},
		{"rename fails", func(t *testing.T, c *Core, dir string) string {
			path := filepath.Join(dir, "out.csv")
			if err := os.Mkdir(path, 0o755); err != nil { // a folder can't be replaced by a file
				t.Fatal(err)
			}
			return path
		}, "Not saved: "},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newTestCore(t)
			walletsReady(t, c)
			if _, err := c.BuildExport("a"); err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			path := tc.path(t, c, dir)
			before, _ := os.ReadDir(dir)
			_, err := c.SaveExport("a", false, func(string) string { return path })
			if err == nil || !strings.HasPrefix(err.Error(), tc.want) {
				t.Errorf("SaveExport error = %v, want it to start %q", err, tc.want)
			}
			if after, _ := os.ReadDir(dir); len(after) != len(before) {
				t.Errorf("%d entries in the folder, want the %d that were there", len(after), len(before))
			}
			txns, err := c.led.Txns("a")
			if err != nil {
				t.Fatal(err)
			}
			if slices.ContainsFunc(txns, func(x ledger.Txn) bool { return x.Held }) {
				t.Error("rows are held for a file that wasn't saved")
			}
		})
	}
}

// TestConfirmExportBacksUpFirst: when the backup fails, nothing is recorded.
func TestConfirmExportBacksUpFirst(t *testing.T) {
	c, _ := newTestCore(t)
	walletsReady(t, c)
	if _, err := c.BuildExport("a"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SaveExport("a", false, func(string) string { return filepath.Join(t.TempDir(), "out.csv") }); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.BackupDir(), []byte("not a folder"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := c.ConfirmExport("a"); err == nil {
		t.Error("ConfirmExport without a backup: no error")
	}
	if has, _ := c.led.HasBatch("a"); has {
		t.Error("a failed backup still recorded the batch")
	}
}

// TestSaveExportOverExistingFile: saving over a file replaces it, and if the
// commit fails the file that was there stays, with no stray temp file.
func TestSaveExportOverExistingFile(t *testing.T) {
	for _, commitFails := range []bool{false, true} {
		t.Run(fmt.Sprintf("commit fails %v", commitFails), func(t *testing.T) {
			c, _ := newTestCore(t)
			walletsReady(t, c)
			if _, err := c.BuildExport("a"); err != nil {
				t.Fatal(err)
			}
			if commitFails {
				execSQL(t, c, failCommitOnHold)
			}
			dir := t.TempDir()
			path := filepath.Join(dir, "out.csv")
			if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
				t.Fatal(err)
			}
			_, err := c.SaveExport("a", false, func(string) string { return path })
			if (err != nil) != commitFails {
				t.Fatalf("SaveExport error = %v, want failure %v", err, commitFails)
			}
			want := c.exports["a"].file.CSV
			if commitFails {
				want = []byte("old")
			}
			if got, _ := os.ReadFile(path); !bytes.Equal(got, want) {
				t.Errorf("file = %q, want %q", got, want)
			}
			if files, _ := os.ReadDir(dir); len(files) != 1 {
				t.Errorf("%d entries in the folder, want only the file", len(files))
			}
		})
	}
}

func TestEditRowSavesAndShowsHeld(t *testing.T) {
	c, _ := newTestCore(t)
	detailTwo(t, c)
	if err := c.led.AddCategories("Food"); err != nil {
		t.Fatal(err)
	}
	txns, _ := c.led.Txns("a")
	if err := c.EditRow(EditRowRequest{ID: txns[0].ID, Category: "Food", Labels: []string{"cash"}}); err != nil {
		t.Fatal(err)
	}
	if err := c.led.Hold([]int64{txns[1].ID}); err != nil {
		t.Fatal(err)
	}
	if err := c.EditRow(EditRowRequest{ID: txns[1].ID, Category: "Food"}); err == nil || !strings.Contains(err.Error(), "saved export") {
		t.Errorf("editing a held row: err = %v, want the saved-export refusal", err)
	}
	v, err := c.WalletDetail("a")
	if err != nil {
		t.Fatal(err)
	}
	rows := v.Statements[1].Rows
	if r := rows[0]; r.Category != "Food" || !slices.Equal(r.Labels, []string{"cash"}) || r.Held {
		t.Errorf("edited row = %+v", r)
	}
	if !rows[1].Held || rows[1].Category != "" {
		t.Errorf("held row = %+v, want Held and unchanged", rows[1])
	}
}

// TestEditRowRefusesClearingWhatIsSetAgain: a blank category on a row that a
// rule or a transfer pair sets again at once is refused, and nothing saves.
func TestEditRowRefusesClearingWhatIsSetAgain(t *testing.T) {
	for _, tc := range []struct{ name, desc, want string }{
		{"rule", "SAMPLE CAFE", `A rule ("SAMPLE CAFE") sets this row's category`},
		{"pair", "SAMPLE ONE", "A transfer pairing sets this row's category"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := xferCore(t)
			if tc.name == "rule" {
				xferRule(t, c, "SAMPLE CAFE", "Food")
				xferAdd(t, c, xrow{"a", "2024-05-01", -1500, "SAMPLE CAFE"})
				xferAuto(t, c)
			} else {
				// A hand-set category keeps the row out of pairing; blanking it lets pairing take it.
				xferAdd(t, c, xrow{"a", "2024-04-01", -50000, "SAMPLE ONE"}, xrow{"b", "2024-04-02", 50000, "SAMPLE DEPOSIT"})
				xferWrote(t, c.led.AddCategories("Food"))
				xferWrote(t, c.EditRow(EditRowRequest{ID: xferID(t, c, "SAMPLE ONE"), Category: "Food"}))
			}
			x := xferRow(t, c, "a", tc.desc)
			if x.Category == "" {
				t.Fatalf("row has no category before the edit: %+v", x)
			}
			err := c.EditRow(EditRowRequest{ID: x.ID, Category: "", Labels: []string{"cash"}})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
			if got := xferRow(t, c, "a", tc.desc); !reflect.DeepEqual(got, x) {
				t.Errorf("row after the refusal = %+v, want unchanged %+v", got, x)
			}
		})
	}
}

func TestSaveSheet(t *testing.T) {
	c, _ := newTestCore(t)
	var asked int
	if saved, err := c.SaveSheet(func(string) string { asked++; return "" }); saved || err == nil || err.Error() != "Nothing to export." || asked != 0 {
		t.Fatalf("empty ledger: %v, %v, asked %d; want Nothing to export. and no dialog", saved, err, asked)
	}

	walletsReady(t, c)
	if _, err := c.BuildExport("a"); err != nil {
		t.Fatal(err)
	}
	kept := slices.Clone(c.exports["a"].file.CSV)
	path := filepath.Join(t.TempDir(), "sheet.csv")
	var offered string
	saved, err := c.SaveSheet(func(name string) string { offered = name; return path })
	if err != nil || !saved || offered != "finex 2026-11-27.csv" {
		t.Fatalf("SaveSheet = %v, %v, offered %q", saved, err, offered)
	}
	disk, err := os.ReadFile(path)
	if err != nil || !strings.HasPrefix(string(disk), "\xef\xbb\xbfDate,Account,Wallet,") {
		t.Fatalf("file starts %.40q, err %v", disk, err)
	}
	if left, _ := filepath.Glob(path + "*.tmp"); len(left) != 0 {
		t.Errorf("temp files left: %v", left)
	}
	if e := c.exports["a"]; e == nil || e.saved || !bytes.Equal(e.file.CSV, kept) {
		t.Errorf("kept build changed: %+v", e)
	}
	if has, _ := c.led.HasBatch("a"); has {
		t.Error("SaveSheet recorded a batch")
	}

	// Cancelling has no path to write to; the dialog must still have been asked.
	var picked bool
	if saved, err := c.SaveSheet(func(string) string { picked = true; return "" }); saved || err != nil || !picked {
		t.Errorf("cancelled SaveSheet = %v, %v, asked %v", saved, err, picked)
	}
}

// TestSaveSheetFailureKeepsFile: when the final rename fails, the file
// already at the path keeps its bytes and no temp file is left.
// TestSaveSheetEmptiedWhileOpen: a ledger emptied while the dialog is open
// saves no header-only file.
func TestSaveSheetEmptiedWhileOpen(t *testing.T) {
	c, _ := newTestCore(t)
	walletsReady(t, c)
	path := filepath.Join(t.TempDir(), "sheet.csv")
	saved, err := c.SaveSheet(func(string) string {
		if _, err := c.StartOver(); err != nil {
			t.Fatal(err)
		}
		return path
	})
	if saved || err == nil || err.Error() != "Nothing to export." {
		t.Errorf("SaveSheet = %v, %v; want Nothing to export.", saved, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("a file was written: %v", err)
	}
}

func TestSaveSheetFailureKeepsFile(t *testing.T) {
	c, _ := newTestCore(t)
	walletsReady(t, c)
	dir := t.TempDir()
	path := filepath.Join(dir, "sheet.csv")
	// A folder at path makes the rename fail; its content must survive.
	keep := filepath.Join(path, "keep.txt")
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keep, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if saved, err := c.SaveSheet(func(string) string { return path }); saved || err == nil {
		t.Fatalf("SaveSheet over a folder = %v, %v; want an error", saved, err)
	}
	if b, err := os.ReadFile(keep); err != nil || string(b) != "old" {
		t.Errorf("existing content = %q, %v", b, err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); len(left) != 0 {
		t.Errorf("temp files left: %v", left)
	}
}

// savedExport builds and saves account "a" and returns the build.
func savedExport(t *testing.T, c *Core) ExportView {
	t.Helper()
	v, err := c.BuildExport("a")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "out.csv")
	if _, err := c.SaveExport("a", false, func(string) string { return path }); err != nil {
		t.Fatal(err)
	}
	return v
}

// confirmedExport builds, saves and confirms account "a" and returns the build.
func confirmedExport(t *testing.T, c *Core) ExportView {
	t.Helper()
	v := savedExport(t, c)
	if err := c.ConfirmExport("a"); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestResetExports(t *testing.T) {
	c, _ := newTestCore(t)
	walletsReady(t, c)
	first := confirmedExport(t, c)
	if _, err := c.BuildExport("a"); err == nil {
		t.Fatal("BuildExport after confirm: no error, want nothing new")
	}
	path, err := c.ResetExports()
	if err != nil {
		t.Fatal(err)
	}
	if dir, name := filepath.Dir(path), filepath.Base(path); dir != c.BackupDir() || !strings.HasPrefix(name, "finex-before-export-reset-") {
		t.Errorf("backup path %q", path)
	}
	if _, err := os.Stat(path); err != nil {
		t.Error(err)
	}
	if v, err := c.BuildExport("a"); err != nil || v.StartingAmount == "" || v.Rows != first.Rows {
		t.Errorf("BuildExport after reset = %+v, %v; want a starting amount and %d rows", v, err, first.Rows)
	}
}

// TestResetExportsRunsRules: a rule removed after a row's export no longer
// sets its category once the reset reopens the row.
func TestResetExportsRunsRules(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, walletsAccount("a", "11111111"))
	ingestFixture(t, c, walletsFixture(walletsJan))
	if err := c.led.AddCategories("Food"); err != nil {
		t.Fatal(err)
	}
	rule, err := c.led.AddRule(ledger.Rule{Mode: ledger.Contains, Pattern: "Sample Cafe", Category: "Food"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.pairAll(); err != nil {
		t.Fatal(err)
	}
	for _, x := range ledgertest.Txns(t, c.led, "a") {
		if x.Category == "" {
			ledgertest.SetCategory(t, c.led, x.ID, "Food")
		}
	}
	confirmedExport(t, c)
	if err := c.led.RemoveRule(rule); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ResetExports(); err != nil {
		t.Fatal(err)
	}
	if v := walletByID(t, c, "a"); v.Uncategorized != 1 {
		t.Errorf("Uncategorized after reset = %d, want 1 (the rule's row back in the queue)", v.Uncategorized)
	}
}

func TestResetExportsDropsKept(t *testing.T) {
	c, _ := newTestCore(t)
	walletsReady(t, c)
	savedExport(t, c)
	if _, err := c.ResetExports(); err != nil {
		t.Fatal(err)
	}
	if err := c.ConfirmExport("a"); err == nil {
		t.Error("ConfirmExport after reset: no error")
	}
	if has, _ := c.led.HasBatch("a"); has {
		t.Error("a batch exists")
	}
}

func TestResetExportsBackupFails(t *testing.T) {
	c, _ := newTestCore(t)
	walletsReady(t, c)
	confirmedExport(t, c)
	if err := os.RemoveAll(c.BackupDir()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.BackupDir(), []byte("not a folder"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ResetExports(); err == nil {
		t.Fatal("ResetExports without a backup: no error")
	}
	if has, _ := c.led.HasBatch("a"); !has {
		t.Error("a failed backup still reset the batches")
	}
}

// sameNameCopy stores the January fixture again under another SHA but the
// same name and period, as ledgers from before ingest refused it hold: every
// row is already known, so the copy has none of its own.
func sameNameCopy(t *testing.T, c *Core) {
	t.Helper()
	data, err := os.ReadFile(walletsFixture(walletsJan))
	if err != nil {
		t.Fatal(err)
	}
	p := ingest.Parse(c.reg, statement.NewFile(walletsJan, data, nil))
	res, err := c.led.Ingest(ledger.FileRecord{SHA: "copy", Name: walletsJan, ParserID: p.ParserID, IngestedAt: c.cfg.Now()},
		[]ledger.StatementRecord{{AccountID: "a", IDMethod: "content", St: p.Statements[0].St}})
	if err != nil || res.New != 0 || res.AlreadyKnown == 0 {
		t.Fatalf("Ingest = %+v, %v; want only known rows", res, err)
	}
}

// TestRemoveFile: two files with one name and period. Each band carries its
// own file's SHA and counts, and removing the copy with no rows leaves the
// other file whole. Removing that one too empties the wallet.
func TestRemoveFile(t *testing.T) {
	c, _ := newTestCore(t)
	walletsReady(t, c)
	sameNameCopy(t, c)
	rows := ledgertest.Txns(t, c.led, "a")
	bands := func() map[string]StatementBlock {
		v, err := c.WalletDetail("a")
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]StatementBlock{}
		for _, b := range v.Statements {
			m[b.FileSHA] = b
			if b.File != walletsJan || b.FileStatements != 1 || b.FileRows != len(b.Rows) {
				t.Errorf("band %s: file %q, %d statements, %d rows; want its own counts", b.FileSHA, b.File, b.FileStatements, b.FileRows)
			}
		}
		return m
	}
	before := bands()
	if len(before) != 2 || before["copy"].FileRows != 0 {
		t.Fatalf("bands = %+v, want two files, the copy with no rows", before)
	}
	var original string
	for sha := range before {
		if sha != "copy" {
			original = sha
		}
	}
	if _, err := c.BuildExport("a"); err != nil {
		t.Fatal(err)
	}

	got, err := c.RemoveFile("copy")
	if want := (RemovedFile{Name: walletsJan, Statements: 1}); err != nil || got != want {
		t.Fatalf("RemoveFile = %+v, %v; want %+v", got, err, want)
	}
	if after := bands(); len(after) != 1 || !reflect.DeepEqual(after[original], before[original]) {
		t.Errorf("bands after = %+v, want only the original, unchanged", after)
	}
	if after := ledgertest.Txns(t, c.led, "a"); !reflect.DeepEqual(after, rows) {
		t.Errorf("rows changed: %d, want the same %d", len(after), len(rows))
	}
	if len(c.exports) != 0 {
		t.Error("the unsaved build was kept")
	}
	backups, err := filepath.Glob(filepath.Join(c.BackupDir(), "finex-before-remove-file-*.db"))
	if err != nil || len(backups) != 1 {
		t.Fatalf("backups = %v, %v; want one", backups, err)
	}
	old, err := ledger.Open(backups[0])
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	if _, ok, _ := old.FileBySHA("copy"); !ok {
		t.Error("the backup was taken after the removal")
	}

	if got, err := c.RemoveFile(original); err != nil || got.Rows != len(rows) {
		t.Errorf("RemoveFile = %+v, %v; want %d rows", got, err, len(rows))
	}
	if after := bands(); len(after) != 0 {
		t.Errorf("bands = %+v, want none", after)
	}
}

// TestRemoveFileChangesNothing: a failed backup or a failed pairing leaves
// the ledger and the kept build as they were.
func TestRemoveFileChangesNothing(t *testing.T) {
	c, _ := newTestCore(t)
	walletsReady(t, c)
	if _, err := c.BuildExport("a"); err != nil {
		t.Fatal(err)
	}
	v, err := c.WalletDetail("a")
	if err != nil {
		t.Fatal(err)
	}
	remove := func() error { _, err := c.RemoveFile(v.Statements[0].FileSHA); return err }
	state := func() any { return []any{ledgertest.Txns(t, c.led, "a"), len(c.exports)} }
	wantRolledBack(t, c, state, remove)

	before := state()
	if err := os.RemoveAll(c.BackupDir()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.BackupDir(), []byte("not a folder"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := remove(); err == nil || !strings.Contains(err.Error(), "backup") {
		t.Errorf("RemoveFile without a backup = %v, want a backup error", err)
	}
	if after := state(); !reflect.DeepEqual(after, before) {
		t.Error("a failed backup still removed the file")
	}
}

// TestRemoveFileKeepsSavedExport: a saved export the user may already have
// imported stays confirmable when a file it has no rows of is removed.
func TestRemoveFileKeepsSavedExport(t *testing.T) {
	c, _ := newTestCore(t)
	walletsReady(t, c)
	sameNameCopy(t, c)
	savedExport(t, c)
	if _, err := c.RemoveFile("copy"); err != nil {
		t.Fatal(err)
	}
	if err := c.ConfirmExport("a"); err != nil {
		t.Errorf("ConfirmExport after the removal: %v", err)
	}
}

// TestMirroredBandHasNoFileSHA: generated rows have no file to remove.
func TestMirroredBandHasNoFileSHA(t *testing.T) {
	c, _ := newTestCore(t)
	walletsReady(t, c)
	if err := c.led.AddAccount(c.reg, ledger.Account{ID: "gic", Institution: "Sample Bank", Kind: statement.Mirrored, Currency: "CAD", Wallet: "Sample GIC"}); err != nil {
		t.Fatal(err)
	}
	id := ledgertest.Txns(t, c.led, "a")[0].ID
	ledgertest.SetCategory(t, c.led, id, "")
	if _, err := c.led.AddMirrorRows("gic", []int64{id}, nil, c.cfg.Now()); err != nil {
		t.Fatal(err)
	}
	v, err := c.WalletDetail("gic")
	if err != nil || len(v.Statements) != 1 || v.Statements[0].FileSHA != "" {
		t.Errorf("gic detail = %+v, %v; want one band with no FileSHA", v.Statements, err)
	}
}
