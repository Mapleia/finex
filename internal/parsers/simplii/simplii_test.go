package simplii

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"finex/internal/money"
	"finex/internal/pdftext"
	"finex/internal/statement"
)

func date(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// pdfFile builds a PDF File whose -raw text is text. Any other mode fails.
// calls counts the extractions.
func pdfFile(text string, calls *int) statement.File {
	return statement.NewFile("onlineStatement-1.pdf", []byte("%PDF-1.4 synthetic"), func(_ []byte, mode string) (string, error) {
		*calls++
		if mode != "-raw" {
			return "", errors.New("unexpected mode " + mode)
		}
		return text, nil
	})
}

func fixture(t *testing.T, stem string) statement.File {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", stem+".txt"))
	if err != nil {
		t.Fatal(err)
	}
	var calls int
	return pdfFile(string(b), &calls)
}

func parseFixture(t *testing.T, stem string) statement.Statement {
	t.Helper()
	sts, err := Parser().Parse(fixture(t, stem))
	if err != nil {
		t.Fatal(err)
	}
	if len(sts) != 1 {
		t.Fatalf("got %d statements, want 1", len(sts))
	}
	return sts[0]
}

func amounts(st statement.Statement) []money.Minor {
	var out []money.Minor
	for _, tx := range st.Txns {
		out = append(out, tx.Amount)
	}
	return out
}

func balances(t *testing.T, st statement.Statement) []money.Minor {
	t.Helper()
	var out []money.Minor
	for i, tx := range st.Txns {
		if tx.Balance == nil {
			t.Fatalf("txn %d has no balance", i)
		}
		out = append(out, *tx.Balance)
	}
	return out
}

func TestParserInfo(t *testing.T) {
	p := Parser()
	if p.ID != "simplii-bank-pdf" || p.Institution != "Simplii" || p.Format != "PDF" || p.Proof != statement.ProofRunning {
		t.Fatalf("%+v", p)
	}
	if !slices.Equal(p.Kinds, []statement.Kind{statement.Chequing, statement.Savings}) {
		t.Fatalf("kinds %v", p.Kinds)
	}
}

func TestParseChequing(t *testing.T) {
	if c := Parser().Detect(fixture(t, "chequing")); c != statement.Content {
		t.Fatalf("detect %v, want Content", c)
	}
	st := parseFixture(t, "chequing")
	if st.Account != "555123456" || st.IDMethod != "content" || st.Kind != statement.Chequing || st.Currency != "CAD" {
		t.Fatalf("%+v", st)
	}
	if !st.From.Equal(date(2024, 1, 1)) || !st.To.Equal(date(2024, 1, 31)) {
		t.Fatalf("period %v..%v", st.From, st.To)
	}
	if st.Opening == nil || *st.Opening != 50000 || st.Closing == nil || *st.Closing != 166975 {
		t.Fatalf("opening/closing %v/%v", st.Opening, st.Closing)
	}
	if got := amounts(st); !slices.Equal(got, []money.Minor{125000, -8025}) {
		t.Fatalf("amounts %v", got)
	}
	if got := balances(t, st); !slices.Equal(got, []money.Minor{175000, 166975}) {
		t.Fatalf("balances %v", got)
	}
	if !st.Txns[1].Date.Equal(date(2024, 1, 10)) || !st.Txns[1].Posted.Equal(date(2024, 1, 10)) {
		t.Fatalf("dates %v %v", st.Txns[1].Date, st.Txns[1].Posted)
	}
	if st.Txns[0].Description != "SAMPLE PAYROLL" || st.Txns[1].Description != "SAMPLE HYDRO" {
		t.Fatalf("descriptions %q %q", st.Txns[0].Description, st.Txns[1].Description)
	}
	for i, tx := range st.Txns {
		if tx.SourceID != "" {
			t.Errorf("txn %d SourceID %q, want none", i, tx.SourceID)
		}
	}
}

func TestParseSavings(t *testing.T) {
	st := parseFixture(t, "savings")
	if st.Kind != statement.Savings {
		t.Fatalf("kind %v", st.Kind)
	}
	if got := amounts(st); !slices.Equal(got, []money.Minor{125000, 104}) {
		t.Fatalf("amounts %v", got)
	}
	if *st.Opening != 0 || *st.Closing != 125104 {
		t.Fatalf("opening/closing %d/%d", *st.Opening, *st.Closing)
	}
}

func TestParseOrderResolvedByNextRow(t *testing.T) {
	st := parseFixture(t, "order")
	if got := amounts(st); !slices.Equal(got, []money.Minor{-10000, 5000}) {
		t.Fatalf("amounts %v", got)
	}
	if got := balances(t, st); !slices.Equal(got, []money.Minor{20000, 25000}) {
		t.Fatalf("balances %v", got)
	}
}

func parseError(t *testing.T, f statement.File, want string) {
	t.Helper()
	_, err := Parser().Parse(f)
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("err = %v, want one containing %q", err, want)
	}
}

