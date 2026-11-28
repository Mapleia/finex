package appcore

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"finex/internal/ingest"
	"finex/internal/ledger"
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
	txns, err := c.led.Txns(accountID)
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, x := range txns {
		if x.BatchID == 0 {
			ids = append(ids, x.ID)
		}
	}
	if err := c.led.SetCategory(ids, cat, nil); err != nil {
		t.Fatal(err)
	}
}

// walletsReady adds account "a" with the January Wise fixture, all in "Food".
func walletsReady(t *testing.T, c *Core) {
	t.Helper()
	addTestAccount(t, c, walletsAccount("a", "11111111"))
	ingestFixture(t, c, walletsFixture(walletsJan))
	if err := c.led.SetCategories([]string{"Food"}); err != nil {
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
	p := ingest.Prepare(c.reg, c.led, statement.NewFile(walletsJan, data, c.cfg.PDF))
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
	if len(w.Blockers) == 0 {
		t.Fatal("red statement gave no blocker")
	}
	if w.Statements != 1 || w.From != "2024-01-01" || w.To != "2024-01-31" || w.Unexported == 0 || w.Exported {
		t.Errorf("WalletView = %+v", w)
	}
	d, err := c.StatementDetail("a", w.Blockers[0].StatementID)
	if err != nil {
		t.Fatal(err)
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

func TestStatementDetailBalancedHasNoOffBy(t *testing.T) {
	c, _ := newTestCore(t)
	walletsReady(t, c)
	sts, err := c.led.Statements("a")
	if err != nil || len(sts) != 1 {
		t.Fatalf("Statements = %+v, %v", sts, err)
	}
	d, err := c.StatementDetail("a", sts[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if d.RowsSum == "" || d.RowsSum != d.Closing || d.OffBy != "" {
		t.Errorf("RowsSum %q, Closing %q, OffBy %q: want equal sums and no OffBy", d.RowsSum, d.Closing, d.OffBy)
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

func TestExportRoundTrip(t *testing.T) {
	c, _ := newTestCore(t)
	walletsReady(t, c)

	v, err := c.BuildExport("a")
	if err != nil {
		t.Fatal(err)
	}
	if v.Wallet != "Wise a" || v.Rows == 0 || len(v.Mapping) == 0 || v.Saved {
		t.Errorf("ExportView = %+v", v)
	}
	built := slices.Clone(c.exports["a"].file.CSV)

	path := filepath.Join(t.TempDir(), "out.csv")
	var offered string
	ok, err := c.SaveExport("a", false, func(name string) string { offered = name; return path })
	if err != nil || !ok {
		t.Fatalf("SaveExport = %v, %v", ok, err)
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
	if _, err := c.BuildExport("a"); err != nil {
		t.Fatal(err)
	}
	saved := slices.Clone(c.exports["a"].file.TxnIDs)
	path := filepath.Join(t.TempDir(), "out.csv")
	if _, err := c.SaveExport("a", false, func(string) string { return path }); err != nil {
		t.Fatal(err)
	}
	txns, _ := c.led.Txns("a")
	if err := c.led.SetCategory([]int64{txns[0].ID}, "Groceries", nil); err != nil {
		t.Fatal(err)
	}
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
	if err := c.led.SetCategory([]int64{txns[0].ID}, "Food", []string{"moved"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "out.csv")
	if _, err := c.SaveExport("a", false, func(string) string { return path }); err == nil {
		t.Error("SaveExport after a recategorization: no error")
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("the file was written")
	}
}

func TestSaveExportNeedsNewCategoryOK(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, walletsAccount("a", "11111111"))
	if err := c.led.SetCategories([]string{"Food"}); err != nil {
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
	if want := []string{"Opening balance", "Severance"}; !slices.Equal(v.NewCategories, want) || v.Rows != 2 || v.Opening != "100.00" {
		t.Errorf("ExportView = %+v, want NewCategories %q, 2 rows, opening 100.00", v, want)
	}
	path := filepath.Join(t.TempDir(), "out.csv")
	pick := func(string) string { return path }
	if _, err := c.SaveExport("a", false, pick); err == nil {
		t.Error("SaveExport without newCategoriesOK: no error")
	}
	if ok, err := c.SaveExport("a", true, pick); err != nil || !ok {
		t.Fatalf("SaveExport(true) = %v, %v", ok, err)
	}
	if err := c.ConfirmExport("a"); err != nil {
		t.Fatal(err)
	}
	got, _ := c.led.Categories()
	if !slices.Contains(got, "Severance") || !slices.Contains(got, "Opening balance") {
		t.Errorf("Categories() = %q, want Severance and Opening balance added", got)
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
	ok, err := c.SaveExport("a", false, func(string) string { return "" })
	if ok || err != nil {
		t.Errorf("SaveExport cancelled = %v, %v; want false, nil", ok, err)
	}
	if err := c.ConfirmExport("a"); err == nil {
		t.Error("ConfirmExport with nothing saved: no error")
	}
	if has, _ := c.led.HasBatch("a"); has {
		t.Error("a batch was recorded")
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
	if _, err := c.BuildExport("a"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SaveExport("a", false, func(string) string { return filepath.Join(t.TempDir(), "out.csv") }); err != nil {
		t.Fatal(err)
	}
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
// export without new categories send [] to the page, not null.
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
	if len(d.Problems) != 0 || d.Problems == nil {
		t.Errorf("StatementDetail.Problems = %#v, want empty and non-nil", d.Problems)
	}
	v, err := c.BuildExport("a")
	if err != nil {
		t.Fatal(err)
	}
	if len(v.NewCategories) != 0 || v.NewCategories == nil {
		t.Errorf("ExportView.NewCategories = %#v, want empty and non-nil", v.NewCategories)
	}
}
