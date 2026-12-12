// Package backfill guides filling in an account's statement history: which
// statement to fetch next and which are missing. The guide is derived from
// the stored statements on every call; only the user's marks are stored.
package backfill

import (
	"iter"
	"slices"
	"time"

	"finex/internal/ledger"
	"finex/internal/statement"
)

// The guide's tolerances; docs/changelog/backfill.md gives the reasons.
const (
	monthlyMaxDays = 35 // a statement spanning this many days or fewer counts as monthly
	graceDays      = 3  // a gap this short or shorter is a shifted close date, not a missing statement
	dueDays        = 7  // a monthly period is missing once this many days past its To
	rangeDueDays   = 31 // a range account's tail is missing once its newest To is more than this before today
)

// Cadence is how an account's statements are cut.
type Cadence int

// The cadences.
const (
	Monthly Cadence = iota // statements don't overlap and each spans 35 days or fewer
	Range                  // anything else: downloads of a chosen date range
)

// Period is a span of days, both ends included.
type Period struct{ From, To time.Time }

// Missing is a period no stored statement covers.
type Missing struct {
	Period
	Unavailable bool // the user marked it
	Markable    bool // false only for a range wallet's open-ended entry up to today
}

// Next is the prompt to fetch the statement before the earliest one (Guide.First). It exists only for an account with a Start date.
type Next struct {
	Before     time.Time // fetch a statement (or range) ending about this day: First.From - 1 day
	OfferFirst bool      // First's Opening is printed and is 0
}

// Stop says why the guide asks for nothing older.
type Stop string

// The reasons to stop going back.
const (
	NotStopped     Stop = ""
	AtStart        Stop = "start"    // the earliest statement starts on or before the account's Start
	FirstStatement Stop = "first"    // the user marked the earliest statement the account's first
	NothingOlder   Stop = "no-older" // the user marked that the bank has nothing older
	Exported       Stop = "exported" // the account is exported and the earliest From is on or before the first export's anchor
)

// Guide is an account's backfill state.
type Guide struct {
	Cadence Cadence
	First   ledger.Statement // the earliest statement; zero when there are none
	Anchor  time.Time        // the first export's anchor; zero when not exported
	Next    *Next            // nil when there are no statements, the account has no Start, or the guide is stopped
	Stopped Stop
	Missing []Missing // oldest first
}

// For returns account a's guide as of today. A mirrored account, or one with
// no statements, gets a zero Guide.
func For(led *ledger.Ledger, a ledger.Account, today time.Time) (Guide, error) {
	if a.Kind == statement.Mirrored {
		return Guide{}, nil
	}
	sts, err := led.Statements(a.ID)
	if err != nil || len(sts) == 0 {
		return Guide{}, err
	}
	marks, err := led.BackfillMarks(a.ID)
	if err != nil {
		return Guide{}, err
	}
	anchor, _, err := led.ExportAnchor(a.ID)
	if err != nil {
		return Guide{}, err
	}
	today = time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	first := sts[0]
	g := Guide{Cadence: cadence(sts), First: first, Anchor: anchor, Stopped: stopped(a, first, anchor, marks)}
	start := a.Start // periods before the earliest are listed only while going back
	switch {
	case g.Stopped != NotStopped:
		start = time.Time{}
	case !start.IsZero(): // with no Start there is nothing to go back to
		g.Next = &Next{Before: addDays(first.From, -1), OfferFirst: first.Opening != nil && *first.Opening == 0}
	}
	if g.Cadence == Monthly {
		g.Missing = monthly(sts, start, today)
	} else {
		g.Missing = ranged(sts, start, today)
	}
	// Ingest refuses new rows before the first export's anchor, so a period
	// ending before it can't be filled.
	g.Missing = slices.DeleteFunc(g.Missing, func(m Missing) bool { return m.To.Before(anchor) })
	for i, m := range g.Missing {
		g.Missing[i].Unavailable = hasMark(marks, ledger.MarkUnavailable, 0, m.Period)
	}
	return g, nil
}

// hasMark reports whether marks holds a mark of this kind for statement id
// (0 for none) and period p (zero for none). Dates compare as instants.
func hasMark(marks []ledger.BackfillMark, kind ledger.MarkKind, id int64, p Period) bool {
	return slices.ContainsFunc(marks, func(m ledger.BackfillMark) bool {
		return m.Kind == kind && m.StatementID == id && m.From.Equal(p.From) && m.To.Equal(p.To)
	})
}

