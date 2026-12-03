package wscash

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"finex/internal/money"
	"finex/internal/parsers/parsertest"
	"finex/internal/statement"
)

const janName = "Chequing-monthly-statement-WK0000TEST1CAD-2024-01-v_0.pdf"

// fixture builds a PDF File whose -table text is testdata/<stem>.table.txt.
// Other modes fail.
func fixture(name, stem string) statement.File {
	return parsertest.PDFWith(name, func(mode string) (string, error) {
		if mode != "-table" {
			return "", errors.New("unexpected mode " + mode)
		}
		b, err := os.ReadFile(filepath.Join("testdata", stem+".table.txt"))
		return string(b), err
	})
}

// textFile builds a PDF File whose -table text is text.
func textFile(name, text string) statement.File {
	return parsertest.PDF(name, map[string]string{"-table": text})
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

// The posted-date layout (from 2024-04) prints a second date column; it
// fills Posted.
func TestParsePostedDate(t *testing.T) {
	st := parsertest.ParseOne(t, Parser(), fixture("x.pdf", "apr"))
	if *st.Opening != 100000 || *st.Closing != 99000 || len(st.Txns) != 2 {
		t.Fatalf("opening %d closing %d rows %d", *st.Opening, *st.Closing, len(st.Txns))
	}
	tx := st.Txns[1]
	if !tx.Date.Equal(parsertest.Date(2024, 4, 12)) || !tx.Posted.Equal(parsertest.Date(2024, 4, 15)) {
		t.Errorf("date %v posted %v", tx.Date, tx.Posted)
	}
	if tx.Amount != -1200 || *tx.Balance != 99000 || tx.Description != "Pre-authorized Debit to SAMPLE CO" {
		t.Errorf("%+v", tx)
	}
}

// The Chequing layout (from 2025-04) renames the title and prints the
// balances under their labels with no other text. Rows continue past a page
// break, and a description wraps onto two more lines.
func TestParseChequing(t *testing.T) {
	f := fixture("x.pdf", "chequing")
	if c := Parser().Detect(f); c != statement.Content {
		t.Fatalf("detect %v, want Content", c)
	}
	st := parsertest.ParseOne(t, Parser(), f)
	if *st.Opening != 50000 || *st.Closing != 42500 {
		t.Fatalf("opening %d closing %d", *st.Opening, *st.Closing)
	}
	wantDescs := []string{"Interest earned", "Interac e-Transfer Out", "Direct deposit from SAMPLE EMPLOYER",
		"Online bill payment for SAMPLE CARD SERVICES, account ∙∙∙∙9999 (executed at 2025-11-21)"}
	if len(st.Txns) != len(wantDescs) {
		t.Fatalf("got %d rows, want %d", len(st.Txns), len(wantDescs))
	}
	for i, tx := range st.Txns {
		if tx.Description != wantDescs[i] {
			t.Errorf("row %d: description %q", i, tx.Description)
		}
	}
	if parsertest.ClosingFromRows(st) != *st.Closing {
		t.Error("rows do not reconcile")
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
	head := "Wealthsimple   Cash monthly statement\n   Jan 1 - Jan 31, 2024\n"
	labels := "   Your January summary   JAN 1 BALANCE  JAN 31 BALANCE\n"
	bal := labels + "\n   $100.00   $100.00\n"
	for name, c := range map[string]struct{ text, reason string }{
		"no BALANCE labels":          {head + "2024-01-03   Sample deposit   $5.00   $105.00\n", "no opening and closing BALANCE"},
		"one BALANCE label":          {head + "   JAN 1 BALANCE\n   $100.00\n", "no opening and closing BALANCE"},
		"labels with no amounts":     {head + labels + "Activity\n", "not followed by two amounts"},
		"labels at end of text":      {head + labels, "not followed by two amounts"},
		"no period":                  {"Wealthsimple   Cash monthly statement\n" + bal, "no statement period"},
		"dated line with no amounts": {head + bal + "2024-01-03   Sample deposit\n", "has no amount and balance"},
		"dated line with one amount": {head + bal + "2024-01-03   Sample deposit   $5.00\n", "has no amount and balance"},
		"bad row date":               {head + bal + "2024-13-03   Sample deposit   $5.00   $105.00\n", "bad row date"},
		"bad posted date":            {head + bal + "2024-01-03   2024-01-32   Sample deposit   $5.00   $105.00\n", "bad row date"},
		"row with no description":    {head + bal + "2024-01-03   �   $5.00   $105.00\n", "has no description"},
		"bad period month":           {"Wealthsimple   Cash monthly statement\n   Jan 1 - Foo 31, 2024\n" + bal, "bad date"},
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
	if c := p.Detect(textFile("x.pdf", "Wealthsimple    Chequing monthly statement\n")); c != statement.Content {
		t.Errorf("Chequing title: %v, want Content", c)
	}
	if c := p.Detect(textFile("x.pdf", "Wealthsimple    Crypto monthly statement\n")); c != statement.None {
		t.Errorf("other Wealthsimple title: %v, want None", c)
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
// FINEX_PRIVATE_SAMPLES/wscash: each reconciles row by row and each run of
// back-to-back months chains. It reports file names only, never values.
func TestRealStatements(t *testing.T) {
	var all []parsertest.Named
	rows := 0
	for _, s := range parsertest.Samples(t, "wscash", "*.pdf", true) {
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
			all = append(all, parsertest.Named{Name: s.Name, Statement: st})
		}
	}
	// A month may have no rows, but no rows across every sample means the
	// parser is missing them.
	if rows == 0 {
		t.Error("no rows read from any sample")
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
	if !t.Failed() {
		t.Logf("%d statements reconciled and chained", len(all))
	}
}
