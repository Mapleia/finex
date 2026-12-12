package rbcvisa

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"finex/internal/parsers/parsertest"
	"finex/internal/statement"
)

// textFile builds a PDF File whose -raw text is text.
func textFile(name, text string) statement.File {
	return parsertest.PDF(name, map[string]string{"-raw": text})
}

func parseFixture(t *testing.T, fixture, name string) statement.Statement {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", fixture))
	if err != nil {
		t.Fatal(err)
	}
	return parsertest.ParseOne(t, Parser(), textFile(name, string(b)))
}

func TestParserInfo(t *testing.T) {
	p := Parser()
	if p.ID != "rbc-visa-pdf" || p.Institution != "RBC" || p.Format != "PDF" || p.Proof != statement.ProofStatement {
		t.Fatalf("%+v", p)
	}
	if len(p.Kinds) != 1 || p.Kinds[0] != statement.Credit {
		t.Fatalf("kinds %v", p.Kinds)
	}
}

func TestParseApr(t *testing.T) {
	st := parseFixture(t, "apr.txt", "Visa Statement-4321 2021-05-06.pdf")
	if st.Account != "4321" || st.Currency != "CAD" || st.IDMethod != "content" || st.Kind != statement.Credit {
		t.Fatalf("%+v", st)
	}
	if !st.From.Equal(parsertest.Date(2021, 4, 7)) || !st.To.Equal(parsertest.Date(2021, 5, 6)) {
		t.Fatal("period")
	}
	if *st.Opening != -4730 || *st.Closing != -9258 {
		t.Fatal("balances must be wallet-signed")
	}
	if len(st.Txns) != 4 {
		t.Fatal(len(st.Txns))
	}
	t0, t1, t2, t3 := st.Txns[0], st.Txns[1], st.Txns[2], st.Txns[3]
	if t0.Amount != -317 || !t0.Date.Equal(parsertest.Date(2021, 4, 3)) || !t0.Posted.Equal(parsertest.Date(2021, 4, 6)) {
		t.Fatalf("%+v", t0)
	}
	if t0.SourceID != "55134220034000000000001" || t0.Description != "SOME BOOKSTORE SPRINGFIELD ON" {
		t.Fatalf("%+v", t0)
	}
	if t0.ForeignCurrency != "" || t0.ForeignAmount != 0 || t0.Rate != "" {
		t.Fatalf("domestic row has FX fields: %+v", t0)
	}
	if t1.ForeignCurrency != "USD" || t1.ForeignAmount != 1640 || t1.Rate != "1.250000" || t1.Amount != -2050 {
		t.Fatalf("%+v", t1)
	}
	if t2.Amount != 4730 {
		t.Fatal("payment must be positive")
	}
	if t3.Amount != -6891 || !t3.Date.Equal(parsertest.Date(2021, 4, 27)) {
		t.Fatalf("%+v", t3)
	}
}

func TestParseDecJan(t *testing.T) { // STATEMENT FROM DEC 07, 2020 TO JAN 06, 2021
	st := parseFixture(t, "decjan.txt", "x.pdf")
	if !st.From.Equal(parsertest.Date(2020, 12, 7)) || !st.To.Equal(parsertest.Date(2021, 1, 6)) {
		t.Fatal("period")
	}
	if !st.Txns[0].Date.Equal(parsertest.Date(2020, 12, 20)) || !st.Txns[1].Date.Equal(parsertest.Date(2021, 1, 2)) {
		t.Fatal("year inference")
	}
}

func TestParseFromYearInferred(t *testing.T) {
	text := "RBC Visa\n1234 56** **** 4321\nSTATEMENT FROM DEC 07 TO JAN 06, 2021\nPREVIOUS ACCOUNT BALANCE $0.00\nNEW BALANCE $0.00\n"
	sts, err := Parser().Parse(textFile("x.pdf", text))
	if err != nil {
		t.Fatal(err)
	}
	if !sts[0].From.Equal(parsertest.Date(2020, 12, 7)) {
		t.Fatal(sts[0].From)
	}
}

// TestParseOneDigitDay: since 2025 RBC prints a day below 10 without a
// leading zero, as in "TO MAR 4, 2025".
func TestParseOneDigitDay(t *testing.T) {
	text := "RBC Visa\n1234 56** **** 4321\nSTATEMENT FROM FEB 5 TO MAR 4, 2025\nPREVIOUS ACCOUNT BALANCE $0.00\nNEW BALANCE $0.00\n"
	sts, err := Parser().Parse(textFile("x.pdf", text))
	if err != nil {
		t.Fatal(err)
	}
	if !sts[0].From.Equal(parsertest.Date(2025, 2, 5)) || !sts[0].To.Equal(parsertest.Date(2025, 3, 4)) {
		t.Fatalf("period %v to %v, want 2025-02-05 to 2025-03-04", sts[0].From, sts[0].To)
	}
}

// TestParseBalanceWithSidebar: a sidebar heading can follow the balance on
// its line, as in "PREVIOUS ACCOUNT BALANCE $12.34 IMPORTANT INFORMATION".
func TestParseBalanceWithSidebar(t *testing.T) {
	text := "RBC Visa\n1234 56** **** 4321\nSTATEMENT FROM FEB 5 TO MAR 4, 2025\nPREVIOUS ACCOUNT BALANCE $12.34 IMPORTANT INFORMATION\nNEW BALANCE $12.34 SIDEBAR\n"
	sts, err := Parser().Parse(textFile("x.pdf", text))
	if err != nil {
		t.Fatal(err)
	}
	if *sts[0].Opening != -1234 || *sts[0].Closing != -1234 {
		t.Fatalf("opening %d, closing %d; want -1234 and -1234 (owed)", *sts[0].Opening, *sts[0].Closing)
	}
}

