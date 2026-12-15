package rbcchequing

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"finex/internal/parsers/parsertest"
	"finex/internal/statement"
)

// pages returns the -raw and -table text of testdata/pages: three pages from
// December to January, with the last page's row after the legal footer.
func pages(t *testing.T) (raw, table string) {
	t.Helper()
	var text [2]string
	for i, name := range []string{"pages.txt", "pages.table.txt"} {
		b, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		text[i] = string(b)
	}
	return text[0], text[1]
}

func pdf(raw, table string) statement.File {
	return parsertest.PDF("statement.pdf", map[string]string{"-raw": raw, "-table": table})
}

// onePage is the -raw text of a one-page statement with the given printed
// period, summary amounts and rows, with the line ends pdftotext writes on
// Windows.
func onePage(period, opening, deposits, withdrawals, closing string, rows ...string) string {
	lines := []string{"Your RBC personal banking", "account statement", period, "Your account number: 12345-5551234",
		"Your opening balance on January 12, 2024 $" + opening,
		"Total deposits into your account + " + deposits,
		"Total withdrawals from your account - " + withdrawals,
		"Your closing balance on February 12, 2024 = $" + closing,
		"Details of your account activity",
		"Date Description Withdrawals ($) Deposits ($) Balance ($)",
		"Opening Balance " + opening}
	lines = append(append(lines, rows...), "Closing Balance $"+closing)
	return strings.Join(lines, "\r\n") + "\r\n\x0c"
}

const janToFeb = "From January 12, 2024 to February 12, 2024"

func TestParse(t *testing.T) {
	f := pdf(pages(t))
	if c := Parser().Detect(f); c != statement.Content {
		t.Errorf("Detect = %v, want Content", c)
	}
	st := parsertest.ParseOne(t, Parser(), f)
	if st.Account != "123455551234" || st.IDMethod != "content" || st.Kind != statement.Chequing || st.Currency != "CAD" {
		t.Errorf("header = %q %q %q %q", st.Account, st.IDMethod, st.Kind, st.Currency)
	}
	// The printed From is the day the statement before this one closed.
	if !st.From.Equal(parsertest.Date(2023, 12, 13)) || !st.To.Equal(parsertest.Date(2024, 1, 12)) {
		t.Errorf("period = %v..%v", st.From, st.To)
	}
	if *st.Opening != 50000 || *st.Closing != 122000 {
		t.Errorf("opening/closing = %d/%d", *st.Opening, *st.Closing)
	}
	want := []statement.Txn{
		{Date: parsertest.Date(2023, 12, 13), Amount: -12000, Description: "Contactless Interac purchase - 1111 SAMPLE CAFE"},
		{Date: parsertest.Date(2023, 12, 13), Amount: -8000, Description: "Interac purchase - 2222 SAMPLE BOOKS"},
		{Date: parsertest.Date(2023, 12, 20), Amount: 100000, Description: "Payroll Deposit SAMPLE EMPLOYER"},
		{Date: parsertest.Date(2023, 12, 28), Amount: -5000, Description: "Online Banking transfer - 3333"},
		{Date: parsertest.Date(2023, 12, 28), Amount: -2500, Description: "Interac purchase - 4444 SAMPLE GROCER #5"},
		// Only the columns say which of these two came in.
		{Date: parsertest.Date(2024, 1, 3), Amount: -4000, Description: "e-Transfer sent SAMPLE FRIEND"},
		{Date: parsertest.Date(2024, 1, 3), Amount: 4000, Description: "e-Transfer received SAMPLE FRIEND"},
		{Date: parsertest.Date(2024, 1, 12), Amount: -500, Description: "Monthly fee"},
	}
	if len(st.Txns) != len(want) {
		t.Fatalf("got %d rows, want %d: %+v", len(st.Txns), len(want), st.Txns)
	}
	for i, tx := range st.Txns {
		if tx != want[i] {
			t.Errorf("row %d = %+v, want %+v", i+1, tx, want[i])
		}
	}
	if got := parsertest.ClosingFromRows(st); got != *st.Closing {
		t.Errorf("rows lead to %d, want the closing balance", got)
	}
}

// TestParseShort covers one row, no rows, and the period start: the printed
// periods share February 12, the parsed ones share no day and chain.
func TestParseShort(t *testing.T) {
	one := onePage(janToFeb, "100.00", "0.00", "5.00", "95.00", "12 Feb Monthly fee 5.00 95.00")
	none := onePage("From February 12, 2024 to March 12, 2024", "95.00", "0.00", "0.00", "95.00")
	var all []parsertest.Named
	for rows, raw := range []string{none, one} {
		// With no -table text, reading the columns would be an error.
		st := parsertest.ParseOne(t, Parser(), parsertest.PDF("s.pdf", map[string]string{"-raw": raw}))
		if len(st.Txns) != rows || st.NoActivity {
			t.Errorf("got %d rows, NoActivity %v; want %d, false", len(st.Txns), st.NoActivity, rows)
		}
		all = append(all, parsertest.Named{Name: fmt.Sprint(rows, " rows"), Statement: st})
	}
	parsertest.Chain(t, all)
}

