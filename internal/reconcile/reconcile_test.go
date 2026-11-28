package reconcile

import (
	"strings"
	"testing"
	"time"

	"finex/internal/money"
	"finex/internal/statement"
)

func p(m money.Minor) *money.Minor { return &m }

func day(d int) time.Time { return time.Date(2026, 3, d, 0, 0, 0, 0, time.UTC) }

func TestProofStatement(t *testing.T) {
	st := statement.Statement{
		Currency: "CAD",
		Opening:  p(4127),
		Closing:  p(-1318),
		Txns:     []statement.Txn{{Amount: -2000}, {Amount: -3445}},
	}
	if got := Check(st, statement.ProofStatement); got != nil {
		t.Fatalf("balanced statement: got %v", got)
	}

	st.Closing = p(-1319)
	got := Check(st, statement.ProofStatement)
	want := "opening 41.27 + rows -54.45 = -13.18, statement says -13.19"
	if len(got) != 1 || got[0] != want {
		t.Fatalf("one cent off: got %q, want [%q]", got, want)
	}

	st.Opening = nil
	if got := Check(st, statement.ProofStatement); len(got) != 1 {
		t.Fatalf("missing opening: got %v", got)
	}
	st.Opening, st.Closing = p(4127), nil
	if got := Check(st, statement.ProofStatement); len(got) != 1 {
		t.Fatalf("missing closing: got %v", got)
	}
}

func TestProofStatementUnknownCurrencyUsesTwoDecimals(t *testing.T) {
	st := statement.Statement{Opening: p(100), Closing: p(250), Txns: []statement.Txn{{Amount: 100}}}
	got := Check(st, statement.ProofStatement)
	if len(got) != 1 || !strings.Contains(got[0], "1.00 + rows 1.00 = 2.00, statement says 2.50") {
		t.Fatalf("got %v", got)
	}
}

func TestProofStatementJPY(t *testing.T) {
	st := statement.Statement{Currency: "JPY", Opening: p(1000), Closing: p(1500), Txns: []statement.Txn{{Amount: 400}}}
	got := Check(st, statement.ProofStatement)
	if len(got) != 1 || !strings.Contains(got[0], "opening 1000 + rows 400 = 1400, statement says 1500") {
		t.Fatalf("got %v", got)
	}
}

func TestProofRunning(t *testing.T) {
	st := statement.Statement{
		Currency: "CAD",
		Opening:  p(1000),
		Txns: []statement.Txn{
			{Date: day(1), Description: "COFFEE", Amount: -300, Balance: p(700)},
			{Date: day(2), Description: "PAYROLL", Amount: 5000, Balance: p(5700)},
		},
	}
	if got := Check(st, statement.ProofRunning); got != nil {
		t.Fatalf("balanced: got %v", got)
	}

	st.Txns[1].Balance = p(5701)
	got := Check(st, statement.ProofRunning)
	if len(got) != 1 || !strings.Contains(got[0], "2026-03-02") || !strings.Contains(got[0], "PAYROLL") {
		t.Fatalf("bad row: got %v", got)
	}

	// With no opening balance the first row seeds the balance.
	st.Opening = nil
	st.Txns[1].Balance = p(5700)
	if got := Check(st, statement.ProofRunning); got != nil {
		t.Fatalf("seeded: got %v", got)
	}
	st.Txns[1].Balance = p(5701)
	if got := Check(st, statement.ProofRunning); len(got) != 1 {
		t.Fatalf("seeded bad row: got %v", got)
	}
}

func TestProofTotals(t *testing.T) {
	st := statement.Statement{
		Currency: "CAD",
		TotalIn:  p(5000),
		TotalOut: p(800),
		Txns:     []statement.Txn{{Amount: 5000}, {Amount: -300}, {Amount: -500}},
	}
	if got := Check(st, statement.ProofTotals); got != nil {
		t.Fatalf("balanced: got %v", got)
	}
	st.TotalIn = p(5001)
	if got := Check(st, statement.ProofTotals); len(got) != 1 || !strings.Contains(got[0], "50.01") {
		t.Fatalf("credits: got %v", got)
	}
	st.TotalIn, st.TotalOut = p(5000), p(900)
	if got := Check(st, statement.ProofTotals); len(got) != 1 || !strings.Contains(got[0], "9.00") {
		t.Fatalf("debits: got %v", got)
	}
}

