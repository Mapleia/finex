package appcore

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"finex/internal/backfill"
	"finex/internal/ledger"
	"finex/internal/ledger/ledgertest"
	"finex/internal/money"
)

// backfillCore returns a core with account "a" (starting on start, "" for
// none) holding one statement per from/to pair, oldest first, and the IDs.
func backfillCore(t *testing.T, start string, fromTo ...string) (*Core, []int64) {
	t.Helper()
	c, _ := newTestCore(t)
	a := walletsAccount("a", "11111111")
	if start != "" {
		a.Start = ledgertest.Date(start)
	}
	addTestAccount(t, c, a)
	var ids []int64
	for i := 0; i < len(fromTo); i += 2 {
		ids = append(ids, ledgertest.Statement(t, c.led, "a", fromTo[i], fromTo[i+1], nil))
	}
	return c, ids
}

// backfillStart is a Start date before backfillGap, so the guide prompts.
const backfillStart = "2026-08-01"

// backfillGap is two monthly statements with one month missing between them,
// as of the test core's clock (2026-11-27).
var backfillGap = []string{"2026-08-27", "2026-09-26", "2026-10-27", "2026-11-26"}

func backfillMarks(t *testing.T, c *Core) []ledger.BackfillMark {
	t.Helper()
	m, err := c.led.BackfillMarks("a")
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestWalletsNextAndMissing(t *testing.T) {
	c, ids := backfillCore(t, backfillStart, backfillGap...)
	w := walletByID(t, c, "a")
	if want := "Add the statement ending about 2026-08-26."; w.Next != want {
		t.Errorf("Next = %q, want %q", w.Next, want)
	}
	if w.Missing != 2 { // 2026-07-27 to 2026-08-26 before the earliest, and the gap
		t.Errorf("Missing = %d, want 2", w.Missing)
	}
	d, err := c.WalletDetail("a")
	if err != nil {
		t.Fatal(err)
	}
	b := d.Backfill
	wantMissing := []MissingView{{From: "2026-07-27", To: "2026-08-26", Markable: true}, {From: "2026-09-27", To: "2026-10-26", Markable: true}}
	if b.Next != w.Next || b.Marked != "" || b.StatementID != ids[0] || b.OfferFirst || !b.OfferNoOlder || b.CanResume || !slices.Equal(b.Missing, wantMissing) {
		t.Errorf("Backfill = %+v", b)
	}
	if err := c.MarkUnavailable("a", "2026-09-27", "2026-10-26"); err != nil {
		t.Fatal(err)
	}
	if w := walletByID(t, c, "a"); w.Missing != 1 {
		t.Errorf("Missing after marking = %d, want 1", w.Missing)
	}
}

// TestWalletsNoStartNoPrompt: with no Start date the wallet has no prompt and
// no offers, but still reports its missing period.
func TestWalletsNoStartNoPrompt(t *testing.T) {
	c, _ := backfillCore(t, "", backfillGap...)
	w := walletByID(t, c, "a")
	b := mustBackfill(t, c)
	if w.Next != "" || w.Missing != 1 || b.Next != "" || b.Marked != "" || b.OfferNoOlder || b.OfferFirst || len(b.Missing) != 1 {
		t.Errorf("WalletView %+v, Backfill %+v", w, b)
	}
}

func TestBackfillWording(t *testing.T) {
	first := ledger.Statement{From: ledgertest.Date("2026-08-27"), To: ledgertest.Date("2026-09-26")}
	next := &backfill.Next{Before: ledgertest.Date("2026-08-26")}
	for _, tc := range []struct {
		name         string
		g            backfill.Guide
		prompt, mark string
	}{
		{"monthly prompt", backfill.Guide{Cadence: backfill.Monthly, First: first, Next: next}, "Add the statement ending about 2026-08-26.", ""},
		{"range prompt", backfill.Guide{Cadence: backfill.Range, First: first, Next: next}, "Add a download ending about 2026-08-26.", ""},
		{"at start", backfill.Guide{First: first, Stopped: backfill.AtStart}, "", ""},
		{"exported", backfill.Guide{First: first, Stopped: backfill.Exported}, "", ""},
		{"first statement", backfill.Guide{First: first, Stopped: backfill.FirstStatement}, "", "Marked as the first statement."},
		{"nothing older", backfill.Guide{First: first, Stopped: backfill.NothingOlder}, "", "Marked: the bank has nothing older."},
		{"no statements", backfill.Guide{}, "", ""},
	} {
		if prompt, mark := backfillText(tc.g); prompt != tc.prompt || mark != tc.mark {
			t.Errorf("%s: %q, %q; want %q, %q", tc.name, prompt, mark, tc.prompt, tc.mark)
		}
	}
}

// TestExportedGuideStops: after the first export the guide asks for nothing
// older and offers no marks, since ingest refuses rows before the anchor.
func TestExportedGuideStops(t *testing.T) {
	c, ids := backfillCore(t, "2026-06-01", backfillGap...)
	row := ledgertest.Store(t, c.led, c.cfg.Now(), ledgertest.Row{Account: "a", Date: "2026-11-26", Amount: 100, Desc: "SAMPLE"})
	if _, err := c.led.ConfirmBatch("a", row, nil, ledgertest.Date("2026-08-27"), c.cfg.Now()); err != nil {
		t.Fatal(err)
	}
	b := mustBackfill(t, c)
	if b.Next != "" || b.Marked != "" || b.OfferNoOlder || b.OfferFirst || b.CanResume ||
		len(b.Missing) != 1 || b.Missing[0].From != "2026-09-27" {
		t.Errorf("Backfill = %+v", b)
	}
	if err := c.MarkNothingOlder("a", ids[0]); err == nil {
		t.Error("MarkNothingOlder after export: no error")
	}
}

func TestMarksRefuseStale(t *testing.T) {
	for _, tc := range []struct {
		name  string
		start string
		sts   []string
		pre   func(c *Core, ids []int64) error // runs first and must succeed
		act   func(c *Core, ids []int64) error
		want  string // a part of the refusal
	}{
		{"blank account", "", backfillGap, nil, func(c *Core, ids []int64) error { return c.MarkNothingOlder("", ids[0]) }, "Pick a wallet"},
		{"zero statement", backfillStart, backfillGap, nil, func(c *Core, ids []int64) error { return c.MarkNothingOlder("a", 0) }, "no longer the earliest"},
		{"not the earliest", backfillStart, backfillGap, nil, func(c *Core, ids []int64) error { return c.MarkNothingOlder("a", ids[1]) }, "no longer the earliest"},
		{"first without a printed zero opening", backfillStart, backfillGap, nil, func(c *Core, ids []int64) error { return c.MarkFirstStatement("a", ids[0]) }, "$0.00"},
		{"already stopped by start", "2026-08-27", backfillGap, nil, func(c *Core, ids []int64) error { return c.MarkNothingOlder("a", ids[0]) }, "no longer the earliest"},
		{"resume when not stopped", "", backfillGap, nil, func(c *Core, ids []int64) error { return c.ResumeBackfill("a") }, "wasn't stopped by a mark"},
		{"resume when stopped by start", "2026-08-27", backfillGap, nil, func(c *Core, ids []int64) error { return c.ResumeBackfill("a") }, "wasn't stopped by a mark"},
		{"period not missing", "", backfillGap, nil, func(c *Core, ids []int64) error { return c.MarkUnavailable("a", "2026-01-01", "2026-01-31") }, "isn't missing"},
		{"blank period", "", backfillGap, nil, func(c *Core, ids []int64) error { return c.MarkUnavailable("a", "", "") }, "aren't valid"},
		{"already unavailable", "", backfillGap,
			func(c *Core, ids []int64) error { return c.MarkUnavailable("a", "2026-09-27", "2026-10-26") },
			func(c *Core, ids []int64) error { return c.MarkUnavailable("a", "2026-09-27", "2026-10-26") }, "already in that state"},
		{"undo what isn't marked", "", backfillGap, nil, func(c *Core, ids []int64) error { return c.UnmarkUnavailable("a", "2026-09-27", "2026-10-26") }, "already in that state"},
		// A range wallet's tail runs to today and moves daily, so it can't be marked.
		{"mark a range wallet's tail", "", []string{"2026-01-01", "2026-03-31"}, nil,
			func(c *Core, ids []int64) error { return c.MarkUnavailable("a", "2026-04-01", "2026-11-27") }, "runs up to today"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, ids := backfillCore(t, tc.start, tc.sts...)
			if tc.pre != nil {
				if err := tc.pre(c, ids); err != nil {
					t.Fatal(err)
				}
			}
			before := backfillMarks(t, c)
			if err := tc.act(c, ids); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %v, want one containing %q", err, tc.want)
			}
			if after := backfillMarks(t, c); !slices.Equal(before, after) {
				t.Errorf("marks changed: %v -> %v", before, after)
			}
		})
	}
}

