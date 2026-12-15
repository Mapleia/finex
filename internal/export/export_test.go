package export

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"finex/internal/ledger"
	"finex/internal/ledger/ledgertest"
	"finex/internal/money"
	"finex/internal/parsers/wise"
	"finex/internal/statement"
)

var (
	today = time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	now   = time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
)

const (
	janCSV = "statement_11111111_CAD_2024-01-01_2024-01-31.csv"
	febCSV = "statement_33333333_CAD_2024-02-01_2024-02-29.csv"
)

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func minor(m money.Minor) *money.Minor { return &m }

// setup opens a temp ledger with one Wise CAD account starting on start.
func setup(t *testing.T, start time.Time) (*ledger.Ledger, ledger.Account) {
	t.Helper()
	led := ledgertest.Open(t)
	reg := &statement.Registry{}
	reg.Add(wise.Parser())
	acct := ledger.Account{
		ID: "wise-cad", Institution: "Wise", Kind: statement.Multicurrency, Formats: []string{"wise-balance-csv"},
		Currency: "CAD", Wallet: "Wise CAD", Match: "11111111", Start: start,
	}
	if err := led.AddAccount(reg, acct); err != nil {
		t.Fatal(err)
	}
	return led, acct
}

// ingest parses data as a Wise statement, checks it, and stores it for acct.
func ingest(t *testing.T, led *ledger.Ledger, acct ledger.Account, name string, data []byte) {
	t.Helper()
	ledgertest.IngestWise(t, led, acct.ID, name, data, now)
}

// store ingests one synthetic statement for acct. A nil opening or closing is
// a statement that prints none.
func store(t *testing.T, led *ledger.Ledger, acct ledger.Account, sha string, from, to time.Time, opening, closing *money.Minor, txns ...statement.Txn) {
	t.Helper()
	st := statement.Statement{Account: "11111111", Currency: "CAD", Kind: statement.Multicurrency,
		From: from, To: to, Opening: opening, Closing: closing, Txns: txns}
	_, err := led.Ingest(ledger.FileRecord{SHA: sha, Name: sha + ".csv", ParserID: "wise-balance-csv", IngestedAt: now},
		[]ledger.StatementRecord{{AccountID: acct.ID, IDMethod: "content", St: st}})
	if err != nil {
		t.Fatal(err)
	}
}

// categorizeAll gives every unexported transaction the category "Food".
func categorizeAll(t *testing.T, led *ledger.Ledger, acct ledger.Account) {
	t.Helper()
	for _, x := range ledgertest.Txns(t, led, acct.ID) {
		if x.BatchID == 0 {
			ledgertest.SetCategory(t, led, x.ID, "Food")
		}
	}
}

func csvLines(f File) []string {
	return strings.Split(strings.TrimSuffix(string(f.CSV), "\n"), "\n")
}

