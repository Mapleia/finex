package statement

import (
	"fmt"

	"finex/internal/money"
)

// Reading is one way to read a printed row: its signed amount and the balance
// after it, nil when the row prints none.
type Reading struct {
	Amount  money.Minor
	Balance *money.Minor
}

// ReadingError says which row keeps ReadRows from a single answer.
type ReadingError struct {
	// Row is the index of the row whose balance doesn't follow, or of the one
	// up to which the rows can't be told apart. It is the number of rows when
	// they don't lead to the closing balance.
	Row int
	// Ambiguous means more than one reading fits, or too many to follow.
	Ambiguous bool
}

// Error names the row by its number, counting from 1.
func (e *ReadingError) Error() string {
	if e.Ambiguous {
		return fmt.Sprintf("the rows up to row %d read more than one way", e.Row+1)
	}
	return fmt.Sprintf("row %d doesn't follow the balances", e.Row+1)
}

// maxPaths bounds the balances ReadRows follows at once. Rows with no printed
// balance can double them each time.
const maxPaths = 1 << 16

// path is one way of reading the rows so far, as a list from the last row
// back. met is the first row at which it and a path with other amounts came to
// the same balance, or the number of rows.
type path struct {
	prev   *path
	amount money.Minor
	met    int
}

// ReadRows picks one reading of each row so that the rows lead from opening to
// closing through every printed balance, and returns their amounts. It follows
// every path at once, keyed by balance, so a later balance can decide an
// earlier row. An error is always a *ReadingError: no path fits, or more than
// one does.
func ReadRows(opening, closing money.Minor, rows [][]Reading) ([]money.Minor, error) {
	paths := map[money.Minor]*path{opening: {met: len(rows)}}
	for i, readings := range rows {
		next := map[money.Minor]*path{}
		for prev, p := range paths {
			for _, r := range readings {
				bal := prev + r.Amount
				if r.Balance != nil && *r.Balance != bal {
					continue
				}
				met := p.met
				if old := next[bal]; old != nil {
					if old.prev == p {
						continue // the same amount again
					}
					met = min(met, old.met, i)
				}
				next[bal] = &path{prev: p, amount: r.Amount, met: met}
			}
		}
		switch {
		case len(next) == 0:
			return nil, &ReadingError{Row: i}
		case len(next) > maxPaths:
			return nil, &ReadingError{Row: i, Ambiguous: true}
		}
		paths = next
	}
	p := paths[closing]
	switch {
	case p == nil:
		return nil, &ReadingError{Row: len(rows)}
	case p.met < len(rows):
		return nil, &ReadingError{Row: p.met, Ambiguous: true}
	}
	amounts := make([]money.Minor, len(rows))
	for i := len(rows) - 1; i >= 0; i-- {
		amounts[i], p = p.amount, p.prev
	}
	return amounts, nil
}
