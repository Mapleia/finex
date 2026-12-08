package backfill

import (
	"reflect"
	"testing"

	"finex/internal/ledger"
	"finex/internal/ledger/ledgertest"
	"finex/internal/money"
	"finex/internal/statement"
)

var d = ledgertest.Date

func minor(m money.Minor) *money.Minor { return &m }

// gap is a markable missing period that isn't marked unavailable.
func gap(from, to string) Missing {
	return Missing{Period: Period{d(from), d(to)}, Markable: true}
}

// setup opens a ledger with one chequing account of the given kind starting
// on start ("" for none).
func setup(t *testing.T, kind statement.Kind, start string) (*ledger.Ledger, ledger.Account) {
	t.Helper()
	led := ledgertest.Open(t)
	reg := &statement.Registry{}
	reg.Add(statement.Parser{ID: "sample-csv", Institution: "Sample Bank", Format: "CSV", Kinds: []statement.Kind{statement.Chequing}})
	a := ledger.Account{ID: "chq", Institution: "Sample Bank", Kind: kind, Currency: "CAD", Wallet: "Sample Chequing", Match: "9999"}
	if kind == statement.Mirrored {
		a.Match = ""
	} else {
		a.Formats = []string{"sample-csv"}
	}
	if start != "" {
		a.Start = d(start)
	}
	if err := led.AddAccount(reg, a); err != nil {
		t.Fatal(err)
	}
	return led, a
}

// stored sets up a chequing account starting on start and stores one
// statement per from/to pair, printing no opening balance.
func stored(t *testing.T, start string, fromTo ...string) (*ledger.Ledger, ledger.Account) {
	t.Helper()
	led, a := setup(t, statement.Chequing, start)
	for i := 0; i < len(fromTo); i += 2 {
		ledgertest.Statement(t, led, a.ID, fromTo[i], fromTo[i+1], nil)
	}
	return led, a
}

func guide(t *testing.T, led *ledger.Ledger, a ledger.Account, today string) Guide {
	t.Helper()
	g, err := For(led, a, d(today))
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func wantMissing(t *testing.T, g Guide, want ...Missing) {
	t.Helper()
	if !reflect.DeepEqual(g.Missing, want) && (len(g.Missing) > 0 || len(want) > 0) {
		t.Errorf("Missing = %+v\nwant      %+v", g.Missing, want)
	}
}

func mark(t *testing.T, led *ledger.Ledger, m ledger.BackfillMark) {
	t.Helper()
	if err := led.AddBackfillMark("chq", m); err != nil {
		t.Fatal(err)
	}
}

func TestNoStatements(t *testing.T) {
	led, a := setup(t, statement.Chequing, "2025-01-01")
	if g := guide(t, led, a, "2025-06-01"); !reflect.DeepEqual(g, Guide{}) {
		t.Errorf("Guide = %+v", g)
	}
}

func TestMirroredHasNoGuide(t *testing.T) {
	led, a := setup(t, statement.Mirrored, "2024-01-01")
	ledgertest.Statement(t, led, a.ID, "2025-01-01", "2025-01-31", minor(0))
	if g := guide(t, led, a, "2025-06-01"); !reflect.DeepEqual(g, Guide{}) {
		t.Errorf("Guide = %+v", g)
	}
}

func TestMonthlyNext(t *testing.T) {
	for _, tc := range []struct {
		name    string
		opening *money.Minor
		offer   bool
	}{
		{"opening not printed", nil, false},
		{"opening zero", minor(0), true},
		{"opening above zero", minor(100), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			led, a := setup(t, statement.Chequing, "2025-01-06")
			feb := ledgertest.Statement(t, led, a.ID, "2025-02-06", "2025-03-05", tc.opening)
			ledgertest.Statement(t, led, a.ID, "2025-03-06", "2025-04-05", minor(0))
			want := Next{Before: d("2025-02-05"), OfferFirst: tc.offer}
			g := guide(t, led, a, "2025-04-10")
			if g.Cadence != Monthly || g.First.ID != feb || g.Next == nil || *g.Next != want {
				t.Errorf("Guide = %+v, Next %+v; want Next %+v", g, g.Next, want)
			}
		})
	}
}