// cadence is Monthly when, in From order, each statement starts on or after
// the previous one's last day and spans monthlyMaxDays or fewer.
func cadence(sts []ledger.Statement) Cadence {
	for i, s := range sts {
		if s.To.After(addDays(s.From, monthlyMaxDays-1)) || i > 0 && s.From.Before(sts[i-1].To) {
			return Range
		}
	}
	return Monthly
}

// stopped says why the guide stops before first, the earliest statement.
// anchor is the first export's, zero when not exported. A mark on any other
// statement counts for nothing. Start counts as reached up to graceDays early.
func stopped(a ledger.Account, first ledger.Statement, anchor time.Time, marks []ledger.BackfillMark) Stop {
	switch {
	case hasMark(marks, ledger.MarkFirst, first.ID, Period{}):
		return FirstStatement
	case hasMark(marks, ledger.MarkNoOlder, first.ID, Period{}):
		return NothingOlder
	case !anchor.IsZero() && !first.From.After(anchor):
		return Exported
	case !a.Start.IsZero() && !first.From.After(addDays(a.Start, graceDays)):
		return AtStart
	}
	return NotStopped
}

// monthly lists the expected monthly periods not stored: those from start (if
// set) to the earliest statement, those between stored statements, and those
// after the newest that are dueDays past their To. A period leaving graceDays
// or fewer uncovered after start is not listed.
func monthly(sts []ledger.Statement, start, today time.Time) []Missing {
	var out []Missing
	if !start.IsZero() {
		for p := range back(sts[0].From) {
			if p.To.Before(addDays(start, graceDays)) {
				break
			}
			out = append(out, Missing{Period: p, Markable: true})
		}
		slices.Reverse(out)
	}
	for i := 1; i < len(sts); i++ {
		next, n := sts[i].From, len(out)
		for p := range ahead(sts[i-1].To) {
			if p.From.After(addDays(next, -graceDays-1)) {
				break
			}
			out = append(out, Missing{Period: p, Markable: true})
		}
		if len(out) > n {
			out[len(out)-1].To = addDays(next, -1)
		}
	}
	for p := range ahead(sts[len(sts)-1].To) {
		if addDays(p.To, dueDays).After(today) {
			break
		}
		out = append(out, Missing{Period: p, Markable: true})
	}
	return out
}

// ranged lists what range statements leave uncovered: start (if set) to the
// earliest statement, gaps of more than graceDays, and the time up to today
// once the newest To is more than rangeDueDays old. That last one ends today,
// so it moves daily and can't be marked.
func ranged(sts []ledger.Statement, start, today time.Time) []Missing {
	var out []Missing
	if !start.IsZero() {
		out = append(out, Missing{Period: Period{start, addDays(sts[0].From, -1)}, Markable: true})
	}
	covered := sts[0].To
	for _, s := range sts[1:] {
		if s.From.After(addDays(covered, graceDays+1)) {
			out = append(out, Missing{Period: Period{addDays(covered, 1), addDays(s.From, -1)}, Markable: true})
		}
		if s.To.After(covered) {
			covered = s.To
		}
	}
	if today.After(addDays(covered, rangeDueDays)) {
		out = append(out, Missing{Period: Period{addDays(covered, 1), today}})
	}
	return out
}

// ahead yields the monthly periods after one ending on end. Each ends on
// end's day of the month, clamped to the month's length; an end on its
// month's last day anchors to the month end, so Feb 28 is followed by Mar 31.
func ahead(end time.Time) iter.Seq[Period] {
	anchor := end.Day()
	if addDays(end, 1).Day() == 1 {
		anchor = 31
	}
	return func(yield func(Period) bool) {
		from := addDays(end, 1)
		for k := 1; ; k++ {
			p := Period{from, monthDay(end, k, anchor)}
			if !yield(p) {
				return
			}
			from = addDays(p.To, 1)
		}
	}
}

// back yields the monthly periods before one starting on start, newest
// first. Each starts on start's day of the month, clamped.
func back(start time.Time) iter.Seq[Period] {
	return func(yield func(Period) bool) {
		to := addDays(start, -1)
		for k := 1; ; k++ {
			p := Period{monthDay(start, -k, start.Day()), to}
			if !yield(p) {
				return
			}
			to = addDays(p.From, -1)
		}
	}
}

// monthDay returns day d of the month months after t's, clamped to that
// month's length.
func monthDay(t time.Time, months, d int) time.Time {
	m := t.Month() + time.Month(months)
	last := time.Date(t.Year(), m+1, 0, 0, 0, 0, 0, time.UTC).Day()
	return time.Date(t.Year(), m, min(d, last), 0, 0, 0, 0, time.UTC)
}

func addDays(t time.Time, n int) time.Time { return t.AddDate(0, 0, n) }