func TestMarkFirstStopsThenResume(t *testing.T) {
	c, _ := newTestCore(t)
	a := walletsAccount("a", "11111111")
	a.Start = ledgertest.Date("2026-09-01")
	addTestAccount(t, c, a)
	zero := money.Minor(0)
	id := ledgertest.Statement(t, c.led, "a", "2026-10-27", "2026-11-26", &zero)

	b := mustBackfill(t, c)
	if !b.OfferFirst || !b.OfferNoOlder || b.CanResume || b.StatementID != id || b.Next == "" || b.Marked != "" {
		t.Fatalf("before: %+v", b)
	}
	if err := c.MarkFirstStatement("a", id); err != nil {
		t.Fatal(err)
	}
	b = mustBackfill(t, c)
	if b.OfferFirst || b.OfferNoOlder || !b.CanResume || b.Next != "" || b.Marked != "Marked as the first statement." {
		t.Fatalf("stopped: %+v", b)
	}
	if err := c.ResumeBackfill("a"); err != nil {
		t.Fatal(err)
	}
	if b = mustBackfill(t, c); b.CanResume || !b.OfferFirst || b.Marked != "" || len(backfillMarks(t, c)) != 0 {
		t.Fatalf("resumed: %+v, marks %v", b, backfillMarks(t, c))
	}
	// Nothing older is stopped and resumed the same way.
	if err := c.MarkNothingOlder("a", id); err != nil {
		t.Fatal(err)
	}
	if b = mustBackfill(t, c); !b.CanResume || b.Marked != "Marked: the bank has nothing older." {
		t.Fatalf("no-older: %+v", b)
	}
	if err := c.ResumeBackfill("a"); err != nil || len(backfillMarks(t, c)) != 0 {
		t.Fatalf("resume: %v, marks %v", err, backfillMarks(t, c))
	}
}