func mustBuild(t *testing.T, led *ledger.Ledger, acct ledger.Account) File {
	t.Helper()
	f, err := Build(led, acct, today, Spendee)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// TestBuildFirstExportZeroOpening: the January fixture opens at 0, so Opening is
// nil, and TRANSFER-1 is exported although it is dated before Start.
func TestBuildFirstExportZeroOpening(t *testing.T) {
	led, acct := setup(t, day(2024, 1, 2))
	ingest(t, led, acct, janCSV, ledgertest.WiseFixture(t, janCSV))
	categorizeAll(t, led, acct)

	f := mustBuild(t, led, acct)
	want := []string{
		"Date,Type,Category,Amount,Labels,Note",
		"2024/01/01,Income,Food,100.00,,Received money from Sample Payer with reference TEST",
		"2024/01/05,Expense,Food,-12.34,,Card transaction of 12.34 CAD issued by Sample Cafe",
		"2024/01/05,Expense,Food,-0.50,,Wise Charges for: CARD-2",
		"2024/01/10,Expense,Food,-50.00,,Sent money to Sample Person",
	}
	if got := csvLines(f); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("CSV\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if f.Opening != nil || !f.Anchor.Equal(day(2024, 1, 1)) {
		t.Fatalf("Opening = %v, Anchor = %v; want nil and 2024-01-01", show(f.Opening), f.Anchor)
	}
	if len(f.TxnIDs) != 4 || f.AccountID != acct.ID || f.Wallet != "Wise CAD" || f.Name != "Wise CAD 2026-11-27.csv" {
		t.Fatalf("file = %+v", f)
	}
}

func TestBuildSecondExportOnlyNew(t *testing.T) {
	led, acct := setup(t, day(2024, 1, 2))
	ingest(t, led, acct, janCSV, ledgertest.WiseFixture(t, janCSV))
	categorizeAll(t, led, acct)
	if err := Confirm(led, mustBuild(t, led, acct), now); err != nil {
		t.Fatal(err)
	}

	ingest(t, led, acct, febCSV, ledgertest.WiseFixture(t, febCSV))
	// The synthetic February file opens at 0, not January's 37.16: accept the break.
	sts, _ := led.Statements(acct.ID)
	if err := led.Accept(sts[1].ID, "synthetic fixture"); err != nil {
		t.Fatal(err)
	}
	categorizeAll(t, led, acct)

	f := mustBuild(t, led, acct)
	if f.Opening != nil || !f.Anchor.IsZero() || len(f.TxnIDs) != 3 {
		t.Fatalf("Opening = %v, Anchor = %v, TxnIDs = %v; want no opening, no anchor and 3 rows", show(f.Opening), f.Anchor, f.TxnIDs)
	}
	lines := csvLines(f)
	if len(lines) != 4 || !strings.HasPrefix(lines[1], "2024/02/01,Income,Food,100.00,") {
		t.Fatalf("CSV\n%s", f.CSV)
	}
}

func TestBuildBlockedByRedStatement(t *testing.T) {
	led, acct := setup(t, time.Time{})
	bad := strings.Replace(string(ledgertest.WiseFixture(t, janCSV)), ",37.16,", ",37.15,", 1)
	ingest(t, led, acct, janCSV, []byte(bad))
	categorizeAll(t, led, acct)

	_, err := Build(led, acct, today, Spendee)
	var blocked *BlockedError
	if !errors.As(err, &blocked) || !slices.Contains(blocked.Reasons, "2024-01-01 to 2024-01-31: problems not accepted") {
		t.Fatalf("err = %v, want a BlockedError naming the period", err)
	}

	sts, _ := led.Statements(acct.ID)
	if err := led.Accept(sts[0].ID, "checked by hand"); err != nil {
		t.Fatal(err)
	}
	mustBuild(t, led, acct)
}

func TestBuildExportsRowsBeforeStart(t *testing.T) {
	led, acct := setup(t, day(2024, 2, 1))
	ingest(t, led, acct, janCSV, ledgertest.WiseFixture(t, janCSV))
	categorizeAll(t, led, acct)

	f := mustBuild(t, led, acct)
	txns, err := led.Txns(acct.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(txns) != 4 || len(f.TxnIDs) != len(txns) || len(csvLines(f)) != 1+len(txns) {
		t.Fatalf("stored %d, TxnIDs %v, CSV\n%s", len(txns), f.TxnIDs, f.CSV)
	}
}

func TestBlockersNameStatement(t *testing.T) {
	led, acct := setup(t, time.Time{})
	bad := strings.Replace(string(ledgertest.WiseFixture(t, janCSV)), ",37.16,", ",37.15,", 1)
	ingest(t, led, acct, janCSV, []byte(bad))
	sts, _ := led.Statements(acct.ID)

	bs, err := Blockers(led, acct)
	want := Blocker{sts[0].ID, "2024-01-01 to 2024-01-31", "problems not accepted", KindProblems}
	if err != nil || !slices.Contains(bs, want) {
		t.Fatalf("Blockers = %+v, %v; want %+v among them", bs, err, want)
	}
	if err := led.Accept(sts[0].ID, "checked by hand"); err != nil {
		t.Fatal(err)
	}
	if bs, err := Blockers(led, acct); err != nil || len(bs) != 0 {
		t.Fatalf("after Accept: Blockers = %+v, %v; want none", bs, err)
	}
}

func TestBlockersChainBreak(t *testing.T) {
	led, acct := setup(t, time.Time{})
	ingest(t, led, acct, janCSV, ledgertest.WiseFixture(t, janCSV))
	ingest(t, led, acct, febCSV, ledgertest.WiseFixture(t, febCSV))
	sts, _ := led.Statements(acct.ID)

	bs, err := Blockers(led, acct)
	want := Blocker{sts[1].ID, "2024-02-01 to 2024-02-29", "opens away from the previous closing", KindChain}
	if err != nil || !slices.Contains(bs, want) {
		t.Fatalf("Blockers = %+v, %v; want %+v among them", bs, err, want)
	}
}

func TestBuildBlockedByChainBreak(t *testing.T) {
	led, acct := setup(t, time.Time{})
	ingest(t, led, acct, janCSV, ledgertest.WiseFixture(t, janCSV))
	ingest(t, led, acct, febCSV, ledgertest.WiseFixture(t, febCSV))
	categorizeAll(t, led, acct)

	_, err := Build(led, acct, today, Spendee)
	var blocked *BlockedError
	if !errors.As(err, &blocked) || !slices.Contains(blocked.Reasons, "2024-02-01 to 2024-02-29: opens away from the previous closing") {
		t.Fatalf("err = %v, want a BlockedError naming February", err)
	}
}

// TestBuildFormat: Spendee refuses uncategorized rows; YNAB, whose import
// takes no categories, builds them and reports no new categories.
func TestBuildFormat(t *testing.T) {
	led, acct := setup(t, day(2024, 1, 2))
	ingest(t, led, acct, janCSV, ledgertest.WiseFixture(t, janCSV))
	_, err := Build(led, acct, today, Spendee)
	if !errors.Is(err, ErrUncategorized) || !strings.Contains(err.Error(), "4 of 4") {
		t.Fatalf("err = %v, want ErrUncategorized with the count 4", err)
	}
	f, err := Build(led, acct, today, YNAB)
	if err != nil || len(f.TxnIDs) != 4 || len(f.NewCategories) != 0 || !strings.HasPrefix(string(f.CSV), "Date,Payee,Memo,Outflow,Inflow\n") {
		t.Fatalf("YNAB build: %d rows, NewCategories %v, err %v, CSV\n%s", len(f.TxnIDs), f.NewCategories, err, f.CSV)
	}
}

func TestFormatByID(t *testing.T) {
	for _, id := range []string{"spendee", "ynab"} {
		if f, ok := FormatByID(id); !ok || f.ID != id {
			t.Errorf("FormatByID(%q) = %q, %v", id, f.ID, ok)
		}
	}
	for _, id := range []string{"", "x"} {
		if _, ok := FormatByID(id); ok {
			t.Errorf("FormatByID(%q) found a format", id)
		}
	}
}

func TestBuildNothingNew(t *testing.T) {
	led, acct := setup(t, time.Time{})
	if _, err := Build(led, acct, today, Spendee); !errors.Is(err, ErrNothing) {
		t.Fatalf("empty ledger: err = %v, want ErrNothing", err)
	}
	ingest(t, led, acct, janCSV, ledgertest.WiseFixture(t, janCSV))
	categorizeAll(t, led, acct)
	if err := Confirm(led, mustBuild(t, led, acct), now); err != nil {
		t.Fatal(err)
	}
	if _, err := Build(led, acct, today, Spendee); !errors.Is(err, ErrNothing) {
		t.Fatalf("after export: err = %v, want ErrNothing", err)
	}
}

// TestBuildOpeningWithOverlap: file B overlaps file A, so T2 is stored once.
// The opening is A's (the earliest statement), not B's.
func TestBuildOpeningWithOverlap(t *testing.T) {
	led, acct := setup(t, day(2024, 2, 1))
	t1 := statement.Txn{Date: day(2024, 1, 3), Amount: 10000, Description: "Received money from Sample Payer", SourceID: "TRANSFER-501/in"}
	t2 := statement.Txn{Date: day(2024, 1, 20), Amount: -3000, Description: "Card transaction of 30.00 CAD issued by Sample Shop", SourceID: "CARD-502/out"}
	t3 := statement.Txn{Date: day(2024, 2, 10), Amount: -1000, Description: "Card transaction of 10.00 CAD issued by Sample Cafe", SourceID: "CARD-503/out"}
	store(t, led, acct, "file-a", day(2024, 1, 1), day(2024, 1, 31), minor(5000), minor(12000), t1, t2)
	store(t, led, acct, "file-b", day(2024, 1, 15), day(2024, 2, 28), minor(15000), minor(11000), t2, t3)
	categorizeAll(t, led, acct)

	f := mustBuild(t, led, acct)
	if f.Opening == nil || *f.Opening != 5000 || len(f.TxnIDs) != 3 {
		t.Fatalf("Opening = %v, TxnIDs = %v; want 5000 and T1, T2, T3", show(f.Opening), f.TxnIDs)
	}
	lines := csvLines(f)
	if len(lines) != 4 || !strings.Contains(lines[1], "Sample Payer") || !strings.Contains(lines[2], "Sample Shop") || !strings.Contains(lines[3], "Sample Cafe") {
		t.Fatalf("CSV\n%s", f.CSV)
	}
}

// TestBuildOpeningIsEarliestStatement: the opening comes from the earliest
// statement by From, not the first one stored.
func TestBuildOpeningIsEarliestStatement(t *testing.T) {
	led, acct := setup(t, time.Time{})
	store(t, led, acct, "feb", day(2024, 2, 1), day(2024, 2, 29), minor(2000), minor(1900),
		statement.Txn{Date: day(2024, 2, 5), Amount: -100, Description: "Sample Cafe", SourceID: "CARD-801/out"})
	store(t, led, acct, "jan", day(2024, 1, 1), day(2024, 1, 31), minor(500), minor(2000),
		statement.Txn{Date: day(2024, 1, 5), Amount: 1500, Description: "Sample Payer", SourceID: "TRANSFER-802/in"})
	categorizeAll(t, led, acct)

	if f := mustBuild(t, led, acct); f.Opening == nil || *f.Opening != 500 {
		t.Fatalf("Opening = %v, want 500", show(f.Opening))
	}
}

// TestBuildOpeningBeforeEarliestPrinted: January prints no opening, so the
// opening is February's less January's stored rows.
func TestBuildOpeningBeforeEarliestPrinted(t *testing.T) {
	led, acct := setup(t, time.Time{})
	store(t, led, acct, "jan", day(2024, 1, 1), day(2024, 1, 31), nil, nil,
		statement.Txn{Date: day(2024, 1, 5), Amount: 5000, Description: "Sample Payer", SourceID: "TRANSFER-901/in"},
		statement.Txn{Date: day(2024, 1, 20), Amount: -2000, Description: "Sample Shop", SourceID: "CARD-902/out"})
	store(t, led, acct, "feb", day(2024, 2, 1), day(2024, 2, 29), minor(20000), minor(19000),
		statement.Txn{Date: day(2024, 2, 5), Amount: -1000, Description: "Sample Cafe", SourceID: "CARD-903/out"})
	categorizeAll(t, led, acct)

	f := mustBuild(t, led, acct)
	if f.Opening == nil || *f.Opening != 17000 || !f.Anchor.Equal(day(2024, 2, 1)) || len(f.TxnIDs) != 3 {
		t.Fatalf("Opening = %v, Anchor = %v, TxnIDs = %v; want 17000, 2024-02-01 and 3 rows", show(f.Opening), f.Anchor, f.TxnIDs)
	}
	if lines := csvLines(f); len(lines) != 4 || strings.Contains(string(f.CSV), "Opening balance") {
		t.Fatalf("CSV\n%s", f.CSV)
	}
}

// TestBuildOpeningUsesPostedDate: a card row bought before the period but
// posted in it is in the printed Opening's statement, so it isn't subtracted.
func TestBuildOpeningUsesPostedDate(t *testing.T) {
	led, acct := setup(t, time.Time{})
	store(t, led, acct, "feb", day(2024, 2, 1), day(2024, 2, 29), minor(20000), minor(19000),
		statement.Txn{Date: day(2024, 1, 30), Posted: day(2024, 2, 1), Amount: -1000, Description: "Sample Cafe", SourceID: "CARD-904/out"})
	categorizeAll(t, led, acct)

	if f := mustBuild(t, led, acct); f.Opening == nil || *f.Opening != 20000 {
		t.Fatalf("Opening = %v, want 20000", show(f.Opening))
	}
}

// TestStartingAmount: before the first export it is the computed opening;
// after it, the amount stored with the first batch.
func TestStartingAmount(t *testing.T) {
	led, acct := setup(t, time.Time{})
	if m, err := StartingAmount(led, acct); err != nil || m != nil {
		t.Fatalf("no statements: StartingAmount = %v, %v; want nil", show(m), err)
	}
	store(t, led, acct, "jan", day(2024, 1, 1), day(2024, 1, 31), minor(500), minor(2000),
		statement.Txn{Date: day(2024, 1, 5), Amount: 1500, Description: "Sample Payer", SourceID: "TRANSFER-811/in"})
	categorizeAll(t, led, acct)
	if m, err := StartingAmount(led, acct); err != nil || m == nil || *m != 500 {
		t.Fatalf("before export: StartingAmount = %v, %v; want 500", show(m), err)
	}
	if err := Confirm(led, mustBuild(t, led, acct), now); err != nil {
		t.Fatal(err)
	}
	if m, err := StartingAmount(led, acct); err != nil || m == nil || *m != 500 {
		t.Fatalf("after export: StartingAmount = %v, %v; want 500", show(m), err)
	}
}

func TestBuildNewCategories(t *testing.T) {
	led, acct := setup(t, time.Time{})
	if err := led.AddCategories("Food & Drink"); err != nil {
		t.Fatal(err)
	}
	store(t, led, acct, "jan", day(2024, 1, 1), day(2024, 1, 31), minor(1000), minor(5000),
		statement.Txn{Date: day(2024, 1, 3), Amount: -1000, Description: "Sample Cafe", SourceID: "CARD-1001/out"},
		statement.Txn{Date: day(2024, 1, 4), Amount: -1000, Description: "Sample Kedai", SourceID: "CARD-1002/out"},
		statement.Txn{Date: day(2024, 1, 25), Amount: 6000, Description: "PAYROLL ACME", SourceID: "TRANSFER-1003/in"})
	txns, err := led.Txns(acct.ID)
	if err != nil {
		t.Fatal(err)
	}
	ledgertest.SetCategory(t, led, txns[0].ID, "Food & Drink")
	ledgertest.SetCategory(t, led, txns[1].ID, "Food & Drink")
	ledgertest.SetCategory(t, led, txns[2].ID, "Salary")

	f := mustBuild(t, led, acct)
	if got := strings.Join(f.NewCategories, "|"); got != "Salary" {
		t.Fatalf("NewCategories = %q, want Salary", f.NewCategories)
	}
}

func TestBuildNoOpeningKnown(t *testing.T) {
	led, acct := setup(t, time.Time{})
	st := statement.Statement{Account: "11111111", Currency: "CAD", Kind: statement.Multicurrency,
		From: day(2024, 1, 1), To: day(2024, 1, 31),
		Txns: []statement.Txn{{Date: day(2024, 1, 3), Amount: -500, Description: "Sample", SourceID: "CARD-601/out"}}}
	if _, err := led.Ingest(ledger.FileRecord{SHA: "x", Name: "x.csv", ParserID: "wise-balance-csv", IngestedAt: now},
		[]ledger.StatementRecord{{AccountID: acct.ID, IDMethod: "content", St: st}}); err != nil {
		t.Fatal(err)
	}
	categorizeAll(t, led, acct)
	if _, err := Build(led, acct, today, Spendee); err == nil || !strings.Contains(err.Error(), "no opening balance") {
		t.Fatalf("err = %v, want one saying no opening balance is known", err)
	}
}

func TestBuildForeignNote(t *testing.T) {
	led, acct := setup(t, time.Time{})
	st := statement.Statement{Account: "11111111", Currency: "CAD", Kind: statement.Multicurrency,
		From: day(2024, 1, 1), To: day(2024, 1, 31), Opening: minor(1000), Closing: minor(372),
		Txns: []statement.Txn{{Date: day(2024, 1, 3), Amount: -628, Description: "Sample Kedai", SourceID: "CARD-701/out",
			ForeignAmount: 2000, ForeignCurrency: "MYR", Rate: "0.314000"}}}
	if _, err := led.Ingest(ledger.FileRecord{SHA: "x", Name: "x.csv", ParserID: "wise-balance-csv", IngestedAt: now},
		[]ledger.StatementRecord{{AccountID: acct.ID, IDMethod: "content", St: st}}); err != nil {
		t.Fatal(err)
	}
	categorizeAll(t, led, acct)
	lines := csvLines(mustBuild(t, led, acct))
	if want := "2024/01/03,Expense,Food,-6.28,,Sample Kedai (MYR 20.00 @ 0.314000)"; lines[len(lines)-1] != want {
		t.Fatalf("last line %q, want %q", lines[len(lines)-1], want)
	}
}

// TestBuildBlankDescriptionForeign: an unpaired row with a blank description
// keeps the space before the foreign amount, as Spendee's file always had it.
func TestBuildBlankDescriptionForeign(t *testing.T) {
	led, acct := setup(t, time.Time{})
	fx := func(desc, id string) statement.Txn {
		return statement.Txn{Date: day(2024, 1, 3), Amount: -628, Description: desc, SourceID: id,
			ForeignAmount: 2000, ForeignCurrency: "MYR", Rate: "0.314000"}
	}
	st := statement.Statement{Account: "11111111", Currency: "CAD", Kind: statement.Multicurrency,
		From: day(2024, 1, 1), To: day(2024, 1, 31), Opening: minor(2000), Closing: minor(744),
		Txns: []statement.Txn{fx("", "CARD-711/out"), fx("  ", "CARD-712/out")}}
	if _, err := led.Ingest(ledger.FileRecord{SHA: "x", Name: "x.csv", ParserID: "wise-balance-csv", IngestedAt: now},
		[]ledger.StatementRecord{{AccountID: acct.ID, IDMethod: "content", St: st}}); err != nil {
		t.Fatal(err)
	}
	categorizeAll(t, led, acct)
	want := []string{
		`2024/01/03,Expense,Food,-6.28,," (MYR 20.00 @ 0.314000)"`,
		`2024/01/03,Expense,Food,-6.28,,"   (MYR 20.00 @ 0.314000)"`,
	}
	if got := csvLines(mustBuild(t, led, acct))[1:]; !slices.Equal(got, want) {
		t.Fatalf("lines\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestBuildNameReplacesUnsafeChars(t *testing.T) {
	if got := fileName(`Wise: CAD/USD?`, today); got != "Wise_ CAD_USD_ 2026-11-27.csv" {
		t.Fatalf("got %q", got)
	}
}

func TestConfirmRecordsAnchor(t *testing.T) {
	led, acct := setup(t, time.Time{})
	ingest(t, led, acct, janCSV, ledgertest.WiseFixture(t, janCSV))
	categorizeAll(t, led, acct)
	f := mustBuild(t, led, acct)
	if err := Confirm(led, f, now); err != nil {
		t.Fatal(err)
	}
	if has, _ := led.HasBatch(acct.ID); !has {
		t.Fatal("HasBatch = false after Confirm")
	}
	if a, ok, err := led.ExportAnchor(acct.ID); err != nil || !ok || !a.Equal(f.Anchor) || a.IsZero() {
		t.Errorf("ExportAnchor = %v, %v, %v; want the file's anchor %v", a, ok, err, f.Anchor)
	}
}

// finalBalanceSetup stores statement A (January, one row "a1") and statement
// B (January to February, closing 150.00) whose first row has id bID and is
// otherwise A's row. It returns B's statement ID.
func finalBalanceSetup(t *testing.T, bID string) (*ledger.Ledger, ledger.Account, int64) {
	t.Helper()
	led, acct := setup(t, time.Time{})
	row := statement.Txn{Date: day(2024, 1, 10), Amount: 10000, Description: "Received money from Sample Payer", SourceID: "a1"}
	store(t, led, acct, "stmt-a", day(2024, 1, 1), day(2024, 1, 31), minor(0), minor(10000), row)
	dup := row
	dup.SourceID = bID
	store(t, led, acct, "stmt-b", day(2024, 1, 1), day(2024, 2, 29), minor(0), minor(15000), dup,
		statement.Txn{Date: day(2024, 2, 10), Amount: 5000, Description: "Received money from Sample Payer", SourceID: "b2"})
	sts, err := led.Statements(acct.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range sts {
		if s.To.Equal(day(2024, 2, 29)) {
			return led, acct, s.ID
		}
	}
	t.Fatal("statement B not stored")
	return nil, ledger.Account{}, 0
}

func TestBlockersFinalBalanceMatches(t *testing.T) {
	led, acct, _ := finalBalanceSetup(t, "a1")
	if txns, _ := led.Txns(acct.ID); len(txns) != 2 {
		t.Fatalf("stored %d rows, want 2 (a1 once, b2)", len(txns))
	}
	if bs, err := Blockers(led, acct); err != nil || len(bs) != 0 {
		t.Fatalf("Blockers = %+v, %v; want none", bs, err)
	}
}

func TestBlockersFinalBalanceDoubleCount(t *testing.T) {
	led, acct, bID := finalBalanceSetup(t, "x1")
	bs, err := Blockers(led, acct)
	want := "2024-01-01 to 2024-02-29: rows add up to 250.00, statement closes at 150.00"
	if err != nil || len(bs) != 1 || bs[0].StatementID != bID || bs[0].String() != want {
		t.Fatalf("Blockers = %+v, %v; want one on statement %d: %q", bs, err, bID, want)
	}
}

func TestBlockersFinalBalanceAccepted(t *testing.T) {
	led, acct, bID := finalBalanceSetup(t, "x1")
	if err := led.Accept(bID, "note"); err != nil {
		t.Fatal(err)
	}
	if bs, err := Blockers(led, acct); err != nil || len(bs) != 0 {
		t.Fatalf("after Accept: Blockers = %+v, %v; want none", bs, err)
	}
}

// TestBlockersFinalBalanceBesideProblems: the latest statement has its own
// problem and also a row stored twice. Both reasons are listed, so accepting
// the problem can't hide the double count.
func TestBlockersFinalBalanceBesideProblems(t *testing.T) {
	led, acct := setup(t, time.Time{})
	row := statement.Txn{Date: day(2024, 1, 10), Amount: 10000, Description: "Received money from Sample Payer", SourceID: "a1"}
	store(t, led, acct, "stmt-a", day(2024, 1, 1), day(2024, 1, 31), minor(0), minor(10000), row)
	dup := row
	dup.SourceID = "x1"
	st := statement.Statement{Account: "11111111", Currency: "CAD", Kind: statement.Multicurrency,
		From: day(2024, 1, 1), To: day(2024, 2, 29), Opening: minor(0), Closing: minor(15000),
		Txns: []statement.Txn{dup, {Date: day(2024, 2, 10), Amount: 5000, Description: "Received money from Sample Payer", SourceID: "b2"}}}
	if _, err := led.Ingest(ledger.FileRecord{SHA: "stmt-b", Name: "stmt-b.csv", ParserID: "wise-balance-csv", IngestedAt: now},
		[]ledger.StatementRecord{{AccountID: acct.ID, IDMethod: "content", St: st, Problems: []string{"synthetic problem"}}}); err != nil {
		t.Fatal(err)
	}
	sts, _ := led.Statements(acct.ID)
	var bID int64
	for _, s := range sts {
		if s.To.Equal(day(2024, 2, 29)) {
			bID = s.ID
		}
	}

	bs, err := Blockers(led, acct)
	want := []Blocker{
		{bID, "2024-01-01 to 2024-02-29", "problems not accepted", KindProblems},
		{bID, "2024-01-01 to 2024-02-29", "rows add up to 250.00, statement closes at 150.00", KindFinal},
	}
	if err != nil || bID == 0 || !slices.Equal(bs, want) {
		t.Fatalf("Blockers = %+v, %v; want %+v", bs, err, want)
	}
}

func TestBuildInvestmentOpensAtZero(t *testing.T) {
	led := ledgertest.Open(t)
	reg := &statement.Registry{}
	reg.Add(statement.Parser{ID: "sample-invest", Institution: "Sample Broker", Kinds: []statement.Kind{statement.Investment}})
	acct := ledger.Account{ID: "sample-tfsa", Institution: "Sample Broker", Kind: statement.Investment,
		Formats: []string{"sample-invest"}, Currency: "CAD", Wallet: "Sample TFSA", Match: "TFSA-1"}
	if err := led.AddAccount(reg, acct); err != nil {
		t.Fatal(err)
	}
	for i, r := range []struct {
		from, to time.Time
		amount   money.Minor
	}{
		{day(2024, 3, 1), day(2024, 3, 31), 50000},
		{day(2024, 1, 1), day(2024, 1, 31), 120000},
	} {
		st := statement.Statement{Account: "TFSA-1", Currency: "CAD", Kind: statement.Investment, From: r.from, To: r.to,
			Txns: []statement.Txn{{Date: r.from.AddDate(0, 0, 4), Amount: r.amount, Description: "Contribution", SourceID: fmt.Sprintf("c%d", i)}}}
		sha := fmt.Sprintf("invest-%d", i)
		if _, err := led.Ingest(ledger.FileRecord{SHA: sha, Name: sha + ".csv", ParserID: "sample-invest", IngestedAt: now},
			[]ledger.StatementRecord{{AccountID: acct.ID, IDMethod: "content", St: st}}); err != nil {
			t.Fatal(err)
		}
	}
	categorizeAll(t, led, acct)

	f := mustBuild(t, led, acct)
	if f.Opening != nil || !f.Anchor.Equal(day(2024, 1, 1)) || len(csvLines(f)) != 3 {
		t.Fatalf("Opening = %v, Anchor = %v, CSV\n%s; want nil, 2024-01-01 and 2 rows", show(f.Opening), f.Anchor, f.CSV)
	}
}

// show prints an optional amount for test failures.
func show(m *money.Minor) any {
	if m == nil {
		return "nil"
	}
	return *m
}

// gapSetup stores January, March (opening away from January's closing, so a
// chain break) and April, and accepts March. extra rows go in a second April
// file. It returns April's statement ID.
func gapSetup(t *testing.T, extra ...statement.Txn) (*ledger.Ledger, ledger.Account, int64) {
	t.Helper()
	led, acct := setup(t, time.Time{})
	row := func(m time.Month, id string) statement.Txn {
		return statement.Txn{Date: day(2024, m, 10), Amount: 10000, Description: "Received money from Sample Payer", SourceID: id}
	}
	store(t, led, acct, "jan", day(2024, 1, 1), day(2024, 1, 31), minor(0), minor(10000), row(1, "j1"))
	store(t, led, acct, "mar", day(2024, 3, 1), day(2024, 3, 31), minor(50000), minor(60000), row(3, "m1"))
	store(t, led, acct, "apr", day(2024, 4, 1), day(2024, 4, 30), minor(60000), minor(70000), row(4, "a1"))
	if len(extra) > 0 {
		store(t, led, acct, "apr-extra", day(2024, 4, 1), day(2024, 4, 30), nil, nil, extra...)
	}
	sts, err := led.Statements(acct.ID)
	if err != nil {
		t.Fatal(err)
	}
	var aprID int64
	for _, s := range sts {
		if s.From.Equal(day(2024, 3, 1)) {
			if err := led.Accept(s.ID, "February statement missing"); err != nil {
				t.Fatal(err)
			}
		}
		if s.Closing != nil && s.To.Equal(day(2024, 4, 30)) {
			aprID = s.ID
		}
	}
	return led, acct, aprID
}

// TestBlockersAcceptedGapResetsBaseline: once March's break is accepted, April
// is checked from March's closing, so it isn't blocked.
func TestBlockersAcceptedGapResetsBaseline(t *testing.T) {
	led, acct, _ := gapSetup(t)
	if bs, err := Blockers(led, acct); err != nil || len(bs) != 0 {
		t.Fatalf("Blockers = %+v, %v; want none", bs, err)
	}
}

// TestBlockersAcceptedGapDoubleCount: an April row stored twice is still caught
// after the accepted gap.
func TestBlockersAcceptedGapDoubleCount(t *testing.T) {
	led, acct, aprID := gapSetup(t, statement.Txn{Date: day(2024, 4, 10), Amount: 10000, Description: "Received money from Sample Payer", SourceID: "x1"})
	bs, err := Blockers(led, acct)
	want := "2024-04-01 to 2024-04-30: rows add up to 800.00, statement closes at 700.00"
	if err != nil || aprID == 0 || len(bs) != 1 || bs[0].StatementID != aprID || bs[0].String() != want {
		t.Fatalf("Blockers = %+v, %v; want one on statement %d: %q", bs, err, aprID, want)
	}
}

// xferLedger holds chq (CAD chequing "Sample Chequing"), visa (CAD credit
// "Sample Visa") and gic (CAD mirrored "Sample GIC").
func xferLedger(t *testing.T) *ledger.Ledger {
	t.Helper()
	led := ledgertest.Open(t)
	reg := &statement.Registry{}
	reg.Add(statement.Parser{ID: "sample-csv", Institution: "Sample Bank", Kinds: []statement.Kind{statement.Chequing, statement.Credit}})
	for _, a := range []ledger.Account{
		{ID: "chq", Kind: statement.Chequing, Formats: []string{"sample-csv"}, Match: "1111", Wallet: "Sample Chequing"},
		{ID: "visa", Kind: statement.Credit, Formats: []string{"sample-csv"}, Match: "2222", Wallet: "Sample Visa"},
		{ID: "gic", Kind: statement.Mirrored, Wallet: "Sample GIC"},
	} {
		a.Institution, a.Currency = "Sample Bank", "CAD"
		if err := led.AddAccount(reg, a); err != nil {
			t.Fatal(err)
		}
	}
	return led
}

var xferSeq int

// xferRow stores one row in account, in its own statement that opens at 0,
// and returns its id.
func xferRow(t *testing.T, led *ledger.Ledger, account string, date time.Time, amount money.Minor, desc string) int64 {
	t.Helper()
	return xferStore(t, led, account, statement.Txn{Date: date, Amount: amount, Description: desc})
}

// xferStore stores x in account, in its own statement that opens at 0, and
// returns its id.
func xferStore(t *testing.T, led *ledger.Ledger, account string, x statement.Txn) int64 {
	t.Helper()
	a := xferAccount(t, led, account)
	xferSeq++
	sha := fmt.Sprintf("xfer-%d", xferSeq)
	st := statement.Statement{Currency: "CAD", Kind: a.Kind, From: x.Date, To: x.Date, Opening: minor(0), Txns: []statement.Txn{x}}
	if _, err := led.Ingest(ledger.FileRecord{SHA: sha, Name: sha + ".csv", ParserID: "sample-csv", IngestedAt: now},
		[]ledger.StatementRecord{{AccountID: account, IDMethod: "content", St: st}}); err != nil {
		t.Fatal(err)
	}
	var id int64
	for _, x := range ledgertest.Txns(t, led, account) {
		id = max(id, x.ID)
	}
	return id
}

func xferAccount(t *testing.T, led *ledger.Ledger, id string) ledger.Account {
	t.Helper()
	a, ok, err := led.Account(id)
	if err != nil || !ok {
		t.Fatalf("Account(%q) = %v, %v", id, ok, err)
	}
	return a
}

func xferBuild(t *testing.T, led *ledger.Ledger, account string) File {
	t.Helper()
	return mustBuild(t, led, xferAccount(t, led, account))
}

func mirror(t *testing.T, led *ledger.Ledger, ids ...int64) {
	t.Helper()
	if _, err := led.AddMirrorRows("gic", ids, nil, now); err != nil {
		t.Fatal(err)
	}
}

func TestBuildMirroredOpensAtZero(t *testing.T) {
	led := xferLedger(t)
	buy := xferRow(t, led, "chq", day(2024, 6, 3), -50000, "SAMPLE GIC PURCHASE")
	redeem := xferRow(t, led, "chq", day(2024, 9, 3), 51000, "SAMPLE GIC REDEMPTION")
	mirror(t, led, buy, redeem)

	f := xferBuild(t, led, "gic")
	want := []string{
		"Date,Type,Category,Amount,Labels,Note",
		"2024/06/03,Income,Transfer,500.00,,SAMPLE GIC PURCHASE",
		"2024/09/03,Expense,Transfer,-510.00,,SAMPLE GIC REDEMPTION",
	}
	if f.Opening != nil || !f.Anchor.Equal(day(2024, 6, 3)) || !slices.Equal(csvLines(f), want) {
		t.Fatalf("Opening = %v, Anchor = %v, CSV\n%s\nwant nil, 2024-06-03 and\n%s", show(f.Opening), f.Anchor, f.CSV, strings.Join(want, "\n"))
	}
}

func TestBuildMirroredLaterOlderRow(t *testing.T) {
	led := xferLedger(t)
	mirror(t, led, xferRow(t, led, "chq", day(2024, 6, 3), -50000, "SAMPLE GIC PURCHASE"))
	if err := Confirm(led, xferBuild(t, led, "gic"), now); err != nil {
		t.Fatal(err)
	}
	mirror(t, led, xferRow(t, led, "chq", day(2024, 5, 1), -10000, "SAMPLE GIC TOP UP"))

	f := xferBuild(t, led, "gic")
	want := []string{"Date,Type,Category,Amount,Labels,Note", "2024/05/01,Income,Transfer,100.00,,SAMPLE GIC TOP UP"}
	if f.Opening != nil || !slices.Equal(csvLines(f), want) || len(f.TxnIDs) != 1 {
		t.Fatalf("Opening = %v, TxnIDs = %v, CSV\n%s\nwant nil, one row and\n%s", show(f.Opening), f.TxnIDs, f.CSV, strings.Join(want, "\n"))
	}
}

// pairChqVisa stores chq -35000 and visa +35000 with the given descriptions
// and pairs them ByAmount.
func pairChqVisa(t *testing.T, led *ledger.Ledger, chqDesc, visaDesc string) (out, in int64) {
	t.Helper()
	out = xferRow(t, led, "chq", day(2024, 6, 10), -35000, chqDesc)
	in = xferRow(t, led, "visa", day(2024, 6, 11), 35000, visaDesc)
	if err := led.AddPairs([]ledger.NewPair{{OutID: out, InID: in, How: ledger.ByAmount}}, nil, now); err != nil {
		t.Fatal(err)
	}
	return out, in
}

func TestBuildPairedRows(t *testing.T) {
	led := xferLedger(t)
	pairChqVisa(t, led, "PAYMENT SAMPLE VISA", "PAYMENT THANK YOU")

	chq := xferBuild(t, led, "chq")
	visa := xferBuild(t, led, "visa")
	if got := csvLines(chq)[1]; got != "2024/06/10,Expense,Transfer,-350.00,,PAYMENT SAMPLE VISA" {
		t.Errorf("chq line %q", got)
	}
	if got := csvLines(visa)[1]; got != "2024/06/11,Income,Transfer,350.00,,PAYMENT THANK YOU" {
		t.Errorf("visa line %q", got)
	}
	if len(chq.NewCategories)+len(visa.NewCategories) != 0 {
		t.Errorf("NewCategories = %v, %v; want none", chq.NewCategories, visa.NewCategories)
	}
}

func TestBuildPairedEmptyDescription(t *testing.T) {
	led := xferLedger(t)
	pairChqVisa(t, led, "", " ")
	alone := xferRow(t, led, "chq", day(2024, 6, 12), -500, "")
	ledgertest.SetCategory(t, led, alone, "Food")

	if got := csvLines(xferBuild(t, led, "chq"))[1:]; !slices.Equal(got, []string{
		"2024/06/10,Expense,Transfer,-350.00,,Transfer to Sample Visa",
		"2024/06/12,Expense,Food,-5.00,,",
	}) {
		t.Errorf("chq lines %q", got)
	}
	if got := csvLines(xferBuild(t, led, "visa"))[1]; got != "2024/06/11,Income,Transfer,350.00,,Transfer from Sample Chequing" {
		t.Errorf("visa line %q", got)
	}
}

func TestMaybeTransfers(t *testing.T) {
	led := xferLedger(t)
	open := xferRow(t, led, "chq", day(2024, 6, 1), -50000, "SAMPLE WITHDRAWAL")
	ledgertest.SetCategory(t, led, xferRow(t, led, "chq", day(2024, 6, 2), -20000, "SAMPLE TRANSFER"), ledger.TransferCategory)
	pairChqVisa(t, led, "PAYMENT SAMPLE VISA", "PAYMENT THANK YOU")
	ledgertest.SetCategory(t, led, xferRow(t, led, "chq", day(2024, 6, 4), -1000, "SAMPLE CAFE"), "Coffee")
	rule, err := led.AddRule(ledger.Rule{Mode: ledger.Contains, Pattern: "SAMPLE CARD", Category: "Bills"})
	if err != nil {
		t.Fatal(err)
	}
	ruled := xferRow(t, led, "chq", day(2024, 6, 3), -9000, "SAMPLE CARD PAYMENT")
	if err := led.SetCategoryEach([]ledger.CategoryChange{{ID: ruled, Category: "Bills", RuleID: rule}}); err != nil {
		t.Fatal(err)
	}
	exported := xferRow(t, led, "chq", day(2024, 6, 5), -7000, "SAMPLE OLD")
	if _, err := led.ConfirmBatch("chq", []int64{exported}, nil, day(2024, 6, 1), now); err != nil {
		t.Fatal(err)
	}

	chq, ok, err := led.Account("chq")
	if err != nil || !ok {
		t.Fatalf("Account chq: %v, %v", ok, err)
	}
	if n, err := MaybeTransfers(led, chq); n != 3 || err != nil {
		t.Fatalf("MaybeTransfers = %d, %v; want 3", n, err)
	}
	ledgertest.SetCategory(t, led, open, "Rent")
	if f := xferBuild(t, led, "chq"); f.MaybeTransfers != 2 {
		t.Fatalf("File.MaybeTransfers = %d, want 2", f.MaybeTransfers)
	}
}

func TestBuildPairedEmptyDescriptionForeign(t *testing.T) {
	led := xferLedger(t)
	out := xferStore(t, led, "chq", statement.Txn{Date: day(2024, 6, 10), Amount: -30000,
		ForeignAmount: 20000, ForeignCurrency: "EUR", Rate: "1.500000"})
	in := xferRow(t, led, "visa", day(2024, 6, 11), 30000, "PAYMENT THANK YOU")
	if err := led.AddPairs([]ledger.NewPair{{OutID: out, InID: in, How: ledger.ByAmount}}, nil, now); err != nil {
		t.Fatal(err)
	}
	if got, want := csvLines(xferBuild(t, led, "chq"))[1], "2024/06/10,Expense,Transfer,-300.00,,Transfer to Sample Visa (EUR 200.00 @ 1.500000)"; got != want {
		t.Fatalf("chq line %q, want %q", got, want)
	}
}
