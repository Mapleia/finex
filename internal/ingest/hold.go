package ingest

import (
	"slices"
	"time"

	"finex/internal/ledger"
	"finex/internal/statement"
)

// Span is the period of a statement waiting in the files list, and the
// account it is for. Both days count.
type Span struct {
	AccountID string
	From, To  time.Time
}

// Hold returns why p must wait for the user instead of being committed
// without a click, or "" when every statement in it passes every rule. The
// reason is the first one found, taking the statements in order. waiting
// holds the periods of the other files in the list.
//
// Hold revises p first, so p's own Problems, Refused and Known count for
// nothing. A preview Commit would refuse outright (a duplicate, or a file that
// couldn't be read) is an error.
func Hold(reg *statement.Registry, led *ledger.Ledger, p Preview, waiting []Span) (string, error) {
	p = Revise(reg, led, p)
	if err := unusable(p); err != nil {
		return "", err
	}
	parser, _ := reg.ByID(p.ParserID) // Revise found it
	accounts, err := led.Accounts()
	if err != nil {
		return "", err
	}
	if len(p.Statements) == 0 {
		return "it has no transactions", nil
	}
	waiting = slices.Clone(waiting)
	for _, pl := range p.Statements {
		st := pl.St
		_, auto := match(accounts, p.ParserID, st)
		switch {
		case len(st.Txns) == 0 && !st.NoActivity:
			return "it has no transactions", nil
		case auto == "" || pl.AccountID != auto:
			return "finex can't tell which wallet it belongs to", nil
		case pl.NeedsPeriod || st.From.IsZero() || st.To.IsZero() || day(st.To) < day(st.From):
			return "the file doesn't give its dates", nil
		case pl.Refused != "":
			return "a statement in it can't be added", nil
		case st.Opening == nil || st.Closing == nil || !provable(parser.Proof, len(st.Txns)):
			return "the bank printed no balances to check it against", nil
		case len(pl.Problems) > 0:
			return "its balances don't add up", nil
		}
		stored, err := led.Statements(auto)
		if err != nil {
			return "", err
		}
		if slices.ContainsFunc(stored, func(s ledger.Statement) bool { return overlaps(s.From, s.To, st.From, st.To) }) {
			return "its dates overlap a statement already in this wallet", nil
		}
		if slices.ContainsFunc(waiting, func(s Span) bool { return s.AccountID == auto && overlaps(s.From, s.To, st.From, st.To) }) {
			return "its dates overlap another file waiting in the list", nil
		}
		if len(st.Txns) == 0 {
			if !followsLast(stored, st) {
				return "it has no transactions, and doesn't open on this wallet's last closing balance", nil
			}
		} else if pl.Known == len(st.Txns) {
			return "all its rows are already in this wallet", nil
		}
		waiting = append(waiting, Span{AccountID: auto, From: st.From, To: st.To}) // the file's later statements mustn't overlap this one
	}
	return "", nil
}

// followsLast reports whether st starts after the last of the wallet's stored
// statements, ordered by From, and opens on its closing balance.
func followsLast(stored []ledger.Statement, st statement.Statement) bool {
	if len(stored) == 0 {
		return false
	}
	last := stored[len(stored)-1]
	return day(last.To) < day(st.From) && last.Closing != nil && *last.Closing == *st.Opening
}

// provable reports whether reconcile.Check can fail for a statement of that
// many rows. ProofNone checks nothing, ProofFinal's opening is worked out from
// its closing, and a ProofRunning parser may work both out from the rows'
// balances, which leaves nothing to check when there is one row.
func provable(proof statement.Proof, rows int) bool {
	return proof == statement.ProofStatement || proof == statement.ProofRunning && rows > 1
}
