package wise

import (
	"bytes"
	"encoding/csv"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"finex/internal/money"
	"finex/internal/parsers/parsertest"
	"finex/internal/statement"
)

func load(t *testing.T, path string) statement.File {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return statement.NewFile(filepath.Base(path), data, nil)
}

func TestParseCAD(t *testing.T) {
	p := Parser()
	f := load(t, "testdata/statement_11111111_CAD_2024-01-01_2024-01-31.csv")
	if got := p.Detect(f); got != statement.Content {
		t.Fatalf("Detect = %v, want Content", got)
	}
	stmts, err := p.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(stmts) != 1 {
		t.Fatalf("got %d statements, want 1", len(stmts))
	}
	s := stmts[0]
	if s.Account != "11111111" || s.Currency != "CAD" || s.IDMethod != "content" || s.Kind != statement.Multicurrency {
		t.Errorf("header = %q %q %q %q", s.Account, s.Currency, s.IDMethod, s.Kind)
	}
	day := func(d int) time.Time { return time.Date(2024, 1, d, 0, 0, 0, 0, time.UTC) }
	if !s.From.Equal(day(1)) || !s.To.Equal(day(31)) {
		t.Errorf("period = %v..%v", s.From, s.To)
	}
	if s.Opening == nil || *s.Opening != 0 || s.Closing == nil || *s.Closing != 3716 {
		t.Errorf("opening/closing = %v/%v, want 0/3716", s.Opening, s.Closing)
	}
	wantIDs := []string{"TRANSFER-1/in", "CARD-2/out", "FEE-BALANCE-3/out", "BALANCE-4/out"}
	wantAmounts := []money.Minor{10000, -1234, -50, -5000}
	wantBalances := []money.Minor{10000, 8766, 8716, 3716}
	if len(s.Txns) != len(wantIDs) {
		t.Fatalf("got %d txns, want %d", len(s.Txns), len(wantIDs))
	}
	for i, tx := range s.Txns {
		if tx.SourceID != wantIDs[i] || tx.Amount != wantAmounts[i] {
			t.Errorf("txn %d = %q %d", i, tx.SourceID, tx.Amount)
		}
		if tx.Balance == nil || *tx.Balance != wantBalances[i] {
			t.Errorf("txn %d balance = %v, want %d", i, tx.Balance, wantBalances[i])
		}
	}
	if !s.Txns[0].Date.Equal(day(1)) || !s.Txns[3].Date.Equal(day(10)) {
		t.Errorf("dates = %v, %v", s.Txns[0].Date, s.Txns[3].Date)
	}
	if !strings.Contains(s.Txns[1].Description, "Sample Cafe") {
		t.Errorf("description = %q", s.Txns[1].Description)
	}
}

func TestChargeAndRefundGetDistinctSourceIDs(t *testing.T) {
	f := load(t, "testdata/statement_33333333_CAD_2024-02-01_2024-02-29.csv")
	stmts, err := Parser().Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"TRANSFER-7/in", "CARD-9/out", "CARD-9/in"}
	txns := stmts[0].Txns
	if len(txns) != len(want) {
		t.Fatalf("got %d txns, want %d", len(txns), len(want))
	}
	for i, tx := range txns {
		if tx.SourceID != want[i] {
			t.Errorf("txn %d SourceID = %q, want %q", i, tx.SourceID, want[i])
		}
	}
}

// TestHeaderOnlyWithoutBOMOrNewline covers the form Wise exports for an unused
// balance: the header line alone, with no BOM and no line ending.
func TestHeaderOnlyWithoutBOMOrNewline(t *testing.T) {
	f := statement.NewFile("statement_22222222_IDR_2024-01-01_2024-01-31.csv", []byte(
		`"TransferWise ID",Date,"Date Time",Amount,Currency,Description,"Payment Reference","Running Balance"`), nil)
	if got := Parser().Detect(f); got != statement.Content {
		t.Fatalf("Detect = %v, want Content", got)
	}
	if stmts, err := Parser().Parse(f); err != nil || len(stmts) != 0 {
		t.Fatalf("Parse = %v, %v; want no statements and no error", stmts, err)
	}
}

