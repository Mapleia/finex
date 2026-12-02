package amexpdf

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"finex/internal/money"
	"finex/internal/parsers/parsertest"
	"finex/internal/statement"
)

// fixture builds a PDF-looking File whose -raw text is testdata/<stem>.txt
// and whose -table text is testdata/<stem>.table.txt. Every mode asked for is
// appended to *modes when modes is not nil.
func fixture(t *testing.T, stem string, modes *[]string) statement.File {
	t.Helper()
	return parsertest.PDFWith(stem+".pdf", func(mode string) (string, error) {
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
	return parsertest.PDF("x.pdf", map[string]string{"-table": text})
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
	st := parsertest.ParseOne(t, Parser(), f)
	if st.Account != "99999" || st.IDMethod != "content" || st.Currency != "CAD" || st.Kind != statement.Credit {
		t.Fatalf("%+v", st)
	}
	if !st.From.Equal(parsertest.Date(2023, 4, 14)) || !st.To.Equal(parsertest.Date(2023, 5, 13)) {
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
	if !t0.Date.Equal(parsertest.Date(2023, 4, 20)) || !t0.Posted.Equal(parsertest.Date(2023, 4, 21)) {
		t.Errorf("txn 0 dates %v %v", t0.Date, t0.Posted)
	}
	if t0.ForeignAmount != 0 || t0.ForeignCurrency != "" || t0.Rate != "" {
		t.Errorf("domestic row has foreign fields: %+v", t0)
	}
	if t1.ForeignAmount != 11500 || t1.ForeignCurrency != "USD" || t1.Rate != "1.3633" {
		t.Errorf("foreign row: %+v", t1)
	}
	if t2 := st.Txns[2]; !t2.Date.Equal(parsertest.Date(2023, 5, 1)) || !t2.Posted.Equal(parsertest.Date(2023, 5, 1)) {
		t.Errorf("unpadded day: %v %v", t2.Date, t2.Posted)
	}
	if parsertest.ClosingFromRows(st) != *st.Closing {
		t.Errorf("opening + rows = %d, closing %d", parsertest.ClosingFromRows(st), *st.Closing)
	}
}

func TestMayChainsToJun(t *testing.T) {
	may := parsertest.ParseOne(t, Parser(), fixture(t, "may", nil))
	jun := parsertest.ParseOne(t, Parser(), fixture(t, "jun", nil))
	if *may.Closing != *jun.Opening || *jun.Opening != -6128 {
		t.Fatalf("may closing %d, jun opening %d", *may.Closing, *jun.Opening)
	}
	if len(jun.Txns) != 2 || parsertest.ClosingFromRows(jun) != *jun.Closing || *jun.Closing != -1000 {
		t.Fatalf("jun: %d txns, opening + rows %d, closing %d", len(jun.Txns), parsertest.ClosingFromRows(jun), *jun.Closing)
	}
}

func TestParseDecJan(t *testing.T) {
	st := parsertest.ParseOne(t, Parser(), fixture(t, "decjan", nil))
	if !st.From.Equal(parsertest.Date(2023, 12, 14)) || !st.To.Equal(parsertest.Date(2024, 1, 13)) {
		t.Fatalf("period %v..%v", st.From, st.To)
	}
	if len(st.Txns) != 2 {
		t.Fatalf("got %d txns", len(st.Txns))
	}
	if !st.Txns[0].Date.Equal(parsertest.Date(2023, 12, 20)) || !st.Txns[0].Posted.Equal(parsertest.Date(2023, 12, 21)) {
		t.Errorf("Dec row %v", st.Txns[0].Date)
	}
	if !st.Txns[1].Date.Equal(parsertest.Date(2024, 1, 5)) {
		t.Errorf("Jan row %v", st.Txns[1].Date)
	}
}

func TestParseNoAccount(t *testing.T) {
	text := "American Express\nApr 14, 2023  May 13, 2023\nPrevious Balance $0.00\nNew Balance $0.00\n"
	st := parsertest.ParseOne(t, Parser(), tableFile(text))
	if st.Account != "" || st.IDMethod != "" {
		t.Fatalf("account %q method %q, want both empty", st.Account, st.IDMethod)
	}
}

func TestParseRepeatedBalanceSpacing(t *testing.T) {
	text := "American Express\nApr 14, 2023  May 13, 2023\nPrevious Balance $0.00\nNew Balance $4.50\n" +
		"Previous Balance    $0.00\nNew Balance\t\t$4.50\nApr 20  Apr 21  SAMPLE COFFEE  4.50\n"
	st := parsertest.ParseOne(t, Parser(), tableFile(text))
	if *st.Opening != 0 || *st.Closing != -450 {
		t.Fatalf("balances %d/%d", *st.Opening, *st.Closing)
	}
}

// TestParseWideSpacing reads rows whose month and day are padded apart (pdftotext
// -table does this on some pages) and a foreign line with two spaces before
// its amount.
func TestParseWideSpacing(t *testing.T) {
	text := "American Express\nApr 14, 2023  May 13, 2023\nPrevious Balance $0.00\nNew Balance $19.00\n" +
		"Apr   25      Apr   26  SAMPLE STORE   14.10\n  MALAYSIAN RINGGIT  45.50 @ 0.3100\n" +
		"Apr   27      Apr 28    SAMPLE CAFE      4.90\n"
	st := parsertest.ParseOne(t, Parser(), tableFile(text))
	if len(st.Txns) != 2 || st.Txns[0].ForeignCurrency != "MYR" || st.Txns[0].ForeignAmount != 4550 || st.Txns[1].Amount != -490 {
		t.Fatalf("txns: %+v", st.Txns)
	}
}

func TestParseForeignRefund(t *testing.T) {
	text := "American Express\nApr 14, 2023  May 13, 2023\nPrevious Balance $0.00\nNew Balance -$156.78\n" +
		"Apr 25  Apr 26  SAMPLE US STORE  -156.78\n  UNITED STATES DOLLAR -115.00 @ 1.3633\n"
	st := parsertest.ParseOne(t, Parser(), tableFile(text))
	tx := st.Txns[0]
	if tx.Amount != 15678 || tx.ForeignAmount != 11500 || tx.ForeignCurrency != "USD" || tx.Rate != "1.3633" {
		t.Fatalf("refund: %+v", tx)
	}
}

// TestParseForeignCurrencies reads a foreign line per currency name, with the
// decimals money gives that currency (yen has none).
func TestParseForeignCurrencies(t *testing.T) {
	for _, c := range []struct {
		line, code string
		amount     money.Minor
		rate       string
	}{
		{"JAPANESE YEN 1,234 @ 0.0093", "JPY", 1234, "0.0093"},
		{"MALAYSIAN RINGGIT 45.50 @ 0.3100", "MYR", 4550, "0.3100"},
	} {
		t.Run(c.code, func(t *testing.T) {
			text := "American Express\nApr 14, 2023  May 13, 2023\nPrevious Balance $0.00\nNew Balance $14.10\n" +
				"Apr 25  Apr 26  SAMPLE STORE  14.10\n  " + c.line + "\n"
			tx := parsertest.ParseOne(t, Parser(), tableFile(text)).Txns[0]
			if tx.ForeignCurrency != c.code || tx.ForeignAmount != c.amount || tx.Rate != c.rate {
				t.Errorf("%+v", tx)
			}
		})
	}
}

// TestCurrencyNamesCoverMoney keeps currencyNames and money's currencies in
// step: each supported currency has a name, and each name maps to one.
func TestCurrencyNamesCoverMoney(t *testing.T) {
	named := map[string]bool{}
	for name, code := range currencyNames {
		named[code] = true
		if _, err := money.DecimalsOf(code); err != nil {
			t.Errorf("name %q: %v", name, err)
		}
	}
	for _, code := range money.Currencies() {
		if !named[code] {
			t.Errorf("no currency name maps to %s", code)
		}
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
	var all []parsertest.Named
	for _, s := range parsertest.Samples(t, "amexpdf", "*.pdf", true) {
		for _, st := range parsertest.MustParse(t, Parser(), s) {
			if len(st.Txns) == 0 || parsertest.ClosingFromRows(st) != *st.Closing {
				t.Errorf("%s: does not reconcile", s.Name)
			}
			all = append(all, parsertest.Named{Name: s.Name, Statement: st})
		}
	}

	// The sample folder may skip months; only runs of back-to-back statements chain.
	sort.Slice(all, func(i, j int) bool { return all[i].Statement.From.Before(all[j].Statement.From) })
	start := 0
	for i := 1; i <= len(all); i++ {
		if i == len(all) || all[i].Statement.From.After(all[i-1].Statement.To.AddDate(0, 0, 1)) {
			parsertest.Chain(t, all[start:i])
			start = i
		}
	}
	if len(all) > 0 && *all[0].Statement.Opening != 0 {
		t.Errorf("%s: oldest statement does not open at 0", all[0].Name)
	}
	if !t.Failed() {
		t.Logf("%d statements reconciled and chained", len(all))
	}
}