func TestProofRunningComparesClosing(t *testing.T) {
	st := statement.Statement{
		Currency: "CAD",
		Opening:  p(1000),
		Closing:  p(701),
		Txns:     []statement.Txn{{Date: day(1), Description: "COFFEE", Amount: -300, Balance: p(700)}},
	}
	got := Check(st, statement.ProofRunning)
	if len(got) != 1 || !strings.Contains(got[0], "7.00") || !strings.Contains(got[0], "7.01") {
		t.Fatalf("closing mismatch: got %v", got)
	}
	st.Closing = p(700)
	if got := Check(st, statement.ProofRunning); got != nil {
		t.Fatalf("closing matches: got %v", got)
	}
	// A trailing row with no printed balance still has to land on Closing.
	st.Txns = append(st.Txns, statement.Txn{Date: day(2), Description: "TIP", Amount: -50})
	if got := Check(st, statement.ProofRunning); len(got) != 1 {
		t.Fatalf("trailing row without balance: got %v", got)
	}
}

func TestProofRunningNothingToCheck(t *testing.T) {
	st := statement.Statement{Txns: []statement.Txn{{Date: day(1), Description: "COFFEE", Amount: -300}}}
	if got := Check(st, statement.ProofRunning); len(got) != 1 || !strings.Contains(got[0], "can't be checked") {
		t.Fatalf("no balances: got %v", got)
	}
	// Only the seeding row has a balance and there is no closing: still nothing verified.
	st.Txns[0].Balance = p(700)
	if got := Check(st, statement.ProofRunning); len(got) != 1 {
		t.Fatalf("seed only: got %v", got)
	}
}

func TestProofTotalsMissingTotals(t *testing.T) {
	st := statement.Statement{Currency: "CAD", Txns: []statement.Txn{{Amount: 5000}}}
	if got := Check(st, statement.ProofTotals); len(got) != 2 {
		t.Fatalf("both missing: got %v", got)
	}
	st.TotalIn = p(5000)
	if got := Check(st, statement.ProofTotals); len(got) != 1 || !strings.Contains(got[0], "out") {
		t.Fatalf("out missing: got %v", got)
	}
	st.TotalIn, st.TotalOut = nil, p(0)
	if got := Check(st, statement.ProofTotals); len(got) != 1 || !strings.Contains(got[0], "in") {
		t.Fatalf("in missing: got %v", got)
	}
}

func TestProofNone(t *testing.T) {
	st := statement.Statement{Opening: p(1), Closing: p(99), Txns: []statement.Txn{{Amount: 5}}}
	if got := Check(st, statement.ProofNone); got != nil {
		t.Fatalf("none: %v", got)
	}
}

func TestCheckFinalNeedsBalances(t *testing.T) {
	st := statement.Statement{Currency: "CAD", Opening: p(61234), Txns: []statement.Txn{{Amount: -1234}}}
	got := Check(st, statement.ProofFinal)
	if len(got) != 1 || !strings.Contains(got[0], "missing its opening or closing") {
		t.Fatalf("got %v, want one problem about the missing balance", got)
	}
}

func TestCheckFinalSums(t *testing.T) {
	st := statement.Statement{
		Currency: "CAD",
		Opening:  p(61234),
		Closing:  p(300000),
		Txns:     []statement.Txn{{Amount: -1234}, {Amount: 250000}, {Amount: -10000}},
	}
	if got := Check(st, statement.ProofFinal); got != nil {
		t.Fatalf("balanced: got %v", got)
	}
	st.Closing = p(300001)
	if got := Check(st, statement.ProofFinal); len(got) != 1 {
		t.Fatalf("one cent off: got %v, want one problem", got)
	}
}

func TestChain(t *testing.T) {
	links := []Link{
		{From: day(1), To: day(5), Opening: p(100), Closing: p(200)},
		{From: day(6), To: day(10), Opening: p(200), Closing: p(300)},
		{From: day(11), To: day(15), Opening: p(305), Closing: p(400)}, // break
		{From: day(16), To: day(20), Opening: p(400), Closing: nil},
		{From: day(21), To: day(25), Opening: nil, Closing: p(500)}, // nil: skipped
		{From: day(24), To: day(30), Opening: p(1), Closing: p(2)},  // overlaps: skipped
	}
	got := Chain(links)
	if len(got) != 1 || got[0] != (Break{Index: 2, Want: 300, Got: 305}) {
		t.Fatalf("got %+v", got)
	}
	if Chain(nil) != nil {
		t.Fatal("empty chain should have no breaks")
	}
}
