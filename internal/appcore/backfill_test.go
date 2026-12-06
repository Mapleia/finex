package appcore

import (
	"slices"
	"strings"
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
	first := ledger.Statement{From: ledgertest.Date("2026-08-27"), To: ledgertest.Date("2026-09-26")}
	next := &backfill.Next{Before: ledgertest.Date("2026-08-26")}
	for _, tc := range []struct {
		name  string
		g     backfill.Guide
		start time.Time
		want  string
	}{
		{"monthly prompt", backfill.Guide{Cadence: backfill.Monthly, First: first, Next: next}, time.Time{},
			"Earliest so far covers 2026-08-27 to 2026-09-26. Add the statement before it, ending about 2026-08-26."},
		{"range prompt", backfill.Guide{Cadence: backfill.Range, First: first, Next: next}, time.Time{},
			"Earliest so far starts 2026-08-27. Add a download ending about 2026-08-26."},
		{"at start", backfill.Guide{First: first, Stopped: backfill.AtStart}, ledgertest.Date("2026-08-25"),
			"Complete back to the start date, 2026-08-25."},
		{"exported", backfill.Guide{First: first, Anchor: ledgertest.Date("2026-09-27"), Stopped: backfill.Exported}, time.Time{},
			"Complete back to the first export, 2026-09-27."},
		{"first statement", backfill.Guide{First: first, Stopped: backfill.FirstStatement}, time.Time{},
			"Complete: 2026-08-27 is the first statement."},
		{"nothing older", backfill.Guide{First: first, Stopped: backfill.NothingOlder}, time.Time{},
			"Complete: the bank has nothing older than 2026-08-27."},
		{"no statements", backfill.Guide{}, time.Time{}, "No statements yet."},
	} {
		if got := backfillText(tc.g, tc.start); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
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
	if b.Next != "Complete back to the first export, 2026-08-27." || b.OfferNoOlder || b.OfferFirst || b.CanResume ||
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
		{"zero statement", "", backfillGap, nil, func(c *Core, ids []int64) error { return c.MarkNothingOlder("a", 0) }, "no longer the earliest"},
		{"not the earliest", "", backfillGap, nil, func(c *Core, ids []int64) error { return c.MarkNothingOlder("a", ids[1]) }, "no longer the earliest"},
		{"first without a printed zero opening", "", backfillGap, nil, func(c *Core, ids []int64) error { return c.MarkFirstStatement("a", ids[0]) }, "$0.00"},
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
	if b.OfferFirst || b.OfferNoOlder || !b.CanResume {
		t.Fatalf("stopped: %+v", b)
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
	if b = mustBackfill(t, c); !b.CanResume {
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