// TestNoStartNoNext: without a Start date there is nothing to go back to, so
// no prompt; gaps and the periods after the newest are still listed.
func TestNoStartNoNext(t *testing.T) {
	for _, tc := range []struct {
		name    string
		fromTo  []string
		missing []Missing
	}{
		{"monthly", []string{"2025-01-01", "2025-01-31", "2025-03-01", "2025-03-31"}, []Missing{gap("2025-02-01", "2025-02-28"), gap("2025-04-01", "2025-04-30")}},
		{"range", []string{"2025-01-01", "2025-06-30", "2025-07-10", "2025-12-31"}, []Missing{gap("2025-07-01", "2025-07-09")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			led, a := stored(t, "", tc.fromTo...)
			g := guide(t, led, a, "2025-05-08")
			if g.Next != nil || g.Stopped != NotStopped {
				t.Errorf("Next %+v, Stopped %q; want no prompt and not stopped", g.Next, g.Stopped)
			}
			wantMissing(t, g, tc.missing...)
		})
	}
}

func TestMonthlyGapListed(t *testing.T) {
	led, a := stored(t, "", "2025-01-01", "2025-01-31", "2025-03-01", "2025-03-31")
	wantMissing(t, guide(t, led, a, "2025-04-05"), gap("2025-02-01", "2025-02-28"))
}

// TestMonthlyShiftedCloseNotMissing: a close date that moves leaves a gap of 3
// days or fewer, which is not a missing statement; a gap of 4 days is.
func TestMonthlyShiftedCloseNotMissing(t *testing.T) {
	for _, tc := range []struct {
		name, nextFrom string // where the second statement starts; the first ends Apr 5
		missing        []Missing
	}{
		{"2 days uncovered", "2025-04-08", nil},
		{"3 days uncovered", "2025-04-09", nil},
		{"4 days uncovered", "2025-04-10", []Missing{gap("2025-04-06", "2025-04-09")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			led, a := stored(t, "", "2025-03-06", "2025-04-05", tc.nextFrom, "2025-05-05")
			wantMissing(t, guide(t, led, a, "2025-05-10"), tc.missing...)
		})
	}
}

// TestMonthlyMonthEndClamps: a 31st anchor clamps through February and comes
// back to the 31st; a statement ending on its month's last day anchors to the
// month end.
func TestMonthlyMonthEndClamps(t *testing.T) {
	for _, tc := range []struct {
		name, start string
		fromTo      []string
		today       string
		missing     []Missing
	}{
		{"gap through leap February", "", []string{"2024-01-01", "2024-01-31", "2024-04-01", "2024-04-30"}, "2024-05-01",
			[]Missing{gap("2024-02-01", "2024-02-29"), gap("2024-03-01", "2024-03-31")}},
		{"due after a 31st", "", []string{"2025-01-01", "2025-01-31"}, "2025-04-07",
			[]Missing{gap("2025-02-01", "2025-02-28"), gap("2025-03-01", "2025-03-31")}},
		{"due after a February end", "", []string{"2025-02-01", "2025-02-28"}, "2025-04-07",
			[]Missing{gap("2025-03-01", "2025-03-31")}},
		{"before a 31st", "2025-02-01", []string{"2025-03-31", "2025-04-29"}, "2025-04-30",
			[]Missing{gap("2025-01-31", "2025-02-27"), gap("2025-02-28", "2025-03-30")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			led, a := stored(t, tc.start, tc.fromTo...)
			wantMissing(t, guide(t, led, a, tc.today), tc.missing...)
		})
	}
}

func TestMonthlyDueAfterSevenDays(t *testing.T) {
	led, a := stored(t, "", "2025-01-01", "2025-01-31")
	wantMissing(t, guide(t, led, a, "2025-03-06"))
	wantMissing(t, guide(t, led, a, "2025-03-07"), gap("2025-02-01", "2025-02-28"))
}