func TestMarkUnavailableThenUndo(t *testing.T) {
	c, _ := backfillCore(t, "", backfillGap...)
	if err := c.MarkUnavailable("a", "2026-09-27", "2026-10-26"); err != nil {
		t.Fatal(err)
	}
	m := mustBackfill(t, c).Missing
	if len(m) != 1 || !m[0].Unavailable || !m[0].Markable {
		t.Fatalf("after mark: %+v", m)
	}
	if err := c.UnmarkUnavailable("a", "2026-09-27", "2026-10-26"); err != nil {
		t.Fatal(err)
	}
	if m = mustBackfill(t, c).Missing; len(m) != 1 || m[0].Unavailable || len(backfillMarks(t, c)) != 0 {
		t.Fatalf("after undo: %+v", m)
	}
}

func mustBackfill(t *testing.T, c *Core) BackfillView {
	t.Helper()
	d, err := c.WalletDetail("a")
	if err != nil {
		t.Fatal(err)
	}
	return d.Backfill
}

// gapCore stores January and March of 2026 (February is missing) for account
// "a" and returns the core. mar opens at 80.00, January closes at 75.00.
func gapCore(t *testing.T, edit func(jan, mar *ledger.StatementRecord)) *Core {
	t.Helper()
	c, _ := newTestCore(t)
	addTestAccount(t, c, walletsAccount("a", "11111111"))
	jan := detailStatement("a", detailDay(1, 1), detailDay(1, 31), 10000, 7500, nil, -2500)
	mar := detailStatement("a", detailDay(3, 1), detailDay(3, 31), 8000, 7000, nil, -1000)
	if edit != nil {
		edit(&jan, &mar)
	}
	for i, st := range []ledger.StatementRecord{jan, mar} {
		f := ledger.FileRecord{SHA: fmt.Sprintf("gap%d", i), Name: fmt.Sprintf("gap-%d.csv", i), ParserID: "wise-balance-csv", IngestedAt: c.cfg.Now()}
		if _, err := c.led.Ingest(f, []ledger.StatementRecord{st}); err != nil {
			t.Fatal(err)
		}
	}
	return c
}

// wantState checks wallet "a"'s row and wallet view agree on the state.
func wantState(t *testing.T, c *Core, state string, incomplete bool, blockers int) {
	t.Helper()
	w := walletByID(t, c, "a")
	d, err := c.WalletDetail("a")
	if err != nil {
		t.Fatal(err)
	}
	if walletState(w) != state || d.State != state || w.Incomplete != incomplete || len(w.Blockers) != blockers {
		t.Errorf("state %q (detail %q), Incomplete %v, Blockers %+v; want %q, %v, %d blockers", walletState(w), d.State, w.Incomplete, w.Blockers, state, incomplete, blockers)
	}
}

// TestGapExplainsChainBreakAndFinal: a missing month between two statements
// whose balances don't join says the data is incomplete, with no link rows.
func TestGapExplainsChainBreakAndFinal(t *testing.T) {
	wantState(t, gapCore(t, nil), "incomplete", true, 0)
}

// TestGapExplainsFinalMismatch: the stored rows miss the latest closing, and
// no chain break exists because January prints no closing.
func TestGapExplainsFinalMismatch(t *testing.T) {
	c := gapCore(t, func(jan, _ *ledger.StatementRecord) { jan.St.Closing = nil })
	wantState(t, c, "incomplete", true, 0)
}

// TestGapLeavesProblemsBlocker: unaccepted problems stay a red blocker, even
// beside an explained one.
func TestGapLeavesProblemsBlocker(t *testing.T) {
	c := gapCore(t, func(_, mar *ledger.StatementRecord) { mar.Problems = []string{"synthetic problem"} })
	wantState(t, c, "red", true, 1)
}

// TestUnavailableGapIsNotAnExplanation: once the user marks the gap
// unavailable it is no longer missing, so the break needs its note again.
func TestUnavailableGapIsNotAnExplanation(t *testing.T) {
	c := gapCore(t, nil)
	if err := c.MarkUnavailable("a", "2026-02-01", "2026-02-28"); err != nil {
		t.Fatal(err)
	}
	wantState(t, c, "red", false, 1)
}
