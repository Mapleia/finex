package parsertest

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"finex/internal/money"
	"finex/internal/statement"
)

// recorder stands in for *testing.T so a test can see whether a check fired.
type recorder struct {
	msgs    []string
	skipped bool
	fatal   string
}

func (r *recorder) Helper() {}
func (r *recorder) Errorf(format string, args ...any) {
	r.msgs = append(r.msgs, strings.TrimSpace(format))
}

func (r *recorder) Skip(args ...any)  { r.skipped = true }
func (r *recorder) Fatal(args ...any) { r.fatal = fmt.Sprint(args...) }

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

// TestChainFailsWhenNothingCompared: two statements whose periods overlap are
// skipped by reconcile.Chain, so Chain must report that it checked nothing.
func TestChainFailsWhenNothingCompared(t *testing.T) {
	var rec recorder
	Chain(&rec, []Named{named("a", 1, 0, 100), named("b", 5, 100, 150)})
	if len(rec.msgs) != 1 {
		t.Fatalf("overlapping pair reported %v, want one message", rec.msgs)
	}

	var one recorder
	Chain(&one, []Named{named("a", 1, 0, 100)})
	if len(one.msgs) != 0 {
		t.Fatalf("a single statement reported %v", one.msgs)
	}
}

// TestChainFailsWhenOneLinkNotCompared: three statements where only the last
// two overlap still compare one link, and Chain must report the one it skipped.
func TestChainFailsWhenOneLinkNotCompared(t *testing.T) {
	var rec recorder
	Chain(&rec, []Named{named("a", 1, 0, 100), named("b", 11, 100, 150), named("c", 15, 150, 200)})
	if len(rec.msgs) != 1 {
		t.Fatalf("one overlapping link reported %v, want one message", rec.msgs)
	}
}

func TestClosingFromRows(t *testing.T) {
	open := money.Minor(100)
	st := statement.Statement{Opening: &open, Txns: []statement.Txn{{Amount: -30}, {Amount: 5}}}
	if got := ClosingFromRows(st); got != 75 {
		t.Fatalf("ClosingFromRows = %d, want 75", got)
	}
}

// TestSamplesFailsOnBadPdftotextPath: a set but wrong FINEX_PDFTOTEXT is a
// failure, not a skip.
func TestSamplesFailsOnBadPdftotextPath(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pkg", "a.pdf"), []byte("%PDF-1.4"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FINEX_PRIVATE_SAMPLES", dir)
	t.Setenv("FINEX_PDFTOTEXT", filepath.Join(dir, "missing.exe"))
	var rec recorder
	if got := Samples(&rec, "pkg", "*.pdf", true); got != nil {
		t.Fatalf("got %d samples, want none", len(got))
	}
	if rec.skipped || !strings.Contains(rec.fatal, "FINEX_PDFTOTEXT") {
		t.Fatalf("skipped %v, fatal %q; want a fatal naming FINEX_PDFTOTEXT", rec.skipped, rec.fatal)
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

// ChainRuns chains only back-to-back statements: a gap starts a new run, so a
// balance that differs across the gap is not reported, but one inside a run is.
func TestChainRuns(t *testing.T) {
	var gap recorder
	ChainRuns(&gap, []Named{named("c", 25, 999, 1000), named("a", 1, 0, 100), named("b", 11, 100, 150)})
	if len(gap.msgs) != 0 {
		t.Fatalf("a break across a gap reported %v", gap.msgs)
	}

	var bad recorder
	ChainRuns(&bad, []Named{named("a", 1, 0, 100), named("b", 11, 101, 150), named("c", 25, 999, 1000)})
	if len(bad.msgs) != 1 {
		t.Fatalf("a break inside a run reported %v, want one message", bad.msgs)
	}
}
