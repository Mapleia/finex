package ingest

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"finex/internal/ledger"
	"finex/internal/parsers"
	"finex/internal/statement"
)

var now = time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)

const cadName = "statement_11111111_CAD_2024-01-01_2024-01-31.csv"

// wiseHeader is the Wise balance-statement header with the columns the parser reads.
const wiseHeader = `"TransferWise ID",Date,Amount,Currency,Description,"Running Balance"` + "\n"

// testLedger opens a temp ledger with a Wise CAD account (Match "11111111")
// and a Wise USD account.
func testLedger(t *testing.T) *ledger.Ledger {
	t.Helper()
	led, err := ledger.Open(filepath.Join(t.TempDir(), "finex.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { led.Close() })
	reg := parsers.Registry()
	for _, a := range []ledger.Account{
		{ID: "wise-cad", Institution: "Wise", Kind: statement.Multicurrency, Formats: []string{"wise-balance-csv"},
			Currency: "CAD", Wallet: "Wise CAD", Match: "11111111"},
		{ID: "wise-usd", Institution: "Wise", Kind: statement.Multicurrency, Formats: []string{"wise-balance-csv"},
			Currency: "USD", Wallet: "Wise USD", Match: "44444444"},
	} {
		if err := led.AddAccount(reg, a); err != nil {
			t.Fatal(err)
		}
	}
	return led
}

// cadFixture returns the synthetic Wise CAD statement under the given name.
func cadFixture(t *testing.T, name string) statement.File {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "parsers", "wise", "testdata", cadName))
	if err != nil {
		t.Fatal(err)
	}
	return statement.NewFile(name, data, nil)
}