// savings turns onePage's text into a savings statement's.
func savings(raw string) string {
	return strings.Replace(raw, "Your RBC personal banking", "Your RBC personal savings", 1)
}

// noActivity is the -raw text of a savings statement for a month without
// transactions, which prints one line in place of the balance rows.
func noActivity(deposits, withdrawals string, more ...string) string {
	raw := savings(onePage("From February 12, 2024 to March 12, 2024", "95.00", deposits, withdrawals, "95.00"))
	line := strings.Join(append([]string{"- No activity for this period - - -"}, more...), "\r\n")
	return strings.Replace(raw, "Opening Balance 95.00\r\nClosing Balance $95.00", line, 1)
}

func TestParseSavings(t *testing.T) {
	one := savings(onePage(janToFeb, "100.00", "0.00", "5.00", "95.00", "12 Feb Withdrawal 5.00 95.00"))
	none := noActivity("0.00", "0.00", "Important information about your account", "Protect your PIN")
	var all []parsertest.Named
	for rows, raw := range []string{none, one} {
		st := parsertest.ParseOne(t, Parser(), parsertest.PDF("s.pdf", map[string]string{"-raw": raw}))
		if st.Kind != statement.Savings || len(st.Txns) != rows || st.NoActivity != (rows == 0) {
			t.Errorf("got kind %q with %d rows, NoActivity %v; want savings with %d", st.Kind, len(st.Txns), st.NoActivity, rows)
		}
		all = append(all, parsertest.Named{Name: fmt.Sprint(rows, " rows"), Statement: st})
	}
	parsertest.Chain(t, all)

	for name, tc := range map[string]struct{ raw, want string }{
		"activity in the totals": {noActivity("5.00", "5.00"), "deposits total"},
		"activity below":         {noActivity("0.00", "0.00", "12 Mar Withdrawal 5.00 95.00"), "text after"},
		"both titles":            {one + "Your RBC personal banking account statement\r\n", "account type"},
	} {
		if _, err := Parser().Parse(parsertest.PDF("s.pdf", map[string]string{"-raw": tc.raw})); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want one containing %q", name, err, tc.want)
		}
	}
}

// TestParseFirst: an account's first statement prints its opening balance
// without a date, and its period includes the printed From, the day it opened.
func TestParseFirst(t *testing.T) {
	first := strings.Replace(onePage("From December 20, 2023 to January 12, 2024", "0.00", "100.00", "0.00", "100.00", "20 Dec Deposit 100.00 100.00"),
		"Your opening balance on January 12, 2024 $", "Your opening balance $", 1)
	next := onePage(janToFeb, "100.00", "0.00", "5.00", "95.00", "12 Feb Monthly fee 5.00 95.00")
	var all []parsertest.Named
	for _, raw := range []string{first, next} {
		all = append(all, parsertest.Named{Name: "statement", Statement: parsertest.ParseOne(t, Parser(), parsertest.PDF("s.pdf", map[string]string{"-raw": raw}))})
	}
	if got := all[0].Statement.From; !got.Equal(parsertest.Date(2023, 12, 20)) {
		t.Errorf("From = %v, want the printed day", got)
	}
	parsertest.Chain(t, all)
}

// leaks matches what an error message must not quote.
var leaks = regexp.MustCompile(`\d\.\d\d|SAMPLE|5551234`)

