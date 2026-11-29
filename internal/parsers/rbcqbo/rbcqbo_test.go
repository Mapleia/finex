package rbcqbo

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"finex/internal/money"
	"finex/internal/statement"
)

// sample returns the text of testdata/sample.qbo.
func sample(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "sample.qbo"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// qbo builds a File holding text.
func qbo(text string) statement.File {
	return statement.NewFile("download.qbo", []byte(text), nil)
}

func date(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func TestParserInfo(t *testing.T) {
	p := Parser()
	if p.ID != "rbc-chequing-qbo" || p.Institution != "RBC" || p.Format != "QBO" || p.Proof != statement.ProofFinal {
		t.Fatalf("%+v", p)
	}
	if !slices.Equal(p.Kinds, []statement.Kind{statement.Chequing}) {
		t.Fatalf("kinds %v", p.Kinds)
	}
}

func TestParseSample(t *testing.T) {
	f := qbo(sample(t))
	if c := Parser().Detect(f); c != statement.Content {
		t.Fatalf("Detect = %v, want Content", c)
	}
	sts, err := Parser().Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(sts) != 1 {
		t.Fatalf("got %d statements, want 1", len(sts))
	}
	s := sts[0]
	if s.Account != "12345-5551234" || s.IDMethod != "content" || s.Kind != statement.Chequing || s.Currency != "CAD" {
		t.Errorf("header = %q %q %q %q", s.Account, s.IDMethod, s.Kind, s.Currency)
	}
	if !s.From.Equal(date(2024, 1, 1)) || !s.To.Equal(date(2024, 3, 31)) {
		t.Errorf("period = %v..%v", s.From, s.To)
	}
	if s.Closing == nil || *s.Closing != 300000 || s.Opening == nil || *s.Opening != 61234 {
		t.Errorf("opening/closing = %v/%v, want 61234/300000", s.Opening, s.Closing)
	}
	wantAmounts := []money.Minor{-1234, 250000, -10000}
	wantIDs := []string{"90000000001", "90000000002", "90000000003"}
	wantDescs := []string{"Interac purchase - 0005 / SAMPLE BOOKSTORE", "Payroll deposit / ACME", "Online transfer"}
	wantDates := []time.Time{date(2024, 1, 5), date(2024, 2, 1), date(2024, 3, 15)}
	if len(s.Txns) != len(wantIDs) {
		t.Fatalf("got %d txns, want %d", len(s.Txns), len(wantIDs))
	}
	for i, tx := range s.Txns {
		if tx.Amount != wantAmounts[i] || tx.SourceID != wantIDs[i] || tx.Description != wantDescs[i] || !tx.Date.Equal(wantDates[i]) {
			t.Errorf("txn %d = %v %d %q %q", i, tx.Date, tx.Amount, tx.SourceID, tx.Description)
		}
	}
}

// TestParseXMLStyle reads a file whose leaf tags are closed, with a "+" amount.
func TestParseXMLStyle(t *testing.T) {
	text := `<?xml version="1.0"?><OFX><SIGNONMSGSRSV1><SONRS><INTU.BID>00015</INTU.BID></SONRS></SIGNONMSGSRSV1>` +
		`<BANKMSGSRSV1><STMTTRNRS><STMTRS><CURDEF>CAD</CURDEF>` +
		`<BANKACCTFROM><ACCTID>12345-5551234</ACCTID><ACCTTYPE>CHECKING</ACCTTYPE></BANKACCTFROM>` +
		`<BANKTRANLIST><DTSTART>20240101</DTSTART><DTEND>20240131</DTEND>` +
		`<STMTTRN><DTPOSTED>20240110</DTPOSTED><TRNAMT>+5.00</TRNAMT><FITID>1</FITID><NAME>Sample &amp; Co</NAME><MEMO></MEMO></STMTTRN>` +
		`</BANKTRANLIST><LEDGERBAL><BALAMT>10.00</BALAMT><DTASOF>20240131</DTASOF></LEDGERBAL></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>`
	sts, err := Parser().Parse(qbo(text))
	if err != nil {
		t.Fatal(err)
	}
	s := sts[0]
	if len(s.Txns) != 1 || s.Txns[0].Amount != 500 || s.Txns[0].Description != "Sample & Co" || *s.Opening != 500 {
		t.Errorf("%+v", s)
	}
}

// TestBalanceAfterEnd checks a ledger balance dated after DTEND: up to
// maxAsOfGap days later it moves To to that date; otherwise it is refused.
func TestBalanceAfterEnd(t *testing.T) {
	asOf := func(d string) string {
		return strings.Replace(sample(t), "<DTASOF>20240331120000.000[-5:EST]\n</LEDGERBAL>", "<DTASOF>"+d+"\n</LEDGERBAL>", 1)
	}
	sts, err := Parser().Parse(qbo(asOf("20240402")))
	if err != nil {
		t.Fatalf("2-day gap: %v", err)
	}
	if s := sts[0]; !s.To.Equal(date(2024, 4, 2)) || *s.Closing != 300000 {
		t.Errorf("2-day gap: To %v, closing %d; want 2024-04-02, 300000", s.To, *s.Closing)
	}
	for _, d := range []string{"20240408", "20240330"} {
		if _, err := Parser().Parse(qbo(asOf(d))); err == nil || !strings.Contains(err.Error(), "download through today") {
			t.Errorf("DTASOF %s: err = %v, want download through today", d, err)
		}
	}
}

// TestSameDayOrder checks that same-day rows, listed newest first by RBC,
// come out oldest first.
func TestSameDayOrder(t *testing.T) {
	text := strings.Replace(sample(t), "<DTPOSTED>20240315", "<DTPOSTED>20240201", 1)
	sts, err := Parser().Parse(qbo(text))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, tx := range sts[0].Txns {
		ids = append(ids, tx.SourceID)
	}
	if want := []string{"90000000001", "90000000002", "90000000003"}; !slices.Equal(ids, want) {
		t.Errorf("order = %v, want %v", ids, want)
	}
}

func TestParseErrors(t *testing.T) {
	base := sample(t)
	last := strings.LastIndex(base, "</STMTTRN>\n")
	cases := []struct{ name, text, want string }{
		{"no LEDGERBAL", strings.Replace(base, "<LEDGERBAL>\n<BALAMT>3000.00", "<OTHERBAL>\n<BALAMT>3000.00", 1), "<LEDGERBAL/BALAMT> not found"},
		{"savings", strings.Replace(base, "<ACCTTYPE>CHECKING", "<ACCTTYPE>SAVINGS", 1), `account type "SAVINGS"`},
		{"empty FITID", strings.Replace(base, "<FITID>90000000002", "<FITID>", 1), "empty <FITID>"},
		{"bad DTPOSTED", strings.Replace(base, "<DTPOSTED>20240201120000", "<DTPOSTED>2024XX01120000", 1), `bad date "2024XX01`},
		{"bad TRNAMT", strings.Replace(base, "<TRNAMT>-12.34", "<TRNAMT>12.345", 1), "more than 2 decimals"},
		{"repeated FITID", strings.Replace(base, "<FITID>90000000002", "<FITID>90000000001", 1), "FITID repeats"},
		{"empty ACCTID", strings.Replace(base, "<ACCTID>12345-5551234", "<ACCTID>", 1), "<BANKACCTFROM/ACCTID> is empty"},
		{"unknown CURDEF", strings.Replace(base, "<CURDEF>CAD", "<CURDEF>XYZ", 1), `unsupported currency "XYZ"`},
		{"two statements", strings.Replace(base, "</STMTRS>", "</STMTRS>\n<STMTRS>\n<CURDEF>CAD\n</STMTRS>", 1), "2 <STMTRS>"},
		{"missing NAME", strings.Replace(base, "<NAME>Online transfer\n", "", 1), "<NAME> not found"},
		{"bad DTEND", strings.Replace(base, "<DTEND>20240331", "<DTEND>2024-03-31", 1), `bad date "2024-03-31`},
		{"STMTTRN outside", strings.Replace(base, "</BANKTRANLIST>", "</BANKTRANLIST>\n<STMTTRN>\n<FITID>90000000009\n</STMTTRN>", 1), "outside <BANKTRANLIST>"},
		{"no STMTTRN closed", strings.ReplaceAll(base, "</STMTTRN>\n", ""), "unexpected <STMTTRN> in <BANKTRANLIST>"},
		{"last STMTTRN unclosed", base[:last] + base[last+len("</STMTTRN>\n"):], "<STMTTRN> not closed"},
		{"no DTASOF", strings.Replace(base, "<DTASOF>20240331120000.000[-5:EST]\n</LEDGERBAL>", "</LEDGERBAL>", 1), "<LEDGERBAL/DTASOF> not found"},
		{"past range", strings.Replace(base, "<DTASOF>20240331120000.000[-5:EST]\n</LEDGERBAL>", "<DTASOF>20240615120000.000[-5:EST]\n</LEDGERBAL>", 1), "download through today"},
		{"row before DTSTART", strings.Replace(base, "<DTPOSTED>20240105", "<DTPOSTED>20231231", 1), "outside the period"},
		{"row after DTEND", strings.Replace(base, "<DTPOSTED>20240315", "<DTPOSTED>20240401", 1), "outside the period"},
		{"short date", strings.Replace(base, "<DTPOSTED>20240201120000.000[-5:EST]", "<DTPOSTED>2024020", 1), `bad date "2024020"`},
	}
	for _, c := range cases {
		if c.text == base {
			t.Fatalf("%s: replacement did not apply", c.name)
		}
		_, err := Parser().Parse(qbo(c.text))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want it to contain %q", c.name, err, c.want)
		}
	}
}

func TestDetect(t *testing.T) {
	base := sample(t)
	cases := []struct {
		name string
		data string
		want statement.Confidence
	}{
		{"sample", base, statement.Content},
		{"other bank", strings.Replace(base, "<INTU.BID>00015", "<INTU.BID>00099", 1), statement.None},
		{"no bank id", strings.Replace(base, "<INTU.BID>00015\n", "", 1), statement.None},
		{"bank id elsewhere", strings.Replace(base, "<INTU.BID>00015\n</SONRS>", "</SONRS>\n<INTU.BID>00015", 1), statement.None},
		{"card file", strings.ReplaceAll(base, "STMTRS>", "CCSTMTRS>"), statement.None},
		{"csv", "Date,Amount,Description\n2024-01-05,-12.34,Sample\n", statement.None},
		{"pdf", "%PDF-1.4 synthetic", statement.None},
	}
	for _, c := range cases {
		if got := Parser().Detect(qbo(c.data)); got != c.want {
			t.Errorf("%s: Detect = %v, want %v", c.name, got, c.want)
		}
	}
}

// ledgerBal finds the amount in <LEDGERBAL><BALAMT>.
var ledgerBal = regexp.MustCompile(`<LEDGERBAL>\s*<BALAMT>\s*([^<\s]+)`)

// TestRealStatements checks every real file in FINEX_PRIVATE_SAMPLES/rbcqbo.
// It reports file names only, never values.
func TestRealStatements(t *testing.T) {
	dir := os.Getenv("FINEX_PRIVATE_SAMPLES")
	if dir == "" {
		t.Skip("FINEX_PRIVATE_SAMPLES not set")
	}
	paths, _ := filepath.Glob(filepath.Join(dir, "rbcqbo", "*.qbo"))
	if len(paths) == 0 {
		t.Skip("no rbcqbo samples")
	}
	for _, path := range paths {
		name := filepath.Base(path)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		f := statement.NewFile(name, data, nil)
		if c := Parser().Detect(f); c != statement.Content {
			t.Errorf("%s: detect %v, want Content", name, c)
		}
		sts, err := Parser().Parse(f)
		if err != nil || len(sts) == 0 {
			t.Errorf("%s: parse failed", name) // the error text may quote file lines
			continue
		}
		// Opening is derived from the rows, so the check that can fail is the
		// closing against the file's <LEDGERBAL>, read here independently.
		var want money.Minor
		ok := false
		if m := ledgerBal.FindSubmatch(data); m != nil {
			decimals, _ := money.Decimals(sts[0].Currency)
			var err error
			want, err = money.Parse(strings.TrimPrefix(string(m[1]), "+"), decimals)
			ok = err == nil
		}
		for _, s := range sts {
			seen := map[string]bool{}
			for _, tx := range s.Txns {
				if tx.SourceID == "" || seen[tx.SourceID] {
					t.Errorf("%s: empty or repeated FITID", name)
				}
				seen[tx.SourceID] = true
			}
			if !ok || *s.Closing != want || len(s.Txns) == 0 {
				t.Errorf("%s: does not reconcile", name)
			}
		}
		t.Logf("%s: ok", name)
	}
}
