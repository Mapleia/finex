package wise

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"finex/internal/money"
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
	wantIDs := []string{"TRANSFER-1", "CARD-2", "FEE-BALANCE-3", "BALANCE-4"}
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

func TestEmptyBalanceYieldsNoStatement(t *testing.T) {
	p := Parser()
	f := load(t, "testdata/statement_22222222_IDR_2024-01-01_2024-01-31.csv")
	if got := p.Detect(f); got != statement.Content {
		t.Fatalf("Detect = %v, want Content", got)
	}
	stmts, err := p.Parse(f)
	if err != nil || len(stmts) != 0 {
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

func TestRealStatements(t *testing.T) {
	dir := os.Getenv("FINEX_PRIVATE_SAMPLES")
	if dir == "" {
		t.Skip("FINEX_PRIVATE_SAMPLES not set")
	}
	paths, _ := filepath.Glob(filepath.Join(dir, "wise", "*.csv"))
	if len(paths) == 0 {
		t.Skip("no Wise samples")
	}
	for _, path := range paths {
		f := load(t, path)
		stmts, err := Parser().Parse(f)
		if err != nil {
			t.Errorf("%s: %v", filepath.Base(path), err)
			continue
		}
		for _, s := range stmts {
			running := *s.Opening
			for i, tx := range s.Txns {
				running += tx.Amount
				if tx.Balance == nil || *tx.Balance != running {
					t.Errorf("%s: row %d balance does not follow the previous balance", filepath.Base(path), i)
					break
				}
			}
		}
	}
}
