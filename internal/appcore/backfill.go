package appcore

import (
	"errors"
	"fmt"
	"time"

	"finex/internal/backfill"
	"finex/internal/ledger"
	"finex/internal/statement"
)

// BackfillView is a wallet's backfill guide as the wallet view shows it.
type BackfillView struct {
	Next         string // the one-line prompt or stop sentence; "" for a mirrored wallet
	StatementID  int64  // the earliest statement, 0 when none
	OfferFirst   bool   // show "Yes, this is the start" / "No, keep going back"
	OfferNoOlder bool   // show "The bank has nothing older"; true whenever Next is a prompt
	CanResume    bool   // stopped by a first/no-older mark: show "Keep going back"
	Missing      []MissingView
}

// MissingView is a period no stored statement covers.
type MissingView struct {
	From, To              string // YYYY-MM-DD
	Unavailable, Markable bool
}

// backfillState returns the account's guide as of now and its earliest
// statement (zero when there is none). The caller holds c.mu.
func (c *Core) backfillState(a ledger.Account) (backfill.Guide, ledger.Statement, error) {
	g, err := backfill.For(c.led, a, c.cfg.Now())
	if err != nil {
		return g, ledger.Statement{}, err
	}
	sts, err := c.led.Statements(a.ID)
	if err != nil || len(sts) == 0 {
		return g, ledger.Statement{}, err
	}
	return g, sts[0], nil
}

// backfillView is the page's form of the account's guide.
func (c *Core) backfillView(a ledger.Account) (BackfillView, error) {
	v := BackfillView{Missing: []MissingView{}}
	g, first, err := c.backfillState(a)
	if err != nil || a.Kind == statement.Mirrored {
		return v, err
	}
	v.Next = backfillText(g, a.Start, first.From)
	v.StatementID = first.ID
	if g.Next != nil {
		v.OfferFirst, v.OfferNoOlder = g.Next.OfferFirst, true
	}
	v.CanResume = stoppedByMark(g)
	for _, m := range g.Missing {
		v.Missing = append(v.Missing, MissingView{day(m.From), day(m.To), m.Unavailable, m.Markable})
	}
	return v, nil
}

// backfillText is the guide's one line: the prompt for the statement before
// the earliest, or why the guide stops. start is the account's Start and
// first the earliest statement's From (zero when there is none).
func backfillText(g backfill.Guide, start, first time.Time) string {
	switch {
	case g.Next != nil && g.Cadence == backfill.Range:
		return fmt.Sprintf("Earliest so far starts %s. Add a download ending about %s.", day(g.Next.Earliest.From), day(g.Next.Before))
	case g.Next != nil:
		return fmt.Sprintf("Earliest so far covers %s to %s. Add the statement before it, ending about %s.",
			day(g.Next.Earliest.From), day(g.Next.Earliest.To), day(g.Next.Before))
	case g.Stopped == backfill.AtStart:
		return "Complete back to the start date, " + day(start) + "."
	case g.Stopped == backfill.FirstStatement:
		return "Complete: " + day(first) + " is the first statement."
	case g.Stopped == backfill.NothingOlder:
		return "Complete: the bank has nothing older than " + day(first) + "."
	}
	return "No statements yet."
}

// stoppedByMark reports whether the user's first or no-older mark stops g.
func stoppedByMark(g backfill.Guide) bool {
	return g.Stopped == backfill.FirstStatement || g.Stopped == backfill.NothingOlder
}

// backfillWrite runs write in one transaction with the account and its
// freshly computed guide. An error means nothing was stored.
func (c *Core) backfillWrite(step, accountID string, write func(a ledger.Account, g backfill.Guide, first ledger.Statement) error) error {
	return callErr(c, step, func() error {
		return c.atomic(func() error {
			a, err := c.walletsAccount(accountID)
			if err != nil {
				return err
			}
			g, first, err := c.backfillState(a)
			if err != nil {
				return err
			}
			return write(a, g, first)
		})
	})
}

// markEarliest stores kind on statement id, which must be the guide's
// earliest, still being asked for. first also needs a printed $0.00 opening.
func (c *Core) markEarliest(step, accountID string, id int64, kind ledger.MarkKind) error {
	return c.backfillWrite(step, accountID, func(a ledger.Account, g backfill.Guide, _ ledger.Statement) error {
		if g.Next == nil || g.Next.StatementID != id {
			return errors.New("That statement is no longer the earliest one being asked for.")
		}
		if kind == ledger.MarkFirst && !g.Next.OfferFirst {
			return errors.New("That statement doesn't print a $0.00 opening balance.")
		}
		return c.led.AddBackfillMark(a.ID, ledger.BackfillMark{Kind: kind, StatementID: id})
	})
}

// MarkFirstStatement records that the earliest statement is the account's
// first since it opened. It needs a printed $0.00 opening.
func (c *Core) MarkFirstStatement(accountID string, statementID int64) error {
	return c.markEarliest("mark first statement", accountID, statementID, ledger.MarkFirst)
}

// MarkNothingOlder records that the bank has nothing older than the earliest statement.
func (c *Core) MarkNothingOlder(accountID string, statementID int64) error {
	return c.markEarliest("mark nothing older", accountID, statementID, ledger.MarkNoOlder)
}

// ResumeBackfill removes the first or no-older mark that stops the guide.
func (c *Core) ResumeBackfill(accountID string) error {
	return c.backfillWrite("resume backfill", accountID, func(a ledger.Account, g backfill.Guide, first ledger.Statement) error {
		if !stoppedByMark(g) {
			return errors.New("Going back wasn't stopped by a mark.")
		}
		kind := ledger.MarkFirst
		if g.Stopped == backfill.NothingOlder {
			kind = ledger.MarkNoOlder
		}
		return c.led.RemoveBackfillMark(a.ID, ledger.BackfillMark{Kind: kind, StatementID: first.ID})
	})
}

// MarkUnavailable records that a missing period can't be had from the bank.
func (c *Core) MarkUnavailable(accountID, from, to string) error {
	return c.markPeriod("mark unavailable", accountID, from, to, false)
}

// UnmarkUnavailable removes the unavailable mark from a missing period.
func (c *Core) UnmarkUnavailable(accountID, from, to string) error {
	return c.markPeriod("unmark unavailable", accountID, from, to, true)
}

// markPeriod adds or, with undo, removes an unavailable mark. The period
// must be one the guide lists as markable and not yet in the wanted state.
func (c *Core) markPeriod(step, accountID, from, to string, undo bool) error {
	return c.backfillWrite(step, accountID, func(a ledger.Account, g backfill.Guide, _ ledger.Statement) error {
		f, err1 := time.Parse(time.DateOnly, from)
		t, err2 := time.Parse(time.DateOnly, to)
		if err := errors.Join(err1, err2); err != nil {
			return errors.New("That period's dates aren't valid.")
		}
		for _, m := range g.Missing {
			if !m.From.Equal(f) || !m.To.Equal(t) {
				continue
			}
			if !m.Markable {
				return errors.New("That period runs up to today, so it can't be marked.")
			}
			if m.Unavailable != undo {
				return errors.New("That period is already in that state.")
			}
			mark := ledger.BackfillMark{Kind: ledger.MarkUnavailable, From: f, To: t}
			if undo {
				return c.led.RemoveBackfillMark(a.ID, mark)
			}
			return c.led.AddBackfillMark(a.ID, mark)
		}
		return errors.New("That period isn't missing any more.")
	})
}
