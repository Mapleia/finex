package wscash

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"finex/internal/money"
	"finex/internal/parsers/parsertest"
	"finex/internal/statement"
)

const janName = "Chequing-monthly-statement-WK0000TEST1CAD-2024-01-v_0.pdf"

// fixture builds a PDF File whose -raw text is testdata/<stem>.txt and whose
// -table text is testdata/<stem>.table.txt. Other modes fail.
func fixture(name, stem string) statement.File {
	return parsertest.PDFWith(name, func(mode string) (string, error) {
		suffix := map[string]string{"-raw": ".txt", "-table": ".table.txt"}[mode]
		if suffix == "" {
			return "", errors.New("unexpected mode " + mode)
		}
		b, err := os.ReadFile(filepath.Join("testdata", stem+suffix))
		return string(b), err
	})
}

// textFile builds a PDF File whose -raw text is text.
func textFile(name, text string) statement.File {
	return parsertest.PDF(name, map[string]string{"-raw": text})
}

func TestParserInfo(t *testing.T) {
	p := Parser()
	if p.ID != "wealthsimple-cash-pdf" || p.Institution != "Wealthsimple" || p.Format != "PDF" || p.Proof != statement.ProofRunning {
		t.Fatalf("%+v", p)
	}
	if len(p.Kinds) != 1 || p.Kinds[0] != statement.Chequing {
		t.Fatalf("kinds %v", p.Kinds)
	}
}

func TestParseJan(t *testing.T) {
	f := fixture(janName, "jan")
	if c := Parser().Detect(f); c != statement.Content {
		t.Fatalf("detect %v, want Content", c)
	}
	st := parsertest.ParseOne(t, Parser(), f)
	if st.Account != "WK0000TEST1" || st.IDMethod != "filename" || st.Kind != statement.Chequing || st.Currency != "CAD" {
		t.Fatalf("%+v", st)
	}
	if !st.From.Equal(parsertest.Date(2024, 1, 1)) || !st.To.Equal(parsertest.Date(2024, 1, 31)) {
		t.Fatalf("period %v - %v", st.From, st.To)
	}
	if st.Opening == nil || st.Closing == nil || *st.Opening != 10000 || *st.Closing != 13000 {
		t.Fatalf("opening %v closing %v", st.Opening, st.Closing)
	}
	wantAmounts := []money.Minor{5000, -2000}
	wantBalances := []money.Minor{15000, 13000}
	wantDates := []time.Time{parsertest.Date(2024, 1, 3), parsertest.Date(2024, 1, 10)}
	// The ® is dropped; the en dash before the second amount is its minus sign.
	wantDescs := []string{"Interac e-Transfer from SAMPLE PERSON", "Sample transfer to account ∙∙∙∙12 (executed at 2024-01-10)"}
	if len(st.Txns) != len(wantAmounts) {
		t.Fatalf("got %d rows, want %d", len(st.Txns), len(wantAmounts))
	}
	for i, tx := range st.Txns {
		if tx.Amount != wantAmounts[i] || tx.Balance == nil || *tx.Balance != wantBalances[i] {
			t.Errorf("row %d: amount %d balance %v", i, tx.Amount, tx.Balance)
		}
		if !tx.Date.Equal(wantDates[i]) || tx.Description != wantDescs[i] || tx.SourceID != "" {
			t.Errorf("row %d: %+v", i, tx)
		}
	}
}

func TestPeriodAcrossYearEnd(t *testing.T) {
	st := parsertest.ParseOne(t, Parser(), fixture("x.pdf", "decjan"))
	if !st.From.Equal(parsertest.Date(2023, 12, 15)) || !st.To.Equal(parsertest.Date(2024, 1, 14)) {
		t.Fatalf("period %v - %v", st.From, st.To)
	}
	if len(st.Txns) != 1 || !st.Txns[0].Date.Equal(parsertest.Date(2023, 12, 20)) {
		t.Fatalf("%+v", st.Txns)
	}
	if d := st.Txns[0].Description; d != "Sample deposit" {
		t.Errorf("description %q: U+FFFD must be dropped", d)
	}
}

// A row split by a page break keeps the page footer and the next page's
// header out of its description.
func TestRowAcrossPageBreak(t *testing.T) {
	text := "Wealthsimple Cash monthly statement\n" +
		"Jan 1 - Jan 31, 2024\n" +
		"JAN 1 BALANCE\n$100.00\n" +
		"JAN 31 BALANCE\n$80.00\n" +
		"2024-01-10 Sample transfer to\n" +
		"Wealthsimple Payments Inc., 1 Sample St, Sampletown\n" +
		"Page 1 of 2\n" +
		"Wealthsimple Cash monthly statement\n" +
		"Jan 1 - Jan 31, 2024\n" +
		"account 12\n" +
		"-$20.00 $80.00\n"
	st := parsertest.ParseOne(t, Parser(), textFile("x.pdf", text))
	if len(st.Txns) != 1 || st.Txns[0].Description != "Sample transfer to account 12" {
		t.Fatalf("%+v", st.Txns)
	}
}

