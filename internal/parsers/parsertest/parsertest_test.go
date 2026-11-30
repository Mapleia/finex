package parsertest

import (
	"strings"
	"testing"

	"finex/internal/money"
	"finex/internal/statement"
)

// recorder stands in for *testing.T so a test can see whether a check fired.
type recorder struct{ msgs []string }

func (r *recorder) Helper() {}
func (r *recorder) Errorf(format string, args ...any) {
	r.msgs = append(r.msgs, strings.TrimSpace(format))
}

func named(name string, from int, opening, closing money.Minor) Named {
	return Named{name, statement.Statement{From: Date(2024, 1, from), To: Date(2024, 1, from+9), Opening: &opening, Closing: &closing}}
}

func TestChainSortsAndFindsBreak(t *testing.T) {
	var ok recorder
	Chain(&ok, []Named{named("b", 11, 100, 150), named("a", 1, 0, 100)})
	if len(ok.msgs) != 0 {
		t.Fatalf("a chaining pair reported %v", ok.msgs)
	}

	var bad recorder
	all := []Named{named("b", 11, 101, 150), named("a", 1, 0, 100)}
	Chain(&bad, all)
	if len(bad.msgs) != 1 || all[0].Name != "a" {
		t.Fatalf("a break reported %v, order %s,%s; want one message and a sorted slice", bad.msgs, all[0].Name, all[1].Name)
	}
}

func TestRowsSum(t *testing.T) {
	open := money.Minor(100)
	st := statement.Statement{Opening: &open, Txns: []statement.Txn{{Amount: -30}, {Amount: 5}}}
	if got := RowsSum(st); got != 75 {
		t.Fatalf("RowsSum = %d, want 75", got)
	}
}

func TestPDFRefusesUnlistedMode(t *testing.T) {
	f := PDF("x.pdf", map[string]string{"-raw": "text"})
	if s, err := f.Text("-raw"); err != nil || s != "text" {
		t.Fatalf("-raw = %q, %v", s, err)
	}
	if _, err := f.Text("-table"); err == nil {
		t.Fatal("unlisted mode did not fail")
	}
}
