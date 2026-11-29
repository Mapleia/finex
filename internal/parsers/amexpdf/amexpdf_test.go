package amexpdf

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"finex/internal/money"
	"finex/internal/pdftext"
	"finex/internal/statement"
)

func date(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// fixture builds a PDF-looking File whose -raw text is testdata/<stem>.txt
// and whose -table text is testdata/<stem>.table.txt. Every mode asked for is
// appended to *modes when modes is not nil.
func fixture(t *testing.T, stem string, modes *[]string) statement.File {
	t.Helper()
	return statement.NewFile(stem+".pdf", []byte("%PDF-1.4 synthetic"), func(_ []byte, mode string) (string, error) {
		if modes != nil {
			*modes = append(*modes, mode)
		}
		var name string
		switch mode {
		case "-raw":
			name = stem + ".txt"
		case "-table":
			name = stem + ".table.txt"
		default:
			return "", errors.New("unexpected mode " + mode)
		}
		b, err := os.ReadFile(filepath.Join("testdata", name))
		return string(b), err
	})
}

// tableFile builds a PDF-looking File whose -table text is text.
func tableFile(text string) statement.File {
	return statement.NewFile("x.pdf", []byte("%PDF-1.4 synthetic"), func(_ []byte, mode string) (string, error) {
		if mode != "-table" {
			return "", errors.New("unexpected mode " + mode)
		}
		return text, nil
	})
}

func parseOne(t *testing.T, f statement.File) statement.Statement {
	t.Helper()
	sts, err := Parser().Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(sts) != 1 {
		t.Fatalf("got %d statements, want 1", len(sts))
	}
	return sts[0]
}

func sum(st statement.Statement) money.Minor {
	total := *st.Opening
	for _, tx := range st.Txns {
		total += tx.Amount
	}
	return total
}

func TestParserInfo(t *testing.T) {
	p := Parser()
	if p.ID != "amex-pdf" || p.Institution != "Amex" || p.Format != "PDF" || p.Proof != statement.ProofStatement {
		t.Fatalf("%+v", p)
	}
	if len(p.Kinds) != 1 || p.Kinds[0] != statement.Credit {
		t.Fatalf("kinds %v", p.Kinds)
	}
}

func TestParseMay(t *testing.T) {
	f := fixture(t, "may", nil)
	if c := Parser().Detect(f); c != statement.Content {
		t.Fatalf("detect %v, want Content", c)
	}
	st := parseOne(t, f)
	if st.Account != "99999" || st.IDMethod != "content" || st.Currency != "CAD" || st.Kind != statement.Credit {
		t.Fatalf("%+v", st)
	}
	if !st.From.Equal(date(2023, 4, 14)) || !st.To.Equal(date(2023, 5, 13)) {
		t.Fatalf("period %v..%v", st.From, st.To)
	}
	if st.Opening == nil || *st.Opening != 0 || st.Closing == nil || *st.Closing != -6128 {
		t.Fatalf("balances %v/%v, want 0/-6128", st.Opening, st.Closing)
	}
	want := []money.Minor{-450, -15678, 10000}
	descs := []string{"SAMPLE COFFEE", "SAMPLE US STORE SPRINGFIELD", "PAYMENT RECEIVED - THANK YOU"}
	if len(st.Txns) != len(want) {
		t.Fatalf("got %d txns, want %d", len(st.Txns), len(want))
	}
	for i, tx := range st.Txns {
		if tx.Amount != want[i] || tx.Description != descs[i] || tx.SourceID != "" {
			t.Errorf("txn %d = %+v", i, tx)
		}
	}
	t0, t1 := st.Txns[0], st.Txns[1]
	if !t0.Date.Equal(date(2023, 4, 20)) || !t0.Posted.Equal(date(2023, 4, 21)) {
		t.Errorf("txn 0 dates %v %v", t0.Date, t0.Posted)
	}
	if t0.ForeignAmount != 0 || t0.ForeignCurrency != "" || t0.Rate != "" {
		t.Errorf("domestic row has foreign fields: %+v", t0)
	}
	if t1.ForeignAmount != 11500 || t1.ForeignCurrency != "USD" || t1.Rate != "1.3633" {
		t.Errorf("foreign row: %+v", t1)
	}
	if t2 := st.Txns[2]; !t2.Date.Equal(date(2023, 5, 1)) || !t2.Posted.Equal(date(2023, 5, 1)) {
		t.Errorf("unpadded day: %v %v", t2.Date, t2.Posted)
	}
	if sum(st) != *st.Closing {
		t.Errorf("opening + rows = %d, closing %d", sum(st), *st.Closing)
	}
}

func TestMayChainsToJun(t *testing.T) {
	may := parseOne(t, fixture(t, "may", nil))
	jun := parseOne(t, fixture(t, "jun", nil))
	if *may.Closing != *jun.Opening || *jun.Opening != -6128 {
		t.Fatalf("may closing %d, jun opening %d", *may.Closing, *jun.Opening)
	}
	if len(jun.Txns) != 2 || sum(jun) != *jun.Closing || *jun.Closing != -1000 {
		t.Fatalf("jun: %d txns, opening + rows %d, closing %d", len(jun.Txns), sum(jun), *jun.Closing)
	}
}

func TestParseDecJan(t *testing.T) {
	st := parseOne(t, fixture(t, "decjan", nil))
	if !st.From.Equal(date(2023, 12, 14)) || !st.To.Equal(date(2024, 1, 13)) {
		t.Fatalf("period %v..%v", st.From, st.To)
	}
	if len(st.Txns) != 2 {
		t.Fatalf("got %d txns", len(st.Txns))
	}
	if !st.Txns[0].Date.Equal(date(2023, 12, 20)) || !st.Txns[0].Posted.Equal(date(2023, 12, 21)) {
		t.Errorf("Dec row %v", st.Txns[0].Date)
	}
	if !st.Txns[1].Date.Equal(date(2024, 1, 5)) {
		t.Errorf("Jan row %v", st.Txns[1].Date)
	}
}

func TestParseNoAccount(t *testing.T) {
	text := "American Express\nApr 14, 2023  May 13, 2023\nPrevious Balance $0.00\nNew Balance $0.00\n"
	st := parseOne(t, tableFile(text))
	if st.Account != "" || st.IDMethod != "" {
		t.Fatalf("account %q method %q, want both empty", st.Account, st.IDMethod)
	}
}

func TestParseRepeatedBalanceSpacing(t *testing.T) {
	text := "American Express\nApr 14, 2023  May 13, 2023\nPrevious Balance $0.00\nNew Balance $4.50\n" +
		"Previous Balance    $0.00\nNew Balance\t\t$4.50\nApr 20  Apr 21  SAMPLE COFFEE  4.50\n"
	st := parseOne(t, tableFile(text))
	if *st.Opening != 0 || *st.Closing != -450 {
		t.Fatalf("balances %d/%d", *st.Opening, *st.Closing)
	}
}

func TestParseForeignRefund(t *testing.T) {
	text := "American Express\nApr 14, 2023  May 13, 2023\nPrevious Balance $0.00\nNew Balance -$156.78\n" +
		"Apr 25  Apr 26  SAMPLE US STORE  -156.78\n  UNITED STATES DOLLAR -115.00 @ 1.3633\n"
	st := parseOne(t, tableFile(text))
	tx := st.Txns[0]
	if tx.Amount != 15678 || tx.ForeignAmount != 11500 || tx.ForeignCurrency != "USD" || tx.Rate != "1.3633" {
		t.Fatalf("refund: %+v", tx)
	}
}

func TestParseErrors(t *testing.T) {
	period := "Apr 14, 2023  May 13, 2023\n"
	prev := "Previous Balance $0.00\n"
	next := "New Balance $4.50\n"
	head := "American Express\nXXXX XXXXX1 99999\n"
	for name, text := range map[string]string{
		"no Previous Balance": head + period + next,
		"no New Balance":      head + period + prev,
		"no period":           head + prev + next,
		"comma decimal":       head + period + prev + next + "Apr 20  Apr 21  SAMPLE COFFEE  4,50\n",
		"no amount":           head + period + prev + next + "Apr 20  Apr 21  SAMPLE COFFEE\n",
		"bad day":             head + period + prev + next + "Apr 31  Apr 21  SAMPLE COFFEE  4.50\n",
		"two balances":        head + period + prev + "Previous Balance $1.00\n" + next,
		"two accounts":        head + "XXXX XXXXX1 88888\n" + period + prev + next,
		"two periods":         head + period + "Apr 15, 2023  May 14, 2023\n" + prev + next,
		"period with to":      head + "Apr 14, 2023 to May 13, 2023\n" + prev + next,
		"unknown currency":    head + period + prev + next + "Apr 20  Apr 21  SAMPLE COFFEE  4.50\n  SAMPLE DOLLAR 1.00 @ 1.0\n",
	} {
		if _, err := Parser().Parse(tableFile(text)); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestDetect(t *testing.T) {
	var modes []string
	if c := Parser().Detect(fixture(t, "may", &modes)); c != statement.Content {
		t.Errorf("may: %v, want Content", c)
	}
	if len(modes) != 1 || modes[0] != "-table" {
		t.Errorf("Text modes %v, want only -table", modes)
	}

	rbc := "RBC Visa\nSTATEMENT FROM APR 07 TO MAY 06, 2021\nPREVIOUS ACCOUNT BALANCE $0.00\nNEW BALANCE $0.00\n"
	if c := Parser().Detect(tableFile(rbc)); c != statement.None {
		t.Errorf("RBC Visa text: %v, want None", c)
	}
	if c := Parser().Detect(tableFile("American Express\nPrevious Balance $0.00\n")); c != statement.None {
		t.Errorf("no New Balance: %v, want None", c)
	}

	called := false
	csv := statement.NewFile("2023-05-13.pdf", []byte("Date,Amount\n"), func([]byte, string) (string, error) {
		called = true
		return "American Express\nPrevious Balance $0.00\nNew Balance $0.00\n", nil
	})
	if c := Parser().Detect(csv); c != statement.None || called {
		t.Errorf("non-PDF data: %v, Text called %v; want None, false", c, called)
	}
}

// TestRealStatements checks every real statement in
// FINEX_PRIVATE_SAMPLES/amexpdf. It reports file names only, never values.
func TestRealStatements(t *testing.T) {
	dir := os.Getenv("FINEX_PRIVATE_SAMPLES")
	if dir == "" {
		t.Skip("FINEX_PRIVATE_SAMPLES not set")
	}
	paths, _ := filepath.Glob(filepath.Join(dir, "amexpdf", "*.pdf"))
	if len(paths) == 0 {
		t.Skip("no amexpdf samples")
	}
	exe, err := pdftext.Find(os.Getenv, "")
	if err != nil {
		t.Skip(err)
	}

	type parsed struct {
		name string
		st   statement.Statement
	}
	var all []parsed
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
			if len(st.Txns) == 0 || sum(st) != *st.Closing {
				t.Errorf("%s: does not reconcile", name)
			}
			all = append(all, parsed{name, st})
		}
	}

	sort.Slice(all, func(i, j int) bool { return all[i].st.From.Before(all[j].st.From) })
	if len(all) > 0 && *all[0].st.Opening != 0 {
		t.Errorf("%s: oldest statement does not open at 0", all[0].name)
	}
	for i := 1; i < len(all); i++ {
		if *all[i-1].st.Closing != *all[i].st.Opening {
			t.Errorf("%s does not chain to %s", all[i-1].name, all[i].name)
		}
	}
	if !t.Failed() {
		t.Logf("%d statements reconciled and chained", len(all))
	}
}
