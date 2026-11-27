package export

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"finex/internal/ledger"
	"finex/internal/money"
	"finex/internal/parsers/wise"
	"finex/internal/reconcile"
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
	led, err := ledger.Open(filepath.Join(t.TempDir(), "finex.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { led.Close() })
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
	p := wise.Parser()
	sts, err := p.Parse(statement.NewFile(name, data, nil))
	if err != nil {
		t.Fatal(err)
	}
	var recs []ledger.StatementRecord
	for _, st := range sts {
		recs = append(recs, ledger.StatementRecord{AccountID: acct.ID, IDMethod: "content", St: st, Problems: reconcile.Check(st, p.Proof)})
	}
	sum := sha256.Sum256(data)
	if _, err := led.Ingest(ledger.FileRecord{SHA: hex.EncodeToString(sum[:]), Name: name, ParserID: p.ID, IngestedAt: now}, recs); err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "parsers", "wise", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// categorizeAll gives every unexported transaction the category "Food".
func categorizeAll(t *testing.T, led *ledger.Ledger, acct ledger.Account) {
	t.Helper()
	txns, err := led.Txns(acct.ID)
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, x := range txns {
		if x.BatchID == 0 {
			ids = append(ids, x.ID)
		}
	}
	if err := led.SetCategory(ids, "Food", nil); err != nil {
		t.Fatal(err)
	}
}

func csvLines(f File) []string {
	return strings.Split(strings.TrimSuffix(string(f.CSV), "\n"), "\n")
}

func mustBuild(t *testing.T, led *ledger.Ledger, acct ledger.Account) File {
	t.Helper()
	f, err := Build(led, acct, today)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestBuildFirstExportHasOpening(t *testing.T) {
	led, acct := setup(t, day(2024, 1, 2))
	ingest(t, led, acct, janCSV, fixture(t, janCSV))
	categorizeAll(t, led, acct)

	f := mustBuild(t, led, acct)
	want := []string{
		"Date,Type,Category,Amount,Labels,Note",
		"2024/01/05,Income,Opening balance,100.00,,Opening balance",
		"2024/01/05,Expense,Food,-12.34,,Card transaction of 12.34 CAD issued by Sample Cafe",
		"2024/01/05,Expense,Food,-0.50,,Wise Charges for: CARD-2",
		"2024/01/10,Expense,Food,-50.00,,Sent money to Sample Person",
	}
	if got := csvLines(f); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("CSV\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if f.Opening == nil || *f.Opening != 10000 {
		t.Fatalf("Opening = %v, want 10000", show(f.Opening))
	}
	if len(f.TxnIDs) != 3 || f.AccountID != acct.ID || f.Wallet != "Wise CAD" || f.Name != "Wise CAD 2026-11-27.csv" {
		t.Fatalf("file = %+v", f)
	}
}

func TestBuildSecondExportOnlyNew(t *testing.T) {
	led, acct := setup(t, day(2024, 1, 2))
	ingest(t, led, acct, janCSV, fixture(t, janCSV))
	categorizeAll(t, led, acct)
	if err := Confirm(led, t.TempDir(), mustBuild(t, led, acct), now); err != nil {
		t.Fatal(err)
	}

	ingest(t, led, acct, febCSV, fixture(t, febCSV))
	// The synthetic February file opens at 0, not January's 37.16: accept the break.
	sts, _ := led.Statements(acct.ID)
	if err := led.Accept(sts[1].ID, "synthetic fixture"); err != nil {
		t.Fatal(err)
	}
	categorizeAll(t, led, acct)

	f := mustBuild(t, led, acct)
	if f.Opening != nil || len(f.TxnIDs) != 3 {
		t.Fatalf("Opening = %v, TxnIDs = %v; want no opening and 3 rows", show(f.Opening), f.TxnIDs)
	}
	lines := csvLines(f)
	if len(lines) != 4 || !strings.HasPrefix(lines[1], "2024/02/01,Income,Food,100.00,") {
		t.Fatalf("CSV\n%s", f.CSV)
	}
}

func TestBuildBlockedByRedStatement(t *testing.T) {
	led, acct := setup(t, time.Time{})
	bad := strings.Replace(string(fixture(t, janCSV)), ",37.16,", ",37.15,", 1)
	ingest(t, led, acct, janCSV, []byte(bad))
	categorizeAll(t, led, acct)

	_, err := Build(led, acct, today)
	var blocked *BlockedError
	if !errors.As(err, &blocked) || len(blocked.Reasons) != 1 || !strings.Contains(blocked.Reasons[0], "2024-01-01 to 2024-01-31") {
		t.Fatalf("err = %v, want a BlockedError naming the period", err)
	}

	sts, _ := led.Statements(acct.ID)
	if err := led.Accept(sts[0].ID, "checked by hand"); err != nil {
		t.Fatal(err)
	}
	mustBuild(t, led, acct)
}

func TestBuildBlockedByChainBreak(t *testing.T) {
	led, acct := setup(t, time.Time{})
	ingest(t, led, acct, janCSV, fixture(t, janCSV))
	ingest(t, led, acct, febCSV, fixture(t, febCSV))
	categorizeAll(t, led, acct)

	_, err := Build(led, acct, today)
	var blocked *BlockedError
	if !errors.As(err, &blocked) || len(blocked.Reasons) != 1 || !strings.Contains(blocked.Reasons[0], "2024-02-01 to 2024-02-29") {
		t.Fatalf("err = %v, want a BlockedError naming February", err)
	}
}

func TestBuildUncategorized(t *testing.T) {
	led, acct := setup(t, day(2024, 1, 2))
	ingest(t, led, acct, janCSV, fixture(t, janCSV))
	_, err := Build(led, acct, today)
	if !errors.Is(err, ErrUncategorized) || !strings.Contains(err.Error(), "3") {
		t.Fatalf("err = %v, want ErrUncategorized with the count 3", err)
	}
}

func TestBuildNothingNew(t *testing.T) {
	led, acct := setup(t, time.Time{})
	if _, err := Build(led, acct, today); !errors.Is(err, ErrNothing) {
		t.Fatalf("empty ledger: err = %v, want ErrNothing", err)
	}
	ingest(t, led, acct, janCSV, fixture(t, janCSV))
	categorizeAll(t, led, acct)
	if err := Confirm(led, t.TempDir(), mustBuild(t, led, acct), now); err != nil {
		t.Fatal(err)
	}
	if _, err := Build(led, acct, today); !errors.Is(err, ErrNothing) {
		t.Fatalf("after export: err = %v, want ErrNothing", err)
	}
}

// TestBuildOpeningWithOverlap: file B overlaps file A, so T2 is stored once.
// The opening must come from the earliest statement plus every stored row
// before the first exported one, not from B's own opening.
func TestBuildOpeningWithOverlap(t *testing.T) {
	led, acct := setup(t, day(2024, 2, 1))
	t1 := statement.Txn{Date: day(2024, 1, 3), Amount: 10000, Description: "Received money from Sample Payer", SourceID: "TRANSFER-501/in"}
	t2 := statement.Txn{Date: day(2024, 1, 20), Amount: -3000, Description: "Card transaction of 30.00 CAD issued by Sample Shop", SourceID: "CARD-502/out"}
	t3 := statement.Txn{Date: day(2024, 2, 10), Amount: -1000, Description: "Card transaction of 10.00 CAD issued by Sample Cafe", SourceID: "CARD-503/out"}
	store := func(sha string, from, to time.Time, opening, closing money.Minor, txns ...statement.Txn) {
		t.Helper()
		st := statement.Statement{Account: "11111111", Currency: "CAD", Kind: statement.Multicurrency,
			From: from, To: to, Opening: minor(opening), Closing: minor(closing), Txns: txns}
		_, err := led.Ingest(ledger.FileRecord{SHA: sha, Name: sha + ".csv", ParserID: "wise-balance-csv", IngestedAt: now},
			[]ledger.StatementRecord{{AccountID: acct.ID, IDMethod: "content", St: st}})
		if err != nil {
			t.Fatal(err)
		}
	}
	store("file-a", day(2024, 1, 1), day(2024, 1, 31), 0, 7000, t1, t2)
	store("file-b", day(2024, 1, 15), day(2024, 2, 28), 10000, 6000, t2, t3)
	categorizeAll(t, led, acct)

	f := mustBuild(t, led, acct)
	if f.Opening == nil || *f.Opening != 7000 || len(f.TxnIDs) != 1 {
		t.Fatalf("Opening = %v, TxnIDs = %v; want 7000 and only T3", show(f.Opening), f.TxnIDs)
	}
	lines := csvLines(f)
	if len(lines) != 3 || lines[1] != "2024/02/10,Income,Opening balance,70.00,,Opening balance" ||
		!strings.Contains(lines[2], "Sample Cafe") {
		t.Fatalf("CSV\n%s", f.CSV)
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
	if _, err := Build(led, acct, today); err == nil || !strings.Contains(err.Error(), "no opening balance") {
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

func TestBuildNameReplacesUnsafeChars(t *testing.T) {
	if got := fileName(`Wise: CAD/USD?`, today); got != "Wise_ CAD_USD_ 2026-11-27.csv" {
		t.Fatalf("got %q", got)
	}
}

func TestConfirmBacksUpFirst(t *testing.T) {
	led, acct := setup(t, time.Time{})
	ingest(t, led, acct, janCSV, fixture(t, janCSV))
	categorizeAll(t, led, acct)
	f := mustBuild(t, led, acct)

	notDir := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(notDir, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Confirm(led, notDir, f, now); err == nil {
		t.Fatal("Confirm with an unwritable backup folder succeeded")
	}
	if has, _ := led.HasBatch(acct.ID); has {
		t.Fatal("a failed backup still recorded the batch")
	}

	dir := t.TempDir()
	if err := Confirm(led, dir, f, now); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	if has, _ := led.HasBatch(acct.ID); !has || len(entries) != 1 {
		t.Fatalf("HasBatch = %v, backups = %d; want true and 1", has, len(entries))
	}
}

// show prints an optional amount for test failures.
func show(m *money.Minor) any {
	if m == nil {
		return "nil"
	}
	return *m
}
