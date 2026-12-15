package ingest

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"finex/internal/ledger"
	"finex/internal/ledger/ledgertest"
	"finex/internal/money"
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
	return openLedger(t, wiseAccount("wise-cad", "CAD", "11111111"), wiseAccount("wise-usd", "USD", "44444444"))
}

// wiseAccount is a Wise balance account set up with the given Match.
func wiseAccount(id, currency, match string) ledger.Account {
	return ledger.Account{ID: id, Institution: "Wise", Kind: statement.Multicurrency, Formats: []string{"wise-balance-csv"},
		Currency: currency, Wallet: id, Match: match}
}

// openLedger opens a temp ledger holding the given accounts.
func openLedger(t *testing.T, accounts ...ledger.Account) *ledger.Ledger {
	t.Helper()
	led := ledgertest.Open(t)
	reg := parsers.Registry()
	for _, a := range accounts {
		if err := led.AddAccount(reg, a); err != nil {
			t.Fatal(err)
		}
	}
	return led
}

// roundTrip sends p through encoding/json, as the page does.
func roundTrip(t *testing.T, p Preview) Preview {
	t.Helper()
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var out Preview
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestPeriodlessStatementSurvivesRoundTrip(t *testing.T) {
	led := testLedger(t)
	// A parser that names the account but prints no period.
	var reg statement.Registry
	reg.Add(statement.Parser{
		ID:     "wise-balance-csv",
		Proof:  statement.ProofNone,
		Detect: func(statement.File) statement.Confidence { return statement.Content },
		Parse: func(statement.File) ([]statement.Statement, error) {
			return []statement.Statement{{Account: "11111111", Currency: "CAD", Kind: statement.Multicurrency, IDMethod: "content",
				Txns: []statement.Txn{{Date: time.Date(2024, 5, 2, 0, 0, 0, 0, time.UTC), Amount: 100, Description: "Sample", SourceID: "X-1/in"}}}}, nil
		},
	})
	p := Prepare(&reg, led, statement.NewFile("periodless.csv", []byte("x"), nil))
	if len(p.Statements) != 1 || !p.Statements[0].NeedsPeriod || p.Statements[0].AccountID != "wise-cad" {
		t.Fatalf("preview = %+v, want wise-cad with NeedsPeriod", p)
	}
	p = roundTrip(t, p)
	if _, err := Commit(&reg, led, p, now); err == nil {
		t.Fatal("Commit without a period succeeded after a round trip")
	}
	p.Statements[0].St.From = time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
	p.Statements[0].St.To = time.Date(2024, 5, 31, 0, 0, 0, 0, time.UTC)
	p = roundTrip(t, p)
	recs, err := records(&reg, led, p)
	if err != nil {
		t.Fatal(err)
	}
	if recs[0].IDMethod != "manual" {
		t.Errorf("IDMethod = %q after a round trip, want manual", recs[0].IDMethod)
	}
	if _, err := Commit(&reg, led, p, now); err != nil {
		t.Fatal(err)
	}
}

func TestEmptyMatchIsNeverAutomatic(t *testing.T) {
	// Only an account with an empty Match fits: the user must pick it.
	led := openLedger(t, wiseAccount("wise-any", "CAD", ""))
	p := Prepare(parsers.Registry(), led, cadFixture(t, cadName))
	if len(p.Statements) != 1 {
		t.Fatalf("preview = %+v", p)
	}
	if s := p.Statements[0]; s.AccountID != "" || !reflect.DeepEqual(s.Candidates, []string{"wise-any"}) {
		t.Errorf("AccountID %q, Candidates %v; want no auto-match and wise-any as a candidate", s.AccountID, s.Candidates)
	}

	// Beside an account whose Match fits, that account is the automatic match.
	led = openLedger(t, wiseAccount("wise-any", "CAD", ""), wiseAccount("wise-cad", "CAD", "11111111"))
	p = Prepare(parsers.Registry(), led, cadFixture(t, cadName))
	s := p.Statements[0]
	if s.AccountID != "wise-cad" || !reflect.DeepEqual(s.Candidates, []string{"wise-any", "wise-cad"}) {
		t.Fatalf("AccountID %q, Candidates %v; want wise-cad matched among both", s.AccountID, s.Candidates)
	}
	recs, err := records(parsers.Registry(), led, p)
	if err != nil {
		t.Fatal(err)
	}
	if recs[0].IDMethod != "content" {
		t.Errorf("IDMethod = %q, want the parser's content", recs[0].IDMethod)
	}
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
	res, err := Commit(parsers.Registry(), led, p, now)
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
	recs, err := records(parsers.Registry(), led, p)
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
	if _, err := Commit(parsers.Registry(), led, p, now); err == nil {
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
	if _, err := Commit(parsers.Registry(), led, p, now); err == nil {
		t.Fatal("Commit without an account succeeded")
	}
	s.AccountID = "wise-cad"
	s.St.From, s.St.To = time.Time{}, time.Time{}
	if _, err := Commit(parsers.Registry(), led, p, now); err == nil {
		t.Fatal("Commit without a period succeeded")
	}
	s.St.From = time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	s.St.To = time.Date(2024, 1, 31, 0, 0, 0, 0, time.UTC)
	recs, err := records(parsers.Registry(), led, p)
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
	if _, err := led.ConfirmBatch("wise-cad", ids, nil, time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), now); err != nil {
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
	if !strings.Contains(refused, "2 new rows are posted before 2024-01-01") {
		t.Errorf("Refused = %q, want the count 2 and the anchor 2024-01-01", refused)
	}
	if _, err := Commit(parsers.Registry(), led, p, now); err == nil {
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

// TestRefusalUsesPostedDate: the first export opened from a February statement
// holding a row bought Jan 30 and posted Feb 1. Its opening includes every row
// posted before Feb 1, whatever its transaction date.
func TestRefusalUsesPostedDate(t *testing.T) {
	led := testLedger(t)
	d := func(m time.Month, day int) time.Time { return time.Date(2024, m, day, 0, 0, 0, 0, time.UTC) }
	opening := money.Minor(20000)
	feb := statement.Statement{Account: "11111111", Currency: "CAD", Kind: statement.Multicurrency, From: d(2, 1), To: d(2, 29),
		Opening: &opening, Txns: []statement.Txn{{Date: d(1, 30), Posted: d(2, 1), Amount: -1000, Description: "Sample Cafe", SourceID: "CARD-1"}}}
	if _, err := led.Ingest(ledger.FileRecord{SHA: "feb", Name: "feb.csv", ParserID: "wise-balance-csv", IngestedAt: now},
		[]ledger.StatementRecord{{AccountID: "wise-cad", IDMethod: "content", St: feb}}); err != nil {
		t.Fatal(err)
	}
	txns, err := led.Txns("wise-cad")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := led.ConfirmBatch("wise-cad", []int64{txns[0].ID}, nil, d(2, 1), now); err != nil {
		t.Fatal(err)
	}

	jan := func(x statement.Txn) statement.Statement {
		return statement.Statement{Account: "11111111", Currency: "CAD", From: d(1, 1), To: d(2, 1), Txns: []statement.Txn{x}}
	}
	// Dated and posted the day before the anchor: inside the exported opening.
	msg, err := refusal(parsers.Registry(), led, "wise-cad", "wise-balance-csv", jan(statement.Txn{Date: d(1, 31), Posted: d(1, 31), Amount: -500, Description: "Sample Shop", SourceID: "CARD-2"}))
	if err != nil || msg != "1 new row is posted before 2024-02-01, where this account's first export opened. "+
		"The balance exported then already includes it, so adding it now would count it twice." {
		t.Errorf("refusal = %q, %v; want the posted-before sentence", msg, err)
	}
	// Bought before the first exported row but posted on the anchor day: not in the opening.
	for _, x := range []statement.Txn{
		{Date: d(2, 1), Posted: d(2, 1), Amount: -700, Description: "Sample Bakery", SourceID: "CARD-3"},
		{Date: d(1, 29), Posted: d(2, 1), Amount: -800, Description: "Sample Grocer", SourceID: "CARD-4"},
	} {
		if msg, err := refusal(parsers.Registry(), led, "wise-cad", "wise-balance-csv", jan(x)); err != nil || msg != "" {
			t.Errorf("refusal(%s posted %s) = %q, %v; want none", x.Date.Format(time.DateOnly), x.Posted.Format(time.DateOnly), msg, err)
		}
	}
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

func TestCommitRechecksProblems(t *testing.T) {
	led := testLedger(t)
	// The second row's balance should be 90.00.
	broken := statement.NewFile("statement_11111111_CAD_2024-03-01_2024-03-31.csv", []byte(wiseHeader+
		"CARD-3,05-03-2024,-10.00,CAD,Card transaction of 10.00 CAD issued by Sample Cafe,95.00\n"+
		"TRANSFER-2,01-03-2024,100.00,CAD,Received money from Sample Payer,100.00\n"), nil)
	p := Prepare(parsers.Registry(), led, broken)
	if len(p.Statements) != 1 || p.Statements[0].Problems == nil {
		t.Fatalf("want one statement with problems, preview = %+v", p)
	}
	// The page dropped the problems on the way back.
	p.Statements[0].Problems = nil
	mustCommit(t, led, p)
	sts, err := led.Statements("wise-cad")
	if err != nil {
		t.Fatal(err)
	}
	if len(sts) != 1 || sts[0].Problems == nil {
		t.Errorf("stored statements = %+v, want the problems found again", sts)
	}
}

func TestCommitIgnoresStaleRefusal(t *testing.T) {
	// wise-any fits every CAD statement and has never been exported.
	led := openLedger(t, wiseAccount("wise-cad", "CAD", "11111111"), wiseAccount("wise-any", "CAD", ""))
	reg := parsers.Registry()
	mustCommit(t, led, Prepare(reg, led, cadFixture(t, cadName)))
	txns, err := led.Txns("wise-cad")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := led.ConfirmBatch("wise-cad", []int64{txns[0].ID}, nil, time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), now); err != nil {
		t.Fatal(err)
	}

	older := statement.NewFile("statement_11111111_CAD_2023-12-01_2023-12-31.csv", []byte(wiseHeader+
		"TRANSFER-0,15-12-2023,5.00,CAD,Received money from Sample Payer,5.00\n"), nil)
	p := Prepare(reg, led, older)
	if len(p.Statements) != 1 || p.Statements[0].Refused == "" {
		t.Fatalf("want wise-cad to refuse the older rows, preview = %+v", p)
	}
	p.Statements[0].AccountID = "wise-any"
	if _, err := Commit(parsers.Registry(), led, p, now); err != nil {
		t.Errorf("Commit to an unexported account: %v", err)
	}
}

func TestPrepareRefusesReimportedRowsWithoutID(t *testing.T) {
	led := testLedger(t)
	reg := parsers.Registry()
	const janName = "statement_11111111_CAD_2024-01-01_2024-01-31.csv"
	idless := ",05-01-2024,-5.00,CAD,Sample Fee,95.00\n" +
		"TRANSFER-1,01-01-2024,100.00,CAD,Received money from Sample Payer,100.00\n"
	mustCommit(t, led, Prepare(reg, led, statement.NewFile(janName, []byte(wiseHeader+idless), nil)))

	// An overlapping download that repeats the id-less fee.
	again := statement.NewFile("statement_11111111_CAD_2024-01-02_2024-02-29.csv", []byte(wiseHeader+
		"TRANSFER-8,01-02-2024,10.00,CAD,Received money from Sample Payer,105.00\n"+idless), nil)
	p := Prepare(reg, led, again)
	if len(p.Statements) != 1 {
		t.Fatalf("preview = %+v", p)
	}
	refused := p.Statements[0].Refused
	if !strings.HasPrefix(refused, "1 row without") || !strings.HasSuffix(refused, "Adding it again would count it twice.") ||
		!strings.Contains(refused, janName) || !strings.Contains(refused, "already imported") {
		t.Errorf("Refused = %q, want the count 1 and the earlier file %q", refused, janName)
	}
	if _, err := Commit(reg, led, p, now); err == nil {
		t.Error("Commit of a re-imported statement succeeded")
	}

	// An id-less row that no stored row equals is new, even in an overlapping period.
	other := statement.NewFile("statement_11111111_CAD_2024-01-02_2024-02-29.csv", []byte(wiseHeader+
		",20-01-2024,-7.00,CAD,Sample Fee,93.00\n"), nil)
	if p := Prepare(reg, led, other); len(p.Statements) != 1 || p.Statements[0].Refused != "" {
		t.Errorf("statement with a new id-less row refused: %+v", p)
	}
}

// exportedFeb commits and exports a February Wise CAD row, so rows dated
// before 2024-02-01 are refused for wise-cad.
func exportedFeb(t *testing.T, led *ledger.Ledger) {
	t.Helper()
	feb := statement.NewFile("statement_11111111_CAD_2024-02-01_2024-02-29.csv", []byte(wiseHeader+
		"TRANSFER-8,01-02-2024,10.00,CAD,Received money from Sample Payer,10.00\n"), nil)
	mustCommit(t, led, Prepare(parsers.Registry(), led, feb))
	txns, err := led.Txns("wise-cad")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := led.ConfirmBatch("wise-cad", []int64{txns[0].ID}, nil, time.Date(2024, 2, 1, 0, 0, 0, 0, time.UTC), now); err != nil {
		t.Fatal(err)
	}
}

func TestReviseAfterPickingAccount(t *testing.T) {
	led := openLedger(t, wiseAccount("wise-cad", "CAD", "11111111"), wiseAccount("wise-any", "CAD", ""))
	exportedFeb(t, led)
	reg := parsers.Registry()

	p := Prepare(reg, led, cadFixture(t, "export.csv"))
	if len(p.Statements) != 1 || p.Statements[0].AccountID != "" || len(p.Statements[0].Candidates) != 2 {
		t.Fatalf("want one ambiguous statement, preview = %+v", p)
	}
	p.Statements[0].AccountID = "wise-cad"
	got := Revise(reg, led, p)
	if r := got.Statements[0].Refused; !strings.Contains(r, "new rows are posted before 2024-02-01") {
		t.Errorf("Refused = %q, want the before-first-export sentence", r)
	}
	if p.Statements[0].Refused != "" {
		t.Error("Revise changed its argument")
	}

	// The account that was never exported takes the same file.
	p.Statements[0].AccountID = "wise-any"
	if r := Revise(reg, led, p).Statements[0].Refused; r != "" {
		t.Errorf("Refused = %q for an unexported account, want none", r)
	}
	// No account yet is the needs-account state, not a refusal.
	p.Statements[0].AccountID = ""
	if r := Revise(reg, led, p).Statements[0].Refused; r != "" {
		t.Errorf("Refused = %q without an account, want none", r)
	}
}

func TestReviseWrongAccount(t *testing.T) {
	led := testLedger(t)
	reg := parsers.Registry()
	p := Prepare(reg, led, cadFixture(t, cadName))
	p.Statements[0].AccountID = "wise-usd"
	got := Revise(reg, led, p).Statements[0]
	if !strings.Contains(got.Refused, "doesn't fit account") {
		t.Errorf("Refused = %q, want doesn't fit account", got.Refused)
	}
	if got.AccountID != "wise-usd" {
		t.Errorf("AccountID = %q, Revise must keep the user's pick", got.AccountID)
	}
	p.Statements[0].AccountID = "no-such-account"
	if r := Revise(reg, led, p).Statements[0].Refused; !strings.Contains(r, "doesn't fit account") {
		t.Errorf("Refused = %q for an unknown account", r)
	}
}

func TestReviseRerunsProblems(t *testing.T) {
	led := testLedger(t)
	reg := parsers.Registry()
	p := Prepare(reg, led, cadFixture(t, cadName))
	if p.Statements[0].Problems != nil {
		t.Fatalf("fixture has problems: %v", p.Statements[0].Problems)
	}
	bad := money.Minor(1)
	p.Statements[0].St.Closing = &bad
	p.Statements[0].Candidates = []string{"stale"}
	got := Revise(reg, led, p).Statements[0]
	if len(got.Problems) == 0 {
		t.Error("Problems is empty after editing Closing")
	}
	if !reflect.DeepEqual(got.Candidates, []string{"wise-cad"}) {
		t.Errorf("Candidates = %v, want them worked out again", got.Candidates)
	}
}

func TestReviseLeavesUnusablePreviews(t *testing.T) {
	led := testLedger(t)
	reg := parsers.Registry()
	for _, p := range []Preview{{Err: "boom"}, {Unsupported: "no parser"}, {Duplicate: &ledger.FileRecord{Name: "x"}}} {
		p.Statements = []Planned{{AccountID: "wise-cad", Refused: "keep"}}
		if got := Revise(reg, led, p); !reflect.DeepEqual(got, p) {
			t.Errorf("Revise changed %+v into %+v", p, got)
		}
	}
	if got := Revise(reg, led, Preview{ParserID: "nope", Statements: []Planned{{}}}); got.Err == "" {
		t.Error("unknown parser: Err is empty")
	}
}

// TestRematch: a statement waiting for an account gets the one account that
// matches it by itself once that account exists; a pick and an unusable
// preview are left as they are (AddAccount refuses accounts that could both
// match one statement, so an ambiguous match cannot arise here).
func TestRematch(t *testing.T) {
	reg := parsers.Registry()
	for _, tc := range []struct {
		name   string
		add    []ledger.Account
		pick   string // the account the user already chose
		picked []int  // Rematch's picked
		want   string
	}{
		{"one suffix match is assigned", []ledger.Account{wiseAccount("wise-cad", "CAD", "11111111")}, "", nil, "wise-cad"},
		{"an existing pick is kept", []ledger.Account{wiseAccount("wise-cad", "CAD", "11111111"), wiseAccount("wise-any", "CAD", "")}, "wise-any", nil, "wise-any"},
		{"a cleared pick is kept", []ledger.Account{wiseAccount("wise-cad", "CAD", "11111111")}, "", []int{0}, ""},
		{"no account stays unassigned", nil, "", nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			led := openLedger(t)
			p := Prepare(reg, led, cadFixture(t, cadName))
			for _, a := range tc.add {
				if err := led.AddAccount(reg, a); err != nil {
					t.Fatal(err)
				}
			}
			p.Statements[0].AccountID = tc.pick
			got := Rematch(reg, led, p, tc.picked)
			if s := got.Statements[0]; s.AccountID != tc.want || len(s.Candidates) != len(tc.add) {
				t.Errorf("AccountID %q with %d candidates; want %q with %d", s.AccountID, len(s.Candidates), tc.want, len(tc.add))
			}
			if p.Statements[0].AccountID != tc.pick {
				t.Error("Rematch changed its argument")
			}
		})
	}
	dup := Preview{Duplicate: &ledger.FileRecord{Name: "x"}, Statements: []Planned{{}}}
	if got := Rematch(reg, openLedger(t, wiseAccount("wise-cad", "CAD", "11111111")), dup, nil); !reflect.DeepEqual(got, dup) {
		t.Errorf("a duplicate preview changed: %+v", got)
	}
}

func TestRefusalSingular(t *testing.T) {
	led := testLedger(t)
	exportedFeb(t, led)
	one := statement.NewFile("statement_11111111_CAD_2024-01-01_2024-02-01.csv", []byte(wiseHeader+
		"TRANSFER-8,01-02-2024,10.00,CAD,Received money from Sample Payer,10.00\n"+
		"TRANSFER-0,15-01-2024,5.00,CAD,Received money from Sample Payer,5.00\n"), nil)
	p := Prepare(parsers.Registry(), led, one)
	if len(p.Statements) != 1 {
		t.Fatalf("preview = %+v", p)
	}
	r := p.Statements[0].Refused
	if !strings.HasPrefix(r, "1 new row is posted before 2024-02-01") || !strings.HasSuffix(r, "so adding it now would count it twice.") {
		t.Errorf("Refused = %q, want the singular sentence", r)
	}
}

func TestMatchListsSeveralIdentifiers(t *testing.T) {
	reg := parsers.Registry()
	oldName := "statement_99999999_CAD_2024-01-01_2024-01-31.csv"

	// A replaced card: one account lists the old and the new identifier.
	led := openLedger(t, wiseAccount("wise-cad", "CAD", "99999999, 11111111"))
	for _, name := range []string{oldName, cadName} {
		if s := Prepare(reg, led, cadFixture(t, name)).Statements[0]; s.AccountID != "wise-cad" {
			t.Errorf("%s: AccountID %q, want wise-cad", name, s.AccountID)
		}
	}

	// Two listing accounts: the one whose item fits is chosen.
	led = openLedger(t, wiseAccount("wise-a", "CAD", "22222222, 99999999"), wiseAccount("wise-b", "CAD", "11111111"))
	for name, want := range map[string]string{oldName: "wise-a", cadName: "wise-b"} {
		s := Prepare(reg, led, cadFixture(t, name)).Statements[0]
		if s.AccountID != want || !reflect.DeepEqual(s.Candidates, []string{want}) {
			t.Errorf("%s: AccountID %q, Candidates %v; want %s alone", name, s.AccountID, s.Candidates, want)
		}
	}
}

func TestBlankMatchItemFitsNothing(t *testing.T) {
	// An unnormalised Match of only separators must not fit by suffix.
	a := wiseAccount("wise-cad", "CAD", " , ")
	st := statement.Statement{Account: "11111111", Currency: "CAD", Kind: statement.Multicurrency}
	ids, auto := match([]ledger.Account{a}, "wise-balance-csv", st)
	if auto != "" || !reflect.DeepEqual(ids, []string{"wise-cad"}) {
		t.Errorf("ids %v, auto %q; want a candidate that is never automatic", ids, auto)
	}
	a.Match = "ABC"
	st.Account = "x-abc"
	if _, auto := match([]ledger.Account{a}, "wise-balance-csv", st); auto != "wise-cad" {
		t.Errorf("auto %q, want a case-insensitive fit", auto)
	}
}

func TestMatchFiltersByKind(t *testing.T) {
	// One parser serves chequing and savings, as Simplii's does.
	reg, led := stubBank(t, []statement.Kind{statement.Chequing, statement.Savings}, statement.Savings)
	acct := func(id string, k statement.Kind, match string) ledger.Account {
		return ledger.Account{ID: id, Institution: "Test", Kind: k, Formats: []string{"test-bank"}, Currency: "CAD", Wallet: id, Match: match}
	}
	for _, a := range []ledger.Account{acct("chq", statement.Chequing, ""), acct("sav", statement.Savings, "")} {
		if err := led.AddAccount(reg, a); err != nil {
			t.Fatal(err)
		}
	}

	// No identifier: only the savings account is offered, and none is automatic.
	p := Prepare(reg, led, statement.NewFile("s.csv", []byte("x"), nil))
	if p.Err != "" || len(p.Statements) != 1 {
		t.Fatalf("preview = %+v", p)
	}
	if s := p.Statements[0]; !reflect.DeepEqual(s.Candidates, []string{"sav"}) || s.AccountID != "" {
		t.Errorf("Candidates %v, AccountID %q; want [sav] and no automatic account", s.Candidates, s.AccountID)
	}

	// Both accounts list the identifier: the kind picks the savings one.
	accounts := []ledger.Account{acct("chq", statement.Chequing, "9999"), acct("sav", statement.Savings, "9999")}
	st := statement.Statement{Kind: statement.Savings, Account: "9999", Currency: "CAD"}
	if ids, auto := match(accounts, "test-bank", st); auto != "sav" || !reflect.DeepEqual(ids, []string{"sav"}) {
		t.Errorf("ids %v, auto %q; want sav alone", ids, auto)
	}
	// A statement with no kind fits nothing.
	st.Kind = ""
	if ids, auto := match(accounts, "test-bank", st); auto != "" || len(ids) != 0 {
		t.Errorf("ids %v, auto %q; want no candidates", ids, auto)
	}
}

func TestPrepareRefusesEmptyKind(t *testing.T) {
	reg, led := stubBank(t, []statement.Kind{statement.Chequing}, "")
	p := Prepare(reg, led, statement.NewFile("s.csv", []byte("x"), nil))
	if want := `parser "test-bank" gave statement 1 no account kind`; p.Err != want {
		t.Fatalf("Err = %q, want %q", p.Err, want)
	}
}

// A mirrored wallet has no statements: picking it by hand is refused with a
// sentence that says so, in Revise and in Commit.
func TestMirroredAccountTakesNoStatement(t *testing.T) {
	gic := ledger.Account{ID: "gic", Institution: "Sample Bank", Kind: statement.Mirrored, Currency: "CAD", Wallet: "Sample GIC"}
	led := openLedger(t, wiseAccount("wise-cad", "CAD", "11111111"), gic)
	reg := parsers.Registry()
	p := Prepare(reg, led, cadFixture(t, cadName))
	p.Statements[0].AccountID = "gic"
	want := `wallet "Sample GIC" is mirrored: it has no statements`
	if r := Revise(reg, led, p).Statements[0].Refused; r != want {
		t.Errorf("Refused = %q, want %q", r, want)
	}
	if _, err := Commit(reg, led, p, now); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("Commit error = %v, want %q", err, want)
	}
	if txns, _ := led.Txns("gic"); len(txns) != 0 {
		t.Errorf("gic got %d rows", len(txns))
	}
}

// bankOf returns a registry whose "test-bank" parser serves kinds and parses
// any file to sts.
func bankOf(kinds []statement.Kind, proof statement.Proof, sts ...statement.Statement) *statement.Registry {
	reg := &statement.Registry{}
	reg.Add(statement.Parser{
		ID: "test-bank", Institution: "Test", Kinds: kinds, Proof: proof,
		Detect: func(statement.File) statement.Confidence { return statement.Content },
		Parse:  func(statement.File) ([]statement.Statement, error) { return sts, nil },
	})
	return reg
}

// stubBank returns bankOf for one May 2024 statement of the given kind
// (possibly empty), and an empty temp ledger.
func stubBank(t *testing.T, kinds []statement.Kind, kind statement.Kind) (*statement.Registry, *ledger.Ledger) {
	t.Helper()
	return bankOf(kinds, statement.ProofNone, statement.Statement{Currency: "CAD", Kind: kind, IDMethod: "content",
		From: ledgertest.Date("2024-05-01"), To: ledgertest.Date("2024-05-31")}), ledgertest.Open(t)
}

// A statement downloaded again as a file with other bytes: same account, same
// period, every row known (by SourceID, or for the id-less fee by its details). It is refused,
// naming the earlier file, and Commit stores nothing. A later statement that
// repeats a known row (posted late) still ingests.
func TestPrepareRefusesSamePeriodWithKnownRows(t *testing.T) {
	led := testLedger(t)
	reg := parsers.Registry()
	rows := "TRANSFER-1,02-01-2024,100.00,CAD,Received money from Sample Payer,100.00\n" +
		"TRANSFER-2,03-01-2024,-5.00,CAD,Sample Shop,95.00\n" +
		",05-01-2024,-1.00,CAD,Sample Fee,94.00\n"
	mustCommit(t, led, Prepare(reg, led, statement.NewFile(cadName, []byte(wiseHeader+rows), nil)))

	// Same name and period, other bytes (a re-download), every row known.
	again := statement.NewFile(cadName, []byte(wiseHeader+rows+"\n"), nil)
	p := Prepare(reg, led, again)
	if p.Duplicate != nil || len(p.Statements) != 1 {
		t.Fatalf("preview = %+v", p)
	}
	if want := `already imported as "` + cadName + `"`; !strings.Contains(p.Statements[0].Refused, want) {
		t.Errorf("Refused = %q, want it to contain %q", p.Statements[0].Refused, want)
	}
	if _, err := Commit(reg, led, p, now); err == nil {
		t.Error("Commit of a re-downloaded statement succeeded")
	}
	if _, ok, _ := led.FileBySHA(p.SHA); ok {
		t.Error("the re-downloaded file was stored")
	}
	if sts, _ := led.Statements("wise-cad"); len(sts) != 1 {
		t.Errorf("wise-cad has %d statements, want 1", len(sts))
	}

	// The next statement repeats a known row: another period, so it ingests.
	feb := statement.NewFile("statement_11111111_CAD_2024-02-01_2024-02-29.csv", []byte(wiseHeader+
		"TRANSFER-2,03-01-2024,-5.00,CAD,Sample Shop,95.00\n"), nil)
	if p := Prepare(reg, led, feb); len(p.Statements) != 1 || p.Statements[0].Refused != "" {
		t.Errorf("next statement refused: %+v", p)
	}
}

// A rowless statement adds nothing to a period already stored, so it is
// refused without claiming its rows are known; for a new period it ingests.
// A known id with other details isn't "already stored": Commit's conflict
// names the difference.
func TestSamePeriodRowlessAndCorrected(t *testing.T) {
	reg, led := stubBank(t, []statement.Kind{statement.Chequing}, statement.Chequing)
	if err := led.AddAccount(reg, ledger.Account{ID: "chq", Institution: "Test", Kind: statement.Chequing,
		Formats: []string{"test-bank"}, Currency: "CAD", Wallet: "Sample Chequing"}); err != nil {
		t.Fatal(err)
	}
	prepare := func(data string) Preview {
		p := Prepare(reg, led, statement.NewFile("may.csv", []byte(data), nil))
		p.Statements[0].AccountID = "chq"
		return Revise(reg, led, p)
	}
	first := prepare("first")
	if r := first.Statements[0].Refused; r != "" {
		t.Fatalf("rowless statement for a new period refused: %q", r)
	}
	if _, err := Commit(reg, led, first, now); err != nil {
		t.Fatal(err)
	}
	if r := prepare("again").Statements[0].Refused; !strings.Contains(r, `already imported as "may.csv"`) ||
		!strings.Contains(r, "no rows") || strings.Contains(r, "every row") {
		t.Errorf("Refused = %q, want the earlier file and that this one has no rows", r)
	}

	wise := testLedger(t)
	row := "TRANSFER-1,02-01-2024,%s,CAD,Received money from Sample Payer,100.00\n"
	mustCommit(t, wise, Prepare(parsers.Registry(), wise, statement.NewFile(cadName, []byte(wiseHeader+fmt.Sprintf(row, "100.00")), nil)))
	p := Prepare(parsers.Registry(), wise, statement.NewFile(cadName, []byte(wiseHeader+fmt.Sprintf(row, "90.00")), nil))
	if _, err := Commit(parsers.Registry(), wise, p, now); !errors.Is(err, ledger.ErrConflict) {
		t.Errorf("Commit of a corrected row = %v, want ErrConflict", err)
	}
}

// TestOtherFormatOverlapRefused: an RBC chequing wallet takes both the QBO and
// the PDF, but never both for one day. The PDF runs from 2023-12-13 to
// 2024-01-12, the QBO from 2024-01-01 to 2024-03-31.
func TestOtherFormatOverlapRefused(t *testing.T) {
	reg := parsers.Registry()
	read := func(path ...string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(append([]string{"..", "parsers"}, path...)...))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	text := map[string]string{"-raw": read("rbcchequing", "testdata", "pages.txt"), "-table": read("rbcchequing", "testdata", "pages.table.txt")}
	pdf := statement.NewFile("january.pdf", []byte("%PDF-sample"), func(_ []byte, mode string) (string, error) { return text[mode], nil })
	sample := read("rbcqbo", "testdata", "sample.qbo")
	qbo := statement.NewFile("download.qbo", []byte(sample), nil)
	// Its first day is the day after the PDF's last.
	later := statement.NewFile("later.qbo", []byte(strings.NewReplacer("<DTSTART>20240101", "<DTSTART>20240113", "20240105", "20240113").Replace(sample)), nil)
	refused := func(name, format string) string {
		return fmt.Sprintf("its dates overlap %q, which is another format (%s). Adding both would count the same transactions twice. "+
			"Remove that file first, or leave this one out.", name, format)
	}
	for _, tc := range []struct {
		name          string
		first, second statement.File
		want          string
	}{
		{"QBO then PDF", qbo, pdf, refused("download.qbo", "RBC chequing QBO")},
		{"PDF then QBO", pdf, qbo, refused("january.pdf", "RBC chequing PDF")},
		{"QBO then PDF, no shared day", later, pdf, ""},
		{"PDF then QBO, no shared day", pdf, later, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			led := openLedger(t, ledger.Account{ID: "rbc-chequing", Institution: "RBC", Kind: statement.Chequing,
				Formats: []string{"rbc-chequing-qbo", "rbc-chequing-pdf"}, Currency: "CAD", Wallet: "RBC chequing", Match: "5551234"})
			mustCommit(t, led, Prepare(reg, led, tc.first))
			p := Prepare(reg, led, tc.second)
			if len(p.Statements) != 1 || p.Statements[0].AccountID != "rbc-chequing" || p.Statements[0].Refused != tc.want {
				t.Fatalf("preview = %+v, want Refused %q", p, tc.want)
			}
			p.Statements[0].Refused = "" // Commit must not trust it
			if _, err := Commit(reg, led, p, now); (err == nil) != (tc.want == "") || err != nil && !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Commit = %v, want the refusal %q", err, tc.want)
			}
		})
	}
}
