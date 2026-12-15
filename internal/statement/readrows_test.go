package statement

import (
	"errors"
	"slices"
	"testing"

	"finex/internal/money"
)

// unsigned returns the two readings of an amount printed without a sign.
func unsigned(amount money.Minor, balance *money.Minor) []Reading {
	return []Reading{{amount, balance}, {-amount, balance}}
}

func TestReadRows(t *testing.T) {
	at := func(m money.Minor) *money.Minor { return &m }
	// 1, 2, 4... gives every row a new set of balances, so nothing merges.
	var doubling [][]Reading
	for i := range 62 {
		doubling = append(doubling, unsigned(1<<i, nil))
	}
	for _, tc := range []struct {
		name             string
		opening, closing money.Minor
		rows             [][]Reading
		want             []money.Minor
		err              *ReadingError
	}{
		{"no rows", 100, 100, nil, nil, nil},
		{"closing decides", 100, 80, [][]Reading{unsigned(50, nil), unsigned(70, nil)}, []money.Minor{50, -70}, nil},
		{"printed balance decides", 100, 100, [][]Reading{unsigned(50, at(150)), unsigned(50, nil)}, []money.Minor{50, -50}, nil},
		{"zero reads one way", 100, 100, [][]Reading{unsigned(0, nil)}, []money.Minor{0}, nil},
		{"swapped pair", 100, 110, [][]Reading{unsigned(50, nil), unsigned(50, at(100)), unsigned(10, nil)}, nil, &ReadingError{Row: 1, Ambiguous: true}},
		{"balance doesn't follow", 100, 110, [][]Reading{unsigned(10, at(110)), unsigned(5, at(120))}, nil, &ReadingError{Row: 1}},
		{"closing not reached", 100, 111, [][]Reading{unsigned(10, at(110))}, nil, &ReadingError{Row: 1}},
		{"too many to follow", 0, 1, doubling, nil, &ReadingError{Row: 16, Ambiguous: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ReadRows(tc.opening, tc.closing, tc.rows)
			if tc.err == nil {
				if err != nil || !slices.Equal(got, tc.want) {
					t.Fatalf("ReadRows = %v, %v; want %v", got, err, tc.want)
				}
				return
			}
			var re *ReadingError
			if !errors.As(err, &re) || *re != *tc.err {
				t.Fatalf("ReadRows = %v, %+v; want %+v", got, err, tc.err)
			}
		})
	}
}