func TestNoFilenameLeavesAccountEmpty(t *testing.T) {
	f := fixture("statement.pdf", "jan")
	if c := Parser().Detect(f); c != statement.Content {
		t.Errorf("detect %v, want Content", c)
	}
	st := parsertest.ParseOne(t, Parser(), f)
	if st.Account != "" || st.IDMethod != "" {
		t.Fatalf("account %q method %q", st.Account, st.IDMethod)
	}
}

func TestParseErrors(t *testing.T) {
	head := "Wealthsimple Cash monthly statement\nJan 1 - Jan 31, 2024\n"
	open, closing := "JAN 1 BALANCE\n$100.00\n", "JAN 31 BALANCE\n$100.00\n"
	for name, c := range map[string]struct{ text, reason string }{
		"BALANCE amount on the same line": {head + "JAN 1 BALANCE $100.00\nJAN 31 BALANCE $100.00\n", "opening and a closing BALANCE"},
		"BALANCE with no amount":          {head + "JAN 1 BALANCE\nActivity\n" + closing, "BALANCE line not followed by an amount"},
		"BALANCE at end of text":          {head + open + "JAN 31 BALANCE\n", "BALANCE line not followed by an amount"},
		"no BALANCE lines":                {head + "2024-01-03 Sample deposit $5.00 $105.00\n", "opening and a closing BALANCE"},
		"one BALANCE line":                {head + open, "opening and a closing BALANCE"},
		"no period":                       {"Wealthsimple Cash monthly statement\n" + open + closing, "no statement period"},
		"row never given amount":          {head + open + "2024-01-03 Sample deposit\n" + closing, "has no amount and balance"},
		"row at end of text":              {head + open + closing + "2024-01-03 Sample deposit\n", "has no amount and balance"},
		"row inside a row":                {head + open + "2024-01-03 Sample deposit\n2024-01-04 Other deposit $5.00 $105.00\n" + closing, "has no amount and balance"},
		"bad row date":                    {head + open + "2024-13-03 Sample deposit $5.00 $105.00\n" + closing, "bad row date"},
		"row with no description":         {head + open + "2024-01-03 � $5.00 $105.00\n" + closing, "has no description"},
		"bad period month":                {"Wealthsimple Cash monthly statement\nJan 1 - Foo 31, 2024\n" + open + closing, "bad date"},
	} {
		_, err := Parser().Parse(textFile("x.pdf", c.text))
		if err == nil || !strings.Contains(err.Error(), c.reason) {
			t.Errorf("%s: err = %v, want one containing %q", name, err, c.reason)
		}
	}
}

func TestNonCADFileNameIsError(t *testing.T) {
	_, err := Parser().Parse(fixture("Chequing-monthly-statement-WK0000TEST1USD-2024-01-v_0.pdf", "jan"))
	if err == nil || !strings.Contains(err.Error(), "currency USD") {
		t.Fatalf("err = %v, want one containing %q", err, "currency USD")
	}
}

func TestDetect(t *testing.T) {
	p := Parser()
	if c := p.Detect(fixture("whatever.pdf", "jan")); c != statement.Content {
		t.Errorf("title: %v, want Content", c)
	}
	if c := p.Detect(textFile(janName, "some other bank's statement")); c != statement.Name {
		t.Errorf("file name only: %v, want Name", c)
	}
	if c := p.Detect(textFile("statement.pdf", "some other bank's statement")); c != statement.None {
		t.Errorf("unrelated: %v, want None", c)
	}
	calls := 0
	csv := statement.NewFile(janName, []byte("Date,Amount\n"), func([]byte, string) (string, error) {
		calls++
		return "Wealthsimple Cash monthly statement", nil
	})
	if c := p.Detect(csv); c != statement.None || calls != 0 {
		t.Errorf("non-PDF data: %v after %d extractions, want None after 0", c, calls)
	}
}

// TestRealStatements checks every real statement in
// FINEX_PRIVATE_SAMPLES/wscash. It reports file names only, never values.
func TestRealStatements(t *testing.T) {
	samples := parsertest.Samples(t, "wscash", "*.pdf", true)
	rows := 0
	for _, s := range samples {
		for _, st := range parsertest.MustParse(t, Parser(), s) {
			running := *st.Opening
			ok := true
			for _, tx := range st.Txns {
				running += tx.Amount
				if tx.Balance == nil || *tx.Balance != running {
					ok = false
					break
				}
			}
			if !ok || running != *st.Closing {
				t.Errorf("%s: does not reconcile", s.Name)
			}
			rows += len(st.Txns)
		}
	}
	// A month may have no rows, but no rows across every sample means the
	// parser is missing them.
	if rows == 0 {
		t.Error("no rows read from any sample")
	}
	if !t.Failed() {
		t.Logf("%d statements reconciled", len(samples))
	}
}