func TestParseAccountFromFilename(t *testing.T) {
	text := "RBC Visa\nSTATEMENT FROM APR 07 TO MAY 06, 2021\nPREVIOUS ACCOUNT BALANCE $0.00\nNEW BALANCE $0.00\n"
	sts, err := Parser().Parse(textFile("Visa Statement-4321 2021-05-06.pdf", text))
	if err != nil {
		t.Fatal(err)
	}
	if sts[0].Account != "4321" || sts[0].IDMethod != "filename" {
		t.Fatalf("%+v", sts[0])
	}
}

func TestParseErrors(t *testing.T) {
	head := "RBC Visa\n1234 56** **** 4321\nSTATEMENT FROM APR 07 TO MAY 06, 2021\n"
	bal := "PREVIOUS ACCOUNT BALANCE $0.00\nNEW BALANCE $0.00\n"
	for name, text := range map[string]string{
		"no period":        "RBC Visa\n" + bal,
		"no opening":       head + "NEW BALANCE $0.00\n",
		"no closing":       head + "PREVIOUS ACCOUNT BALANCE $0.00\n",
		"row with no end":  head + bal + "APR 03 APR 06 SOME BOOKSTORE\n55134220034000000000001\n",
		"bad month":        head + bal + "FOO 03 APR 06 SOME BOOKSTORE\n$1.00\n",
		"row inside a row": head + bal + "APR 03 APR 06 SOME BOOKSTORE\nAPR 04 APR 06 OTHER SHOP\n$1.00\n",
		"unknown currency": head + bal + "APR 03 APR 06 SOME BOOKSTORE\nForeign Currency-XYZ 1.00 Exchange rate-1.000000\n$1.00\n",
	} {
		_, err := Parser().Parse(textFile("x.pdf", text))
		if err == nil {
			t.Errorf("%s: want an error", name)
		} else if name == "unknown currency" && !strings.Contains(err.Error(), "foreign currency") {
			t.Errorf("%s: error %q should say foreign currency", name, err)
		}
	}
}

func TestDetect(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "apr.txt"))
	if err != nil {
		t.Fatal(err)
	}
	p := Parser()
	if c := p.Detect(textFile("whatever.pdf", string(b))); c != statement.Content {
		t.Errorf("content fixture: %v", c)
	}
	if c := p.Detect(textFile("Visa Statement-4321 2021-05-06.pdf", "")); c != statement.Name {
		t.Errorf("name only: %v", c)
	}
	if c := p.Detect(textFile("statement.pdf", "")); c != statement.None {
		t.Errorf("other: %v", c)
	}
}

// TestRealStatementsReconcileAndChain checks every real statement in
// FINEX_PRIVATE_SAMPLES/rbcvisa. It reports file names only, never values.
func TestRealStatementsReconcileAndChain(t *testing.T) {
	var all []parsertest.Named
	for _, s := range parsertest.Samples(t, "rbcvisa", "*.pdf", true) {
		for _, st := range parsertest.MustParse(t, Parser(), s) {
			if parsertest.ClosingFromRows(st) != *st.Closing || len(st.Txns) == 0 {
				t.Errorf("%s: does not reconcile", s.Name)
			}
			all = append(all, parsertest.Named{Name: s.Name, Statement: st})
		}
	}

	parsertest.Chain(t, all)
	if !t.Failed() {
		t.Logf("%d statements reconciled and chained", len(all))
	}
}

// TestParseInlineAmount covers rows whose amount ends the dated line itself.
func TestParseInlineAmount(t *testing.T) {
	st := parseFixture(t, "inline.txt", "x.pdf")
	if len(st.Txns) != 4 {
		t.Fatal(len(st.Txns))
	}
	t0, t1, t2, t3 := st.Txns[0], st.Txns[1], st.Txns[2], st.Txns[3]
	if t0.Amount != 10000 || t0.Description != "SAMPLE PAYMENT - THANK YOU" || !t0.Date.Equal(parsertest.Date(2024, 11, 6)) {
		t.Fatalf("payment must be positive and lose its amount: %+v", t0)
	}
	if t1.Amount != -2000 || t1.Description != "SAMPLE STORE $5.00 OFF COUPON" || t1.SourceID != "55134220034000000000005" {
		t.Fatalf("a mid-description amount must not split: %+v", t1)
	}
	if t2.Amount != -3000 || t2.Description != "SAMPLE CAFE SPRINGFIELD" {
		t.Fatalf("%+v", t2)
	}
	if t2.SourceID != "55134220034000000000006" || t2.ForeignCurrency != "USD" || t2.ForeignAmount != 2400 || t2.Rate != "1.250000" {
		t.Fatalf("ref and FX after an inline amount: %+v", t2)
	}
	if t3.Amount != -500 || t3.SourceID != "55134220034000000000007" {
		t.Fatalf("%+v", t3)
	}
	if sum := parsertest.ClosingFromRows(st); sum != *st.Closing {
		t.Fatalf("opening + sum = %d, closing %d", sum, *st.Closing)
	}
}