func TestParseTwoReadingsIsError(t *testing.T) {
	parseError(t, fixture(t, "tworeadings"), "more than one way")
}

func TestParseBalanceGapIsError(t *testing.T) {
	parseError(t, fixture(t, "gap"), "don't follow")
}

func TestParseIgnoresPageHeaders(t *testing.T) {
	want := parseFixture(t, "chequing")
	got := parseFixture(t, "pages")
	if len(got.Txns) != len(want.Txns) {
		t.Fatalf("got %d txns, want %d", len(got.Txns), len(want.Txns))
	}
	for i := range want.Txns {
		w, g := want.Txns[i], got.Txns[i]
		if g.Amount != w.Amount || *g.Balance != *w.Balance || g.Description != w.Description || !g.Date.Equal(w.Date) {
			t.Errorf("txn %d = %+v, want %+v", i, g, w)
		}
	}
}

func TestParseUnknownFirstLine(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "chequing.txt"))
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(b), "your no fee chequing account", "your other account", 1)
	var calls int
	parseError(t, pdfFile(text, &calls), "first line")
}

func TestParseErrors(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "chequing.txt"))
	if err != nil {
		t.Fatal(err)
	}
	good := string(b)
	for name, c := range map[string]struct{ old, new, want string }{
		"no period":       {"statement period:", "period:", "statement period"},
		"no account":      {"account number: 555123456", "account number:", "account number"},
		"split account":   {"account number: 555123456", "account number: 12 345678", "account number"},
		"no opening":      {"BALANCE FORWARD 500.00", "BALANCE FORWARD", "BALANCE FORWARD"},
		"no closing":      {"closing balance 1,669.75", "closing balance", "closing balance"},
		"one token":       {"1,250.00\n1,750.00", "1,750.00", "2 money"},
		"three tokens":    {"1,250.00\n1,750.00", "1,250.00\n1,750.00\n9.99", "2 money"},
		"wrong closing":   {"closing balance 1,669.75", "closing balance 1,669.76", "don't follow"},
		"bad row date":    {"Jan 10 Jan 10", "Foo 10 Jan 10", "date"},
		"negative token":  {"80.25 1,669.75", "80.25 -1,669.75", "2 money"},
		"row before open": {"BALANCE FORWARD 500.00\nJan 05 Jan 05 SAMPLE PAYROLL\n", "Jan 05 Jan 05 SAMPLE PAYROLL\nBALANCE FORWARD 500.00\n", "before BALANCE FORWARD"},
	} {
		if !strings.Contains(good, c.old) {
			t.Fatalf("%s: fixture lacks %q", name, c.old)
		}
		var calls int
		f := pdfFile(strings.Replace(good, c.old, c.new, 1), &calls)
		if _, err := Parser().Parse(f); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want one containing %q", name, err, c.want)
		}
	}
}