func TestRejectsTransactionHistory(t *testing.T) {
	p := Parser()
	f := load(t, "testdata/transaction-history.csv")
	if got := p.Detect(f); got != statement.None {
		t.Errorf("Detect = %v, want None", got)
	}
	if hint := p.Reject(f); !strings.Contains(hint, "balance statement") {
		t.Errorf("Reject = %q", hint)
	}
	if hint := p.Reject(load(t, "testdata/statement_11111111_CAD_2024-01-01_2024-01-31.csv")); hint != "" {
		t.Errorf("Reject of a balance statement = %q, want empty", hint)
	}
}

func TestNoFilenameLeavesAccountEmpty(t *testing.T) {
	f := load(t, "testdata/statement_11111111_CAD_2024-01-01_2024-01-31.csv")
	f.Name = "export.csv"
	stmts, err := Parser().Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	if s := stmts[0]; s.Account != "" || s.IDMethod != "" || s.Currency != "CAD" {
		t.Errorf("got account %q method %q currency %q", s.Account, s.IDMethod, s.Currency)
	}
}

// TestRealStatements requires every real file to parse. A header-only file is
// the export of a balance that was never used and must yield no statement;
// every other file must yield one statement holding all its rows.
func TestRealStatements(t *testing.T) {
	parsed := 0
	for _, smp := range parsertest.Samples(t, "wise", "*.csv", false) {
		recs, err := csv.NewReader(bytes.NewReader(smp.Data)).ReadAll()
		if err != nil || len(recs) == 0 {
			t.Errorf("%s: not a CSV file", smp.Name)
			continue
		}
		if len(recs) == 1 {
			if c := Parser().Detect(smp.File); c != statement.Content {
				t.Errorf("%s: detect %v, want Content", smp.Name, c)
			}
			if stmts, err := Parser().Parse(smp.File); err != nil || len(stmts) != 0 {
				t.Errorf("%s: header-only file gave %d statements (error %t), want none", smp.Name, len(stmts), err != nil)
			}
			continue
		}
		stmts := parsertest.MustParse(t, Parser(), smp)
		if len(stmts) != 1 || len(stmts[0].Txns) != len(recs)-1 {
			t.Errorf("%s: want one statement holding all %d rows", smp.Name, len(recs)-1)
			continue
		}
		parsed++
		s := stmts[0]
		seen := map[string]bool{}
		running := *s.Opening
		for i, tx := range s.Txns {
			if seen[tx.SourceID] {
				t.Errorf("%s: row %d repeats a SourceID", smp.Name, i)
			}
			seen[tx.SourceID] = true
			running += tx.Amount
			if tx.Balance == nil || *tx.Balance != running {
				t.Errorf("%s: row %d balance does not follow the previous balance", smp.Name, i)
				break
			}
		}
	}
	if parsed == 0 {
		t.Error("no real file held transactions; nothing was checked")
	}
}

func TestEmptyTransferWiseIDLeavesSourceIDEmpty(t *testing.T) {
	f := statement.NewFile("statement_11111111_CAD_2024-01-01_2024-01-31.csv", []byte(
		`"TransferWise ID",Date,Amount,Currency,Description,"Running Balance"`+"\n"+
			",05-01-2024,-5.00,CAD,Sample Fee,95.00\n"+
			"TRANSFER-1,01-01-2024,100.00,CAD,Received money from Sample Payer,100.00\n"), nil)
	stmts, err := Parser().Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	if got := stmts[0].Txns[1].SourceID; got != "" {
		t.Errorf("SourceID = %q, want empty for a row with no TransferWise ID", got)
	}
}

// TestBlankAmountOrBalanceIsRefused: a row without an Amount or a Running
// Balance is refused and the message names the column.
func TestBlankAmountOrBalanceIsRefused(t *testing.T) {
	for col, row := range map[string]string{
		"running balance": "TRANSFER-1,01-01-2024,100.00,CAD,Received money from Sample Payer,\n",
		"amount":          "TRANSFER-1,01-01-2024,,CAD,Received money from Sample Payer,100.00\n",
	} {
		f := statement.NewFile("statement_11111111_CAD_2024-01-01_2024-01-31.csv", []byte(
			`"TransferWise ID",Date,Amount,Currency,Description,"Running Balance"`+"\n"+row), nil)
		if _, err := Parser().Parse(f); err == nil || !strings.Contains(err.Error(), col) {
			t.Errorf("blank %s: err = %v, want one naming %q", col, err, col)
		}
	}
}