func TestParseErrors(t *testing.T) {
	const (
		raw   = false
		table = true
	)
	for _, tc := range []struct {
		name     string
		in       bool // the text that changes
		old, new string
		want     string
	}{
		{"no account", raw, "Your account number:", "Account:", "no account number"},
		{"two accounts", raw, "How to reach us", "Your account number: 12345-5559999\nHow to reach us", "account number is printed with different values"},
		{"two periods", raw, "to January 12, 2024\nYour", "to January 13, 2024\nYour", "statement period is printed with different values"},
		{"no days", raw, "to January 12, 2024", "to December 12, 2023", "ends before it starts"},
		{"no opening", raw, "Your opening balance", "Opening balance", "no opening balance"},
		{"no closing", raw, "Your closing balance", "Closing balance", "no closing balance"},
		{"no deposits", raw, "Total deposits", "Deposits", "no deposits total"},
		{"no withdrawals", raw, "Total withdrawals", "Withdrawals", "no withdrawals total"},
		{"summary doesn't add up", raw, "+ 1,040.00", "+ 1,041.00", "summary doesn't add up"},
		{"no Opening Balance row", raw, "\nOpening Balance 500.00", "", "before the Opening Balance row"},
		{"no rows at all", raw, "Deposits ($) Balance ($)", "", "no Opening Balance row"},
		{"other Opening Balance row", raw, "Opening Balance 500.00", "Opening Balance 501.00", "Opening Balance row differs"},
		{"second Opening Balance row", raw, "Opening Balance 500.00", "Opening Balance 500.00\nOpening Balance 500.00", "second Opening Balance row"},
		{"no Closing Balance row", raw, "Closing Balance $1,220.00", "", "no Closing Balance row"},
		{"other Closing Balance row", raw, "Closing Balance $1,220.00", "Closing Balance $1,221.00", "Closing Balance row differs"},
		{"printed balance", raw, "80.00 300.00", "80.00 301.00", "the balance printed on row 2 (2023-12-13) doesn't follow"},
		{"last row dropped", raw, "12 Jan Monthly fee 5.00 1,220.00", "", "rows don't add up to the closing balance"},
		{"totals", raw, "1,040.00\nTotal withdrawals from your account - 320.00", "1,050.00\nTotal withdrawals from your account - 330.00", "deposits total"},
		{"before the period", raw, "13 Dec", "12 Dec", "row 1 is dated 2023-12-12, outside"},
		{"after the period", raw, "12 Jan Monthly", "13 Jan Monthly", "outside"},
		{"no such day", raw, "28 Dec", "32 Dec", "bad date"},
		{"first row has no date", raw, "13 Dec ", "", "row 1 has no date"},
		{"no description", raw, "Interac purchase - 2222 SAMPLE BOOKS ", "", "row 2 has no description"},
		{"no amount before a date", raw, "1,000.00 1,300.00", "", "no amount after row 2"},
		{"no amount at a page end", raw, " 50.00\n", "\n", "no amount after row 3"},
		{"no amount at the end", raw, "Closing Balance $", "SAMPLE\nClosing Balance $", "no amount after row 8"},
		{"margin text among the rows", raw, "SAMPLE\nGROCER", "RBPDA00001_0000001_001- 0000001 0001\nGROCER", "page header"},
		{"one column", table, strings.Repeat(" ", 18) + "40.00", strings.Repeat(" ", 8) + "40.00", "read two ways"},
		{"a column row missing", table, "e-Transferreceived SAMPLE FRIEND                  40.00", "", "read two ways"},
		{"three columns", table, strings.Repeat(" ", 16) + "25.00", "25.00", "read two ways"},
		{"columns contradict the balances", table, strings.Repeat(" ", 16) + "25.00", strings.Repeat(" ", 26) + "25.00", "columns"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, tab := pages(t)
			text := &r
			if tc.in == table {
				text = &tab
			}
			if !strings.Contains(*text, tc.old) {
				t.Fatalf("the fixture lacks %q", tc.old)
			}
			*text = strings.ReplaceAll(*text, tc.old, tc.new)
			_, err := Parser().Parse(pdf(r, tab))
			if err == nil || !strings.HasPrefix(err.Error(), "rbcchequing: ") || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want one containing %q", err, tc.want)
			}
			if leaks.MatchString(err.Error()) {
				t.Errorf("err quotes the statement: %v", err)
			}
		})
	}
}

func TestDetect(t *testing.T) {
	const name = "Personal Statement-1234 2024-02-12.pdf"
	chequing := onePage(janToFeb, "95.00", "0.00", "0.00", "95.00")
	for _, tc := range []struct {
		desc, name, raw string
		want            statement.Confidence
	}{
		{"chequing", "x.pdf", chequing, statement.Content},
		{"savings", "x.pdf", savings(chequing), statement.Content},
		{"file name only", name, "another text", statement.Name},
		{"savings file name only", "Savings Statement-1234 2024-02-12.pdf", "another text", statement.Name},
		{"investment statement", "x.pdf", "Royal Bank of Canada\nYour RBC investment account statement\n" + janToFeb +
			"\nYour account number: 12345-5551234\n", statement.None},
		{"no activity", "x.pdf", strings.Replace(chequing, "Details of your account activity", "Details of your holdings", 1), statement.None},
	} {
		if got := Parser().Detect(parsertest.PDF(tc.name, map[string]string{"-raw": tc.raw})); got != tc.want {
			t.Errorf("%s: Detect = %v, want %v", tc.desc, got, tc.want)
		}
	}
	notPDF := statement.NewFile(name, []byte("Date,Amount\n"), func([]byte, string) (string, error) {
		t.Error("pdftotext was run on a file that is no PDF")
		return chequing, nil
	})
	if got := Parser().Detect(notPDF); got != statement.None {
		t.Errorf("not a PDF: Detect = %v, want None", got)
	}
}

// TestRealStatements checks every real statement in
// FINEX_PRIVATE_SAMPLES/rbcchequing and rbcsavings, one account each: each
// reconciles and they all chain. It reports file names only, never values.
func TestRealStatements(t *testing.T) {
	for dir, kind := range map[string]statement.Kind{"rbcchequing": statement.Chequing, "rbcsavings": statement.Savings} {
		t.Run(dir, func(t *testing.T) {
			var all []parsertest.Named
			for _, s := range parsertest.Samples(t, dir, "*.pdf", true) {
				for _, st := range parsertest.MustParse(t, Parser(), s) {
					if st.Kind != kind || parsertest.ClosingFromRows(st) != *st.Closing {
						t.Errorf("%s: kind %q, or does not reconcile", s.Name, st.Kind)
					}
					all = append(all, parsertest.Named{Name: s.Name, Statement: st})
				}
			}
			parsertest.Chain(t, all)
			if !t.Failed() {
				t.Logf("%d statements reconciled and chained", len(all))
			}
		})
	}
}
