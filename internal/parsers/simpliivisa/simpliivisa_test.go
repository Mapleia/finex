package simpliivisa

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"finex/internal/pdftext"
	"finex/internal/statement"
)

func date(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// textFile builds a PDF File whose -raw text is text. Other modes fail.
func textFile(text string) statement.File {
	return statement.NewFile("onlineStatement-1.pdf", []byte("%PDF-1.4 synthetic"), func(_ []byte, mode string) (string, error) {
		if mode != "-raw" {
			return "", errors.New("unexpected mode " + mode)
		}
		return text, nil
	})
}

func fixture(t *testing.T, stem string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", stem+".txt"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func parseFixture(t *testing.T, stem string) statement.Statement {
	t.Helper()
	sts, err := Parser().Parse(textFile(fixture(t, stem)))
	if err != nil {
		t.Fatal(err)
	}
	if len(sts) != 1 {
		t.Fatalf("got %d statements, want 1", len(sts))
	}
	return sts[0]
}

func TestParserInfo(t *testing.T) {
	p := Parser()
	if p.ID != "simplii-visa-pdf" || p.Institution != "Simplii" || p.Format != "PDF" || p.Proof != statement.ProofStatement {
		t.Fatalf("%+v", p)
	}
	if len(p.Kinds) != 1 || p.Kinds[0] != statement.Credit {
		t.Fatalf("kinds %v", p.Kinds)
	}
}

func TestParseVisa(t *testing.T) {
	f := textFile(fixture(t, "visa"))
	if c := Parser().Detect(f); c != statement.Content {
		t.Fatalf("detect %v", c)
	}
	st := parseFixture(t, "visa")
	if st.Account != "9876" || st.IDMethod != "content" || st.Kind != statement.Credit || st.Currency != "CAD" {
		t.Fatalf("%+v", st)
	}
	if !st.From.Equal(date(2024, 1, 6)) || !st.To.Equal(date(2024, 2, 5)) {
		t.Fatalf("period %v %v", st.From, st.To)
	}
	if *st.Opening != -25000 || *st.Closing != -4845 {
		t.Fatalf("balances must be wallet-signed: %d %d", *st.Opening, *st.Closing)
	}
	wantAmt := []int64{25000, -4510, -335}
	wantDesc := []string{"PAYMENT THANK YOU", "SAMPLE GROCERY", "SAMPLE TRANSIT"}
	if len(st.Txns) != len(wantAmt) {
		t.Fatalf("%d txns", len(st.Txns))
	}
	for i, tx := range st.Txns {
		if int64(tx.Amount) != wantAmt[i] || tx.Description != wantDesc[i] || tx.SourceID != "" {
			t.Errorf("txn %d: %+v", i, tx)
		}
	}
	if !st.Txns[1].Date.Equal(date(2024, 1, 20)) || !st.Txns[1].Posted.Equal(date(2024, 1, 21)) {
		t.Fatalf("%+v", st.Txns[1])
	}
}

func TestParseDecJan(t *testing.T) { // December 6 to January 5, 2024
	st := parseFixture(t, "decjan")
	if !st.From.Equal(date(2023, 12, 6)) || !st.To.Equal(date(2024, 1, 5)) {
		t.Fatalf("period %v %v", st.From, st.To)
	}
	if len(st.Txns) != 2 {
		t.Fatalf("%d txns", len(st.Txns))
	}
	if !st.Txns[0].Date.Equal(date(2023, 12, 20)) || !st.Txns[1].Date.Equal(date(2024, 1, 2)) {
		t.Fatalf("year inference: %v %v", st.Txns[0].Date, st.Txns[1].Date)
	}
}

const head = "4500 XXXX XXXX 9876\nJanuary 6 to February 5, 2024\nPrevious balance $0.00\nNew balance $0.00\n"

// TestParseRealShape covers the layout seen on a real statement: a summary
// "New balance = $x", a card mask not starting 4500, and charge rows whose
// dates sit on their own line above the description and amount.
func TestParseRealShape(t *testing.T) {
	f := textFile(fixture(t, "real-shape"))
	if c := Parser().Detect(f); c != statement.Content {
		t.Fatalf("detect %v", c)
	}
	st := parseFixture(t, "real-shape")
	if st.Account != "9876" || st.IDMethod != "content" {
		t.Fatalf("%+v", st)
	}
	if !st.From.Equal(date(2025, 3, 3)) || !st.To.Equal(date(2025, 4, 2)) {
		t.Fatalf("period %v %v", st.From, st.To)
	}
	if *st.Opening != -30000 || *st.Closing != -3250 {
		t.Fatalf("balances %d %d", *st.Opening, *st.Closing)
	}
	wantAmt := []int64{30000, -1240, -2010}
	wantDesc := []string{"SAMPLE PAYMENT - THANK YOU", "SAMPLE CAFE SPRINGFIELD Restaurants", "SAMPLE BOOKS ONLINE Retail and Grocery"}
	if len(st.Txns) != len(wantAmt) {
		t.Fatalf("%d txns", len(st.Txns))
	}
	for i, tx := range st.Txns {
		if int64(tx.Amount) != wantAmt[i] || tx.Description != wantDesc[i] {
			t.Errorf("txn %d: %+v", i, tx)
		}
	}
	if !st.Txns[1].Date.Equal(date(2025, 3, 14)) || !st.Txns[1].Posted.Equal(date(2025, 3, 15)) {
		t.Fatalf("two-line row dates: %+v", st.Txns[1])
	}
}

func TestChargesCreditFailsLoudly(t *testing.T) {
	for _, amount := range []string{"-12.00", "12.00 CR", "(12.00)", "- 12.00"} {
		text := head + "Your new charges and credits\nJan 20 Jan 21 SAMPLE REFUND " + amount + "\n"
		_, err := Parser().Parse(textFile(text))
		if err == nil || !strings.Contains(err.Error(), "credit") {
			t.Errorf("%s: err = %v, want an error naming credits", amount, err)
		}
	}
	text := head + "Your payments\nJan 15 Jan 15 PAYMENT THANK YOU -12.00\n"
	if _, err := Parser().Parse(textFile(text)); err == nil || !strings.Contains(err.Error(), "credit") {
		t.Errorf("payments section: err = %v", err)
	}
}

func TestParseErrors(t *testing.T) {
	for name, c := range map[string]struct{ text, reason string }{
		"no previous balance": {"4500 XXXX XXXX 9876\nJanuary 6 to February 5, 2024\nNew balance $0.00\n", "no Previous balance line"},
		"no new balance":      {"4500 XXXX XXXX 9876\nJanuary 6 to February 5, 2024\nPrevious balance $0.00\n", "no New balance line"},
		"no period":           {"4500 XXXX XXXX 9876\nPrevious balance $0.00\nNew balance $0.00\n", "period line"},
		"row before section":  {head + "Jan 20 Jan 21 SAMPLE GROCERY 45.10\n", "outside a known section"},
		"unknown section":     {head + "Your payments\nYour sample adjustments\nJan 20 Jan 21 SAMPLE GROCERY 45.10\n", "outside a known section"},
		"bad month":           {head + "Your payments\nFoo 15 Jan 15 PAYMENT THANK YOU 1.00\n", "bad date"},
		"negative balance":    {"4500 XXXX XXXX 9876\nJanuary 6 to February 5, 2024\nPrevious balance -$5.00\nNew balance $0.00\n", "not in the $x.xx form"},
		"balances disagree":   {head + "New balance = $1.00\n", "New balance lines disagree"},
		"dates line at end":   {head + "Your new charges and credits\nJan 20 Jan 21\n", "no description line"},
		"dates line twice":    {head + "Your new charges and credits\nJan 20 Jan 21\nJan 22 Jan 23 SAMPLE SHOP 1.00\n", "no description line"},
		"dates then header":   {head + "Your new charges and credits\nJan 20 Jan 21\nYour payments\n", "no description line"},
	} {
		_, err := Parser().Parse(textFile(c.text))
		if err == nil || !strings.Contains(err.Error(), c.reason) {
			t.Errorf("%s: err = %v, want it to contain %q", name, err, c.reason)
		}
	}
}

func TestDetect(t *testing.T) {
	p := Parser()
	if c := p.Detect(textFile(fixture(t, "visa"))); c != statement.Content {
		t.Errorf("visa fixture: %v", c)
	}
	chequing := "Simplii Financial\nyour no fee chequing account\nstatement period: January 1, 2024 - January 31, 2024\naccount number: 0000000\n"
	if c := p.Detect(textFile(chequing)); c != statement.None {
		t.Errorf("chequing text: %v", c)
	}
	cibc := strings.ReplaceAll(fixture(t, "visa"), "Simplii Financial", "Sample Bank")
	if c := p.Detect(textFile(cibc)); c != statement.None {
		t.Errorf("same layout without the Simplii marker: %v", c)
	}
	called := false
	csv := statement.NewFile("statement.csv", []byte("Date,Amount\n"), func([]byte, string) (string, error) {
		called = true
		return fixture(t, "visa"), nil
	})
	if c := p.Detect(csv); c != statement.None || called {
		t.Errorf("non-PDF: %v, Text called %v", c, called)
	}
}

// TestRealStatements checks every real statement in
// FINEX_PRIVATE_SAMPLES/simpliivisa. It reports file names only, never values.
func TestRealStatements(t *testing.T) {
	dir := os.Getenv("FINEX_PRIVATE_SAMPLES")
	if dir == "" {
		t.Skip("FINEX_PRIVATE_SAMPLES not set")
	}
	paths, _ := filepath.Glob(filepath.Join(dir, "simpliivisa", "*.pdf"))
	if len(paths) == 0 {
		t.Skip("no simpliivisa samples")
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
		if err != nil {
			t.Errorf("%s: parse failed", name) // the error text may quote statement lines
			continue
		}
		if len(sts) == 0 {
			t.Errorf("%s: no statements", name)
			continue
		}
		for _, st := range sts {
			sum := *st.Opening
			for _, tx := range st.Txns {
				sum += tx.Amount
			}
			if sum != *st.Closing {
				t.Errorf("%s: does not reconcile", name)
			}
		}
		t.Logf("%s: ok", name)
	}
}