func mustCommit(t *testing.T, led *ledger.Ledger, p Preview) ledger.IngestResult {
	t.Helper()
	res, err := Commit(led, p, now)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestPrepareMatchesAccount(t *testing.T) {
	led := testLedger(t)
	p := Prepare(parsers.Registry(), led, cadFixture(t, cadName))
	if p.Err != "" || p.Unsupported != "" || len(p.Statements) != 1 {
		t.Fatalf("preview = %+v", p)
	}
	s := p.Statements[0]
	if s.AccountID != "wise-cad" || s.Problems != nil || s.Refused != "" {
		t.Errorf("AccountID %q, Problems %v, Refused %q", s.AccountID, s.Problems, s.Refused)
	}
	recs, err := records(led, p)
	if err != nil {
		t.Fatal(err)
	}
	if recs[0].IDMethod != "content" {
		t.Errorf("IDMethod = %q, want the parser's content", recs[0].IDMethod)
	}
}

func TestPrepareDuplicateBySHA(t *testing.T) {
	led := testLedger(t)
	reg := parsers.Registry()
	mustCommit(t, led, Prepare(reg, led, cadFixture(t, cadName)))

	p := Prepare(reg, led, cadFixture(t, "renamed.csv"))
	if p.Duplicate == nil || p.Duplicate.Name != cadName {
		t.Fatalf("Duplicate = %+v, want the first name %q", p.Duplicate, cadName)
	}
	if _, err := Commit(led, p, now); err == nil {
		t.Error("Commit of a duplicate succeeded")
	}
}

func TestPrepareAmbiguousAccount(t *testing.T) {
	led := testLedger(t)
	p := Prepare(parsers.Registry(), led, cadFixture(t, "export.csv"))
	if len(p.Statements) != 1 {
		t.Fatalf("preview = %+v", p)
	}
	s := &p.Statements[0]
	if s.AccountID != "" || !reflect.DeepEqual(s.Candidates, []string{"wise-cad"}) {
		t.Fatalf("AccountID %q, Candidates %v", s.AccountID, s.Candidates)
	}
	if _, err := Commit(led, p, now); err == nil {
		t.Fatal("Commit without an account succeeded")
	}
	s.AccountID = "wise-cad"
	s.St.From, s.St.To = time.Time{}, time.Time{}
	if _, err := Commit(led, p, now); err == nil {
		t.Fatal("Commit without a period succeeded")
	}
	s.St.From = time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	s.St.To = time.Date(2024, 1, 31, 0, 0, 0, 0, time.UTC)
	recs, err := records(led, p)
	if err != nil {
		t.Fatal(err)
	}
	if recs[0].IDMethod != "manual" {
		t.Errorf("IDMethod = %q, want manual", recs[0].IDMethod)
	}
	if res := mustCommit(t, led, p); res.New != 4 {
		t.Errorf("New = %d, want 4", res.New)
	}
}

func TestPrepareUnsupported(t *testing.T) {
	reg, led := parsers.Registry(), testLedger(t)
	if p := Prepare(reg, led, statement.NewFile("noise.bin", []byte{0x00, 0x9f, 0x42, 0x17}, nil)); p.Unsupported == "" {
		t.Errorf("random bytes: Unsupported is empty, preview = %+v", p)
	}
	data, err := os.ReadFile(filepath.Join("..", "parsers", "wise", "testdata", "transaction-history.csv"))
	if err != nil {
		t.Fatal(err)
	}
	p := Prepare(reg, led, statement.NewFile("transaction-history.csv", data, nil))
	if !strings.Contains(p.Unsupported, "balance statement") {
		t.Errorf("Unsupported = %q, want the Wise hint", p.Unsupported)
	}
}

func TestPrepareRefusesRowsBeforeFirstExport(t *testing.T) {
	led := testLedger(t)
	reg := parsers.Registry()
	mustCommit(t, led, Prepare(reg, led, cadFixture(t, cadName)))
	txns, err := led.Txns("wise-cad")
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, x := range txns {
		ids = append(ids, x.ID)
	}
	if _, err := led.ConfirmBatch("wise-cad", ids, nil, now); err != nil {
		t.Fatal(err)
	}

	// Two new rows in December, plus the already-known first January row.
	older := statement.NewFile("statement_11111111_CAD_2023-12-01_2024-01-01.csv", []byte(wiseHeader+
		"TRANSFER-1,01-01-2024,100.00,CAD,Received money from Sample Payer with reference TEST,100.00\n"+
		"CARD-5,20-12-2023,-5.00,CAD,Card transaction of 5.00 CAD issued by Sample Bakery,0.00\n"+
		"TRANSFER-0,15-12-2023,5.00,CAD,Received money from Sample Payer,5.00\n"), nil)
	p := Prepare(reg, led, older)
	if len(p.Statements) != 1 {
		t.Fatalf("preview = %+v", p)
	}
	refused := p.Statements[0].Refused
	if !strings.Contains(refused, "2 new rows") || !strings.Contains(refused, "2024-01-01") {
		t.Errorf("Refused = %q, want the count 2 and the date 2024-01-01", refused)
	}
	if _, err := Commit(led, p, now); err == nil {
		t.Error("Commit of a refused statement succeeded")
	}

	later := statement.NewFile("statement_11111111_CAD_2024-02-01_2024-02-29.csv", []byte(wiseHeader+
		"TRANSFER-8,01-02-2024,10.00,CAD,Received money from Sample Payer,47.16\n"), nil)
	p = Prepare(reg, led, later)
	if len(p.Statements) != 1 || p.Statements[0].Refused != "" {
		t.Fatalf("later rows refused: %+v", p)
	}
	mustCommit(t, led, p)
}

func TestPrepareKeepsRedStatements(t *testing.T) {
	led := testLedger(t)
	// The second row's balance should be 90.00.
	broken := statement.NewFile("statement_11111111_CAD_2024-03-01_2024-03-31.csv", []byte(wiseHeader+
		"CARD-3,05-03-2024,-10.00,CAD,Card transaction of 10.00 CAD issued by Sample Cafe,95.00\n"+
		"TRANSFER-2,01-03-2024,100.00,CAD,Received money from Sample Payer,100.00\n"), nil)
	p := Prepare(parsers.Registry(), led, broken)
	if len(p.Statements) != 1 || p.Statements[0].Problems == nil {
		t.Fatalf("want one statement with problems, preview = %+v", p)
	}
	mustCommit(t, led, p)
	sts, err := led.Statements("wise-cad")
	if err != nil {
		t.Fatal(err)
	}
	if len(sts) != 1 || !reflect.DeepEqual(sts[0].Problems, p.Statements[0].Problems) {
		t.Errorf("stored statements = %+v, want the problems %v", sts, p.Statements[0].Problems)
	}
}

func TestCommitEmptyFileRecordsFileOnly(t *testing.T) {
	led := testLedger(t)
	reg := parsers.Registry()
	empty := statement.NewFile("statement_11111111_CAD_2024-04-01_2024-04-30.csv", []byte(wiseHeader), nil)
	p := Prepare(reg, led, empty)
	if p.Err != "" || len(p.Statements) != 0 {
		t.Fatalf("preview = %+v", p)
	}
	mustCommit(t, led, p)
	if p := Prepare(reg, led, empty); p.Duplicate == nil {
		t.Error("re-dropped empty file is not a duplicate")
	}
}