func TestMonthlyBeforeStartListed(t *testing.T) {
	led, a := stored(t, "2024-11-06", "2025-01-06", "2025-02-05")
	g := guide(t, led, a, "2025-02-10")
	if g.Stopped != NotStopped || g.Next == nil {
		t.Errorf("Stopped %q, Next %+v", g.Stopped, g.Next)
	}
	wantMissing(t, g, gap("2024-11-06", "2024-12-05"), gap("2024-12-06", "2025-01-05"))

	led, a = stored(t, "2025-01-06", "2025-01-06", "2025-02-05")
	g = guide(t, led, a, "2025-02-10")
	if g.Stopped != AtStart || g.Next != nil {
		t.Errorf("on Start: Stopped %q, Next %+v", g.Stopped, g.Next)
	}
	wantMissing(t, g)
}

// TestStoppedByMark: a first or no-older mark stops the guide only while its
// statement is the earliest.
func TestStoppedByMark(t *testing.T) {
	for _, tc := range []struct {
		kind ledger.MarkKind
		want Stop
	}{{ledger.MarkFirst, FirstStatement}, {ledger.MarkNoOlder, NothingOlder}} {
		t.Run(string(tc.kind), func(t *testing.T) {
			led, a := setup(t, statement.Chequing, "2024-12-01")
			feb := ledgertest.Statement(t, led, a.ID, "2025-02-01", "2025-02-28", nil)
			mark(t, led, ledger.BackfillMark{Kind: tc.kind, StatementID: feb})
			g := guide(t, led, a, "2025-03-05")
			if g.Stopped != tc.want || g.Next != nil {
				t.Errorf("Stopped %q, Next %+v; want %q", g.Stopped, g.Next, tc.want)
			}
			wantMissing(t, g)

			jan := ledgertest.Statement(t, led, a.ID, "2025-01-01", "2025-01-31", nil)
			g = guide(t, led, a, "2025-03-05")
			if g.Stopped != NotStopped || g.Next == nil || g.First.ID != jan {
				t.Errorf("older statement added: Stopped %q, Next %+v", g.Stopped, g.Next)
			}
			wantMissing(t, g, gap("2024-12-01", "2024-12-31"))
		})
	}
}

func TestUnavailableStaysListed(t *testing.T) {
	led, a := stored(t, "", "2025-01-01", "2025-01-31", "2025-03-01", "2025-03-31")
	mark(t, led, ledger.BackfillMark{Kind: ledger.MarkUnavailable, From: d("2025-02-01"), To: d("2025-02-28")})
	mark(t, led, ledger.BackfillMark{Kind: ledger.MarkUnavailable, From: d("2024-06-01"), To: d("2024-06-30")})
	want := gap("2025-02-01", "2025-02-28")
	want.Unavailable = true
	wantMissing(t, guide(t, led, a, "2025-04-05"), want)
}

// TestRangeOverlapNoGap: overlapping downloads, one inside another, leave no
// gap: coverage runs to the latest To seen so far.
func TestRangeOverlapNoGap(t *testing.T) {
	led, a := stored(t, "", "2025-01-01", "2025-06-30", "2025-03-01", "2025-09-30",
		"2025-04-01", "2025-04-30", "2025-10-01", "2025-12-31")
	g := guide(t, led, a, "2026-01-15")
	if g.Cadence != Range {
		t.Errorf("Cadence = %v, want Range", g.Cadence)
	}
	wantMissing(t, g)
}

// TestRangeGapListed: 3 uncovered days are not missing, 4 are, and so is
// the time from Start to the earliest statement.
func TestRangeGapListed(t *testing.T) {
	led, a := stored(t, "2024-12-01", "2025-01-01", "2025-06-30", "2025-07-04", "2025-12-31",
		"2026-01-05", "2026-06-30")
	wantMissing(t, guide(t, led, a, "2026-07-15"), gap("2024-12-01", "2024-12-31"), gap("2026-01-01", "2026-01-04"))
}

