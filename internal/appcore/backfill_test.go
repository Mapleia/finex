package appcore

import (
	"slices"
	"testing"
	"time"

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
	c, ids := backfillCore(t, "", backfillGap...)
	w := walletByID(t, c, "a")
	if want := "Earliest so far covers 2026-08-27 to 2026-09-26. Add the statement before it, ending about 2026-08-26."; w.Next != want {
		t.Errorf("Next = %q, want %q", w.Next, want)
	}
	if w.Missing != 1 {
		t.Errorf("Missing = %d, want 1", w.Missing)
	}
	d, err := c.WalletDetail("a")
	if err != nil {
		t.Fatal(err)
	}
	b := d.Backfill
	wantMissing := []MissingView{{From: "2026-09-27", To: "2026-10-26", Markable: true}}
	if b.Next != w.Next || b.StatementID != ids[0] || b.OfferFirst || !b.OfferNoOlder || b.CanResume || !slices.Equal(b.Missing, wantMissing) {
		t.Errorf("Backfill = %+v", b)
	}
	if err := c.MarkUnavailable("a", "2026-09-27", "2026-10-26"); err != nil {
		t.Fatal(err)
	}
	if w := walletByID(t, c, "a"); w.Missing != 0 {
		t.Errorf("Missing after marking = %d, want 0", w.Missing)
	}
}

