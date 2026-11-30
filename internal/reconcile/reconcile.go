// Package reconcile checks that parsed statements add up: that a statement's
// rows explain its balances, and that one statement's closing balance is the
// next one's opening balance. It reports problems as plain sentences and
// never changes a statement.
package reconcile

import (
	"fmt"
	"time"

	"finex/internal/money"
	"finex/internal/statement"
)

// Check tests a statement against the proof its format supports. It returns
// one plain sentence per problem found, or nil when everything adds up.
// ProofFinal is checked as ProofStatement, but its parser derives Opening
// from Closing less the rows, so only a missing balance can fail; the sum
// holds by construction. ProofNone gives nothing to test here.
func Check(st statement.Statement, proof statement.Proof) []string {
	decimals := 2 // unknown or empty currency
	if d, err := money.DecimalsOf(st.Currency); err == nil {
		decimals = d
	}
	switch proof {
	case statement.ProofStatement, statement.ProofFinal:
		return checkStatement(st, decimals)
	case statement.ProofRunning:
		return checkRunning(st, decimals)
	case statement.ProofTotals:
		return checkTotals(st, decimals)
	}
	return nil
}

// checkStatement proves opening + rows = closing.
func checkStatement(st statement.Statement, decimals int) []string {
	if st.Opening == nil || st.Closing == nil {
		return []string{"The statement is missing its opening or closing balance, so it can't be checked."}
	}
	rows := st.RowsSum()
	got := *st.Opening + rows
	if got == *st.Closing {
		return nil
	}
	return []string{fmt.Sprintf("opening %s + rows %s = %s, statement says %s",
		money.Format(*st.Opening, decimals), money.Format(rows, decimals),
		money.Format(got, decimals), money.Format(*st.Closing, decimals))}
}

// checkRunning proves every row's printed balance follows from the one before.
// With no opening balance the first row's printed balance seeds the running
// balance. The last balance is also compared with Closing when it is set, and
// a statement with nothing to compare is itself a problem. After a mismatch the printed balance is trusted again, so one bad
// row is reported once.
func checkRunning(st statement.Statement, decimals int) []string {
	var problems []string
	var bal money.Minor
	seeded := st.Opening != nil
	if seeded {
		bal = *st.Opening
	}
	checked := 0 // balances actually compared, so "no problems" can't mean "nothing tested"
	for _, t := range st.Txns {
		if !seeded {
			if t.Balance != nil {
				bal, seeded = *t.Balance, true
			}
			continue
		}
		bal += t.Amount
		if t.Balance == nil {
			continue
		}
		checked++
		if bal != *t.Balance {
			problems = append(problems, fmt.Sprintf("On %s, \"%s\": the balance after this row should be %s, but the statement says %s.",
				t.Date.Format("2006-01-02"), t.Description, money.Format(bal, decimals), money.Format(*t.Balance, decimals)))
			bal = *t.Balance
		}
	}
	if seeded && st.Closing != nil {
		checked++
		if bal != *st.Closing {
			problems = append(problems, fmt.Sprintf("The last row leaves a balance of %s, but the statement closes at %s.",
				money.Format(bal, decimals), money.Format(*st.Closing, decimals)))
		}
	}
	if checked == 0 {
		return []string{"The statement has no balances to check the rows against, so it can't be checked."}
	}
	return problems
}

// checkTotals proves the rows' credits and debits match the printed totals.
// A missing total is a problem, not a pass.
func checkTotals(st statement.Statement, decimals int) []string {
	in, out := st.Flow()
	out = -out // TotalOut is positive
	var problems []string
	switch {
	case st.TotalIn == nil:
		problems = append(problems, "The statement's total in wasn't found, so it can't be checked.")
	case in != *st.TotalIn:
		problems = append(problems, fmt.Sprintf("The rows add up to %s in, but the statement says %s in.",
			money.Format(in, decimals), money.Format(*st.TotalIn, decimals)))
	}
	switch {
	case st.TotalOut == nil:
		problems = append(problems, "The statement's total out wasn't found, so it can't be checked.")
	case out != *st.TotalOut:
		problems = append(problems, fmt.Sprintf("The rows add up to %s out, but the statement says %s out.",
			money.Format(out, decimals), money.Format(*st.TotalOut, decimals)))
	}
	return problems
}

// Link is one statement's period and balances, for chaining statements of
// the same account. A nil balance means the statement doesn't print it.
type Link struct {
	From, To         time.Time
	Opening, Closing *money.Minor
}

// Break is a place where a statement's opening balance is not the previous
// statement's closing balance: Links[Index].Opening is Got, and Want was
// Links[Index-1].Closing.
type Break struct {
	Index     int
	Want, Got money.Minor
}

// Comparable reports whether Chain checks cur against prev: their periods do
// not overlap (range exports such as Wise do) and both balances are present.
func Comparable(prev, cur Link) bool {
	return cur.From.After(prev.To) && prev.Closing != nil && cur.Opening != nil
}

// Chain checks that each link opens where the one before it closed. Links
// must be sorted by From. A link that is not Comparable with the one before
// it is skipped.
func Chain(links []Link) []Break {
	var breaks []Break
	for i := 1; i < len(links); i++ {
		prev, cur := links[i-1], links[i]
		if !Comparable(prev, cur) {
			continue
		}
		if *cur.Opening != *prev.Closing {
			breaks = append(breaks, Break{Index: i, Want: *prev.Closing, Got: *cur.Opening})
		}
	}
	return breaks
}