func TestRangeTrailingNotMarkable(t *testing.T) {
	led, a := stored(t, "", "2025-01-01", "2025-06-30")
	wantMissing(t, guide(t, led, a, "2025-07-31"))
	wantMissing(t, guide(t, led, a, "2025-08-01"), Missing{Period: Period{d("2025-07-01"), d("2025-08-01")}})
}

// TestCadence: a statement over 35 days, or one overlapping the previous by
// more than a shared boundary day, makes the account a range account.
func TestCadence(t *testing.T) {
	for _, tc := range []struct {
		name   string
		fromTo []string
		want   Cadence
	}{
		{"35 days", []string{"2025-01-01", "2025-02-04"}, Monthly},
		{"36 days", []string{"2025-01-01", "2025-02-05"}, Range},
		{"one shared boundary day", []string{"2025-01-05", "2025-02-05", "2025-02-05", "2025-03-05"}, Monthly},
		{"two days overlap", []string{"2025-01-05", "2025-02-05", "2025-02-04", "2025-03-05"}, Range},
	} {
		led, a := stored(t, "", tc.fromTo...)
		if g := guide(t, led, a, "2025-03-10"); g.Cadence != tc.want {
			t.Errorf("%s: Cadence = %v, want %v", tc.name, g.Cadence, tc.want)
		}
	}
}

// TestStartGrace: up to 3 uncovered days after Start are a shifted close
// date, not a missing period, as between statements.
func TestStartGrace(t *testing.T) {
	for _, tc := range []struct {
		name, start string
		stop        Stop
		missing     []Missing
	}{
		{"3 days before the earliest", "2025-01-02", AtStart, nil},
		{"4 days before the earliest", "2025-01-01", NotStopped, []Missing{gap("2024-12-05", "2025-01-04")}},
		{"3 days into the oldest period", "2024-12-02", NotStopped, []Missing{gap("2024-12-05", "2025-01-04")}},
		{"4 days into the oldest period", "2024-12-01", NotStopped, []Missing{gap("2024-11-05", "2024-12-04"), gap("2024-12-05", "2025-01-04")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			led, a := stored(t, tc.start, "2025-01-05", "2025-02-04")
			g := guide(t, led, a, "2025-02-10")
			if g.Stopped != tc.stop {
				t.Errorf("Stopped = %q, want %q", g.Stopped, tc.stop)
			}
			wantMissing(t, g, tc.missing...)
		})
	}
}

// TestExportedStopsAtAnchor: once exported, ingest refuses new rows before
// the first export's anchor, so the guide asks for nothing before it.
func TestExportedStopsAtAnchor(t *testing.T) {
	led, a := setup(t, statement.Chequing, "2024-10-01")
	ids := ledgertest.Store(t, led, d("2025-01-01"), ledgertest.Row{Account: a.ID, Date: "2025-01-01", Amount: 100, Desc: "SAMPLE"})
	ledgertest.Statement(t, led, a.ID, "2025-03-01", "2025-03-31", nil)
	if g := guide(t, led, a, "2025-05-08"); g.Stopped != NotStopped || len(g.Missing) == 0 {
		t.Fatalf("before export: Stopped %q, Missing %+v", g.Stopped, g.Missing)
	}
	if _, err := led.ConfirmBatch(a.ID, ids, nil, d("2025-03-01"), d("2025-05-01")); err != nil {
		t.Fatal(err)
	}
	g := guide(t, led, a, "2025-05-08")
	if g.Stopped != Exported || g.Next != nil || !g.Anchor.Equal(d("2025-03-01")) {
		t.Errorf("Stopped %q, Next %+v, Anchor %v", g.Stopped, g.Next, g.Anchor)
	}
	wantMissing(t, g, gap("2025-04-01", "2025-04-30"))
}
