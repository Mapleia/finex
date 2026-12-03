// Package statement defines what a parsed bank or card statement looks like
// (Statement, Txn, Kind, Proof) and the contract every format parser meets
// (Parser, Registry). It names no institution; parsers live in
// internal/parsers/.
package statement

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"time"

	"finex/internal/money"
)

// Kind is the type of account a statement belongs to.
type Kind string

// The account kinds finex handles.
const (
	Chequing      Kind = "chequing"
	Savings       Kind = "savings"
	Credit        Kind = "credit"
	Prepaid       Kind = "prepaid"
	Multicurrency Kind = "multicurrency"
	Investment    Kind = "investment"
	Mirrored      Kind = "mirrored"
)

// Proof says how strongly a format lets the engine check that its parsed
// rows are complete.
type Proof int

// The proof levels, from weakest to strongest guarantee in the format.
const (
	ProofNone      Proof = iota // no balances printed
	ProofTotals                 // total in and total out only
	ProofFinal                  // closing balance only
	ProofStatement              // opening and closing balance per statement
	ProofRunning                // a running balance on every row
)

// Confidence is how sure a parser is that a file is its format.
type Confidence int

// The confidence levels. Content means the file's text matched.
const (
	None    Confidence = iota // not this format
	Name                      // the file name looks right
	Content                   // the file's content is this format
)

// File is one dropped file. Text gives the file's PDF text for a pdftotext
// mode such as "-raw" or "-table".
type File struct {
	Name string
	Data []byte
	Text func(mode string) (string, error)
}

// NewFile builds a File whose Text calls pdf once per mode and remembers the
// result. A nil pdf makes Text return an error, for files that are not PDFs.
func NewFile(name string, data []byte, pdf func(data []byte, mode string) (string, error)) File {
	cache := map[string]string{}
	return File{
		Name: name,
		Data: data,
		Text: func(mode string) (string, error) {
			if s, ok := cache[mode]; ok {
				return s, nil
			}
			if pdf == nil {
				return "", errors.New("no PDF text extractor available")
			}
			s, err := pdf(data, mode)
			if err != nil {
				return "", err
			}
			cache[mode] = s
			return s, nil
		},
	}
}

// IsPDF reports whether the file starts with the PDF header.
func (f File) IsPDF() bool {
	return bytes.HasPrefix(f.Data, []byte("%PDF-"))
}

// Txn is one transaction row.
type Txn struct {
	Date, Posted    time.Time   // civil dates at UTC midnight; Posted may be zero
	Amount          money.Minor // positive = into the wallet
	Description     string
	SourceID        string      // "" = the format has no id; the ledger keys by (statement, position)
	ForeignAmount   money.Minor // printed magnitude, always positive; 0 when the row is not foreign
	ForeignCurrency string
	Rate            string       // as printed, with a leading "." written as "0."
	Balance         *money.Minor // running balance after this row, if printed
}

// SetForeign fills the row's foreign fields: the printed magnitude, its
// currency code, and the rate with a leading "." written as "0.".
func (t *Txn) SetForeign(currency string, amount money.Minor, rate string) {
	if strings.HasPrefix(rate, ".") {
		rate = "0" + rate
	}
	t.ForeignCurrency, t.ForeignAmount, t.Rate = currency, amount, rate
}

// Statement is one account's statement for one period.
type Statement struct {
	Account           string // identifier read from the file: card last four, balance id, account number
	Currency          string
	Kind              Kind
	From, To          time.Time
	Opening, Closing  *money.Minor
	TotalIn, TotalOut *money.Minor // for totals-only formats; TotalOut is positive
	IDMethod          string       // "content", "filename", or "" when the user must supply the account
	Txns              []Txn        // in statement order, oldest first
}

// Flow sums the rows into money in (positive) and money out (negative).
func (s Statement) Flow() (in, out money.Minor) {
	for _, t := range s.Txns {
		if t.Amount > 0 {
			in += t.Amount
		} else {
			out += t.Amount
		}
	}
	return in, out
}

// RowsSum is the net of all rows.
func (s Statement) RowsSum() money.Minor {
	in, out := s.Flow()
	return in + out
}

// Parser is one supported (institution, format) pair.
type Parser struct {
	ID, Institution, Format string // for example "rbc-visa-pdf", "RBC", "PDF"
	Kinds                   []Kind
	Proof                   Proof
	// SharedIDs is true when the two sides of a transfer between two of this
	// format's accounts carry the same SourceID, apart from a "/in" or "/out"
	// suffix. Pairing links such rows by that id.
	SharedIDs bool
	Detect    func(File) Confidence
	Parse     func(File) ([]Statement, error)
	// Reject is optional. It returns a hint when the file is a wrong export
	// from this parser's institution, and "" otherwise.
	Reject func(File) string
}

// UnsupportedError means no parser recognised the file. Hint, when set, tells
// the user what to download instead.
type UnsupportedError struct{ Hint string }

func (e *UnsupportedError) Error() string {
	if e.Hint == "" {
		return "unsupported file"
	}
	return fmt.Sprintf("unsupported file: %s", e.Hint)
}

// ErrAmbiguous means two or more parsers claim a file with equal confidence.
var ErrAmbiguous = errors.New("more than one parser claims this file")