func TestBackfillWording(t *testing.T) {
	next := &backfill.Next{Earliest: backfill.Period{From: ledgertest.Date("2026-08-27"), To: ledgertest.Date("2026-09-26")}, Before: ledgertest.Date("2026-08-26")}
	for _, tc := range []struct {
		name         string
		g            backfill.Guide
		start, first time.Time
		want         string
	}{
		{"monthly prompt", backfill.Guide{Cadence: backfill.Monthly, Next: next}, time.Time{}, ledgertest.Date("2026-08-27"),
			"Earliest so far covers 2026-08-27 to 2026-09-26. Add the statement before it, ending about 2026-08-26."},
		{"range prompt", backfill.Guide{Cadence: backfill.Range, Next: next}, time.Time{}, ledgertest.Date("2026-08-27"),
			"Earliest so far starts 2026-08-27. Add a download ending about 2026-08-26."},
		{"at start", backfill.Guide{Stopped: backfill.AtStart}, ledgertest.Date("2026-08-01"), ledgertest.Date("2026-08-01"),
			"Complete back to the start date, 2026-08-01."},
		{"first statement", backfill.Guide{Stopped: backfill.FirstStatement}, time.Time{}, ledgertest.Date("2026-08-27"),
			"Complete: 2026-08-27 is the first statement."},
		{"nothing older", backfill.Guide{Stopped: backfill.NothingOlder}, time.Time{}, ledgertest.Date("2026-08-27"),
			"Complete: the bank has nothing older than 2026-08-27."},
		{"no statements", backfill.Guide{}, time.Time{}, time.Time{}, "No statements yet."},
	} {
		if got := backfillText(tc.g, tc.start, tc.first); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestMarksRefuseStale(t *testing.T) {
	for _, tc := range []struct {
		name  string
		start string
		sts   []string
		pre   func(c *Core, ids []int64) // runs first and must succeed
		act   func(c *Core, ids []int64) error
	}{
		{"blank account", "", backfillGap, nil, func(c *Core, ids []int64) error { return c.MarkNothingOlder("", ids[0]) }},
		{"unknown account", "", backfillGap, nil, func(c *Core, ids []int64) error { return c.MarkNothingOlder("zz", ids[0]) }},
		{"zero statement", "", backfillGap, nil, func(c *Core, ids []int64) error { return c.MarkNothingOlder("a", 0) }},
		{"not the earliest", "", backfillGap, nil, func(c *Core, ids []int64) error { return c.MarkNothingOlder("a", ids[1]) }},
		{"first without a printed zero opening", "", backfillGap, nil, func(c *Core, ids []int64) error { return c.MarkFirstStatement("a", ids[0]) }},
		{"already stopped by start", "2026-08-27", backfillGap, nil, func(c *Core, ids []int64) error { return c.MarkNothingOlder("a", ids[0]) }},
		{"resume when not stopped", "", backfillGap, nil, func(c *Core, ids []int64) error { return c.ResumeBackfill("a") }},
		{"resume when stopped by start", "2026-08-27", backfillGap, nil, func(c *Core, ids []int64) error { return c.ResumeBackfill("a") }},
		{"period not missing", "", backfillGap, nil, func(c *Core, ids []int64) error { return c.MarkUnavailable("a", "2026-01-01", "2026-01-31") }},
		{"period dates off by a day", "", backfillGap, nil, func(c *Core, ids []int64) error { return c.MarkUnavailable("a", "2026-09-27", "2026-10-25") }},
		{"period not a date", "", backfillGap, nil, func(c *Core, ids []int64) error { return c.MarkUnavailable("a", "soon", "2026-10-26") }},
		{"blank period", "", backfillGap, nil, func(c *Core, ids []int64) error { return c.MarkUnavailable("a", "", "") }},
		{"already unavailable", "", backfillGap,
			func(c *Core, ids []int64) { c.MarkUnavailable("a", "2026-09-27", "2026-10-26") },
			func(c *Core, ids []int64) error { return c.MarkUnavailable("a", "2026-09-27", "2026-10-26") }},
		{"undo what isn't marked", "", backfillGap, nil, func(c *Core, ids []int64) error { return c.UnmarkUnavailable("a", "2026-09-27", "2026-10-26") }},
		{"undo a period not missing", "", backfillGap, nil, func(c *Core, ids []int64) error { return c.UnmarkUnavailable("a", "2026-01-01", "2026-01-31") }},
		// A range wallet's tail runs to today and moves daily, so it can't be marked.
		{"mark a range wallet's tail", "", []string{"2026-01-01", "2026-03-31"}, nil,
			func(c *Core, ids []int64) error { return c.MarkUnavailable("a", "2026-04-01", "2026-11-27") }},
		{"undo a range wallet's tail", "", []string{"2026-01-01", "2026-03-31"}, nil,
			func(c *Core, ids []int64) error { return c.UnmarkUnavailable("a", "2026-04-01", "2026-11-27") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, ids := backfillCore(t, tc.start, tc.sts...)
			if tc.pre != nil {
				tc.pre(c, ids)
			}
			before := backfillMarks(t, c)
			if err := tc.act(c, ids); err == nil {
				t.Error("no error")
			}
			if after := backfillMarks(t, c); !slices.Equal(before, after) {
				t.Errorf("marks changed: %v -> %v", before, after)
			}
		})
	}
}

func TestMarkFirstStopsThenResume(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, walletsAccount("a", "11111111"))
	zero := money.Minor(0)
	id := ledgertest.Statement(t, c.led, "a", "2026-10-27", "2026-11-26", &zero)

	b := mustBackfill(t, c)
	if !b.OfferFirst || !b.OfferNoOlder || b.CanResume || b.StatementID != id {
		t.Fatalf("before: %+v", b)
	}
	if err := c.MarkFirstStatement("a", id); err != nil {
		t.Fatal(err)
	}
	b = mustBackfill(t, c)
	if want := "Complete: 2026-10-27 is the first statement."; b.Next != want || b.OfferFirst || b.OfferNoOlder || !b.CanResume {
		t.Fatalf("stopped: %+v", b)
	}
	if w := walletByID(t, c, "a"); w.Next != b.Next {
		t.Errorf("list Next = %q", w.Next)
	}
	if err := c.ResumeBackfill("a"); err != nil {
		t.Fatal(err)
	}
	if b = mustBackfill(t, c); b.CanResume || !b.OfferFirst || len(backfillMarks(t, c)) != 0 {
		t.Fatalf("resumed: %+v, marks %v", b, backfillMarks(t, c))
	}
	// Nothing older is stopped and resumed the same way.
	if err := c.MarkNothingOlder("a", id); err != nil {
		t.Fatal(err)
	}
	if b = mustBackfill(t, c); b.Next != "Complete: the bank has nothing older than 2026-10-27." || !b.CanResume {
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