func TestDetect(t *testing.T) {
	p := Parser()
	for _, stem := range []string{"chequing", "savings"} {
		if c := p.Detect(fixture(t, stem)); c != statement.Content {
			t.Errorf("%s: detect %v, want Content", stem, c)
		}
	}
	var calls int
	visa := "Simplii Financial Visa\n4500 XXXX XXXX 1234\nJanuary 6 to February 5, 2024\nPrevious balance $0.00\n"
	if c := p.Detect(pdfFile(visa, &calls)); c != statement.None {
		t.Errorf("visa-like: detect %v, want None", c)
	}
	calls = 0
	csv := statement.NewFile("x.csv", []byte("Date,Amount\n"), func([]byte, string) (string, error) {
		calls++
		return "your no fee chequing account\n", nil
	})
	if c := p.Detect(csv); c != statement.None || calls != 0 {
		t.Errorf("non-PDF: detect %v with %d extractions, want None and 0", c, calls)
	}
}

// TestRealStatements checks every real statement in
// FINEX_PRIVATE_SAMPLES/simplii. It reports file names only, never values.
func TestRealStatements(t *testing.T) {
	dir := os.Getenv("FINEX_PRIVATE_SAMPLES")
	if dir == "" {
		t.Skip("FINEX_PRIVATE_SAMPLES not set")
	}
	paths, _ := filepath.Glob(filepath.Join(dir, "simplii", "*.pdf"))
	if len(paths) == 0 {
		t.Skip("no simplii samples")
	}
	exe, err := pdftext.Find(os.Getenv, "")
	if err != nil {
		t.Skip(err)
	}
	for _, path := range paths {
		name := filepath.Base(path)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		f := statement.NewFile(name, data, pdftext.Extract(exe))
		if c := Parser().Detect(f); c != statement.Content {
			t.Errorf("%s: detect %v, want Content", name, c)
		}
		sts, err := Parser().Parse(f)
		if err != nil || len(sts) == 0 {
			t.Errorf("%s: parse failed", name) // the error text may quote statement lines
			continue
		}
		for _, st := range sts {
			if !chains(st) {
				t.Errorf("%s: does not reconcile", name)
			}
		}
		t.Logf("%s: ok", name)
	}
}

// chains reports whether every row's balance follows from the opening and the
// last one (or the opening, for no rows) equals the closing.
func chains(st statement.Statement) bool {
	if st.Opening == nil || st.Closing == nil {
		return false
	}
	bal := *st.Opening
	for _, tx := range st.Txns {
		bal += tx.Amount
		if tx.Balance == nil || *tx.Balance != bal {
			return false
		}
	}
	return bal == *st.Closing
}

// A row dated on the last day whose effective date falls after the period
// keeps its date and leaves Posted empty, so the row counts in this period.
func TestParseEffectiveDateAfterPeriod(t *testing.T) {
	text := "your no fee chequing account\n" +
		"statement period: January 1, 2024 - January 31, 2024\n" +
		"account number: 0000000\n" +
		"Jan 01 BALANCE FORWARD 100.00\n" +
		"Jan 30 Jan 31 SAMPLE DEPOSIT 10.00 110.00\n" +
		"Jan 31 Feb 01 SAMPLE PURCHASE 5.00 105.00\n" +
		"closing balance 105.00\n"
	var calls int
	sts, err := Parser().Parse(pdfFile(text, &calls))
	if err != nil {
		t.Fatal(err)
	}
	txns := sts[0].Txns
	if len(txns) != 2 {
		t.Fatalf("got %d txns, want 2", len(txns))
	}
	if !txns[0].Posted.Equal(date(2024, 1, 31)) {
		t.Errorf("in-period row Posted = %v, want 2024-01-31", txns[0].Posted)
	}
	if !txns[1].Date.Equal(date(2024, 1, 31)) || !txns[1].Posted.IsZero() {
		t.Errorf("last row Date %v Posted %v, want 2024-01-31 and zero", txns[1].Date, txns[1].Posted)
	}
}
