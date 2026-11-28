// Package simplii parses Simplii Financial chequing and high interest savings
// statements downloaded as PDF, working from pdftotext's -raw text.
package simplii

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"finex/internal/money"
	"finex/internal/statement"
)

// kinds maps the statement's first line, lowercased, to its account kind.
// The first line may continue after these words (for example "estatement").
var kinds = []struct {
	prefix string
	kind   statement.Kind
}{
	{"your no fee chequing account", statement.Chequing},
	{"your high interest savings account", statement.Savings},
}

var (
	periodRe = regexp.MustCompile(`(?i)statement period: ([A-Za-z]+ \d{1,2}, \d{4}) - ([A-Za-z]+ \d{1,2}, \d{4})`)
	// accountRe takes only digits up to the end of the line, so a split
	// number is refused instead of cut short.
	accountRe = regexp.MustCompile(`(?im)account number: (\d+)\r?$`)
	// openingRe may follow a row's dates (assumed).
	openingRe = regexp.MustCompile(`^(?:[A-Za-z]{3} \d{1,2} ){0,2}BALANCE FORWARD (` + token + `)$`)
	// closingRe is the label that ends the rows (assumed: case-insensitive).
	closingRe = regexp.MustCompile(`(?i)^closing balance (` + token + `)$`)
	// rowRe is a row's first line: transaction date, effective date, the
	// rest (assumed: "Mon DD Mon DD").
	rowRe   = regexp.MustCompile(`^([A-Za-z]{3}) (\d{1,2}) ([A-Za-z]{3}) (\d{1,2}) (.+)$`)
	tokenRe = regexp.MustCompile(`^` + token + `$`)
)

// token is one unsigned money amount as printed, such as 1,234.56.
const token = `\d{1,3}(?:,\d{3})*\.\d{2}`

// Parser returns the Simplii chequing and savings PDF parser.
func Parser() statement.Parser {
	return statement.Parser{
		ID:          "simplii-bank-pdf",
		Institution: "Simplii",
		Format:      "PDF",
		Kinds:       []statement.Kind{statement.Chequing, statement.Savings},
		Proof:       statement.ProofRunning,
		Detect:      detect,
		Parse:       parse,
	}
}

func detect(f statement.File) statement.Confidence {
	if !bytes.HasPrefix(f.Data, []byte("%PDF-")) {
		return statement.None
	}
	text, err := f.Text("-raw")
	if err != nil {
		return statement.None
	}
	if _, ok := kindOf(text); ok && periodRe.MatchString(text) {
		return statement.Content
	}
	return statement.None
}

// kindOf reads the account kind from the first non-empty line.
func kindOf(text string) (statement.Kind, bool) {
	for line := range strings.Lines(text) {
		line = strings.ToLower(strings.TrimSpace(line))
		if line == "" {
			continue
		}
		for _, k := range kinds {
			if strings.HasPrefix(line, k.prefix) {
				return k.kind, true
			}
		}
		return "", false
	}
	return "", false
}

func parse(f statement.File) ([]statement.Statement, error) {
	text, err := f.Text("-raw")
	if err != nil {
		return nil, err
	}
	kind, ok := kindOf(text)
	if !ok {
		return nil, errors.New("simplii: first line names no known account type")
	}
	st := statement.Statement{Currency: "CAD", Kind: kind, IDMethod: "content"}

	m := accountRe.FindStringSubmatch(text)
	if m == nil {
		return nil, errors.New("simplii: no account number line")
	}
	st.Account = m[1]

	m = periodRe.FindStringSubmatch(text)
	if m == nil {
		return nil, errors.New("simplii: no statement period line")
	}
	if st.From, err = time.Parse("January 2, 2006", m[1]); err != nil {
		return nil, fmt.Errorf("simplii: bad statement period: %w", err)
	}
	if st.To, err = time.Parse("January 2, 2006", m[2]); err != nil {
		return nil, fmt.Errorf("simplii: bad statement period: %w", err)
	}

	opening, closing, rs, err := scan(text, st.To)
	if err != nil {
		return nil, err
	}
	st.Opening, st.Closing = &opening, &closing
	if st.Txns, err = read(opening, closing, rs); err != nil {
		return nil, err
	}
	return []statement.Statement{st}, nil
}

// row is one transaction as printed: its two money tokens are an amount and
// the balance after it, in an order the text does not fix.
type row struct {
	tx     statement.Txn
	tokens []money.Minor
}

// scan walks the lines from BALANCE FORWARD to closing balance. A row starts
// at a dated line and takes the money tokens at its end and on the
// token-only lines after it. Other lines (page headers, column titles,
// totals) are skipped: a dropped row cannot pass, since the balances would
// not chain.
func scan(text string, to time.Time) (opening, closing money.Minor, rows []row, err error) {
	open, done := false, false
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if m := openingRe.FindStringSubmatch(line); m != nil && !open {
			if opening, err = money.Parse(m[1], 2); err != nil {
				return 0, 0, nil, err
			}
			open = true
			continue
		}
		m := rowRe.FindStringSubmatch(line)
		if !open {
			if m != nil {
				return 0, 0, nil, fmt.Errorf("simplii: row %q comes before BALANCE FORWARD", line)
			}
			continue
		}
		if c := closingRe.FindStringSubmatch(line); c != nil {
			if closing, err = money.Parse(c[1], 2); err != nil {
				return 0, 0, nil, err
			}
			done = true
			break
		}
		switch {
		case m != nil:
			if err := checkLast(rows); err != nil {
				return 0, 0, nil, err
			}
			r, err := startRow(m, to)
			if err != nil {
				return 0, 0, nil, err
			}
			rows = append(rows, r)
		case len(rows) > 0 && tokenLine(line):
			for _, tok := range strings.Fields(line) {
				v, err := money.Parse(tok, 2)
				if err != nil {
					return 0, 0, nil, err
				}
				rows[len(rows)-1].tokens = append(rows[len(rows)-1].tokens, v)
			}
		}
	}
	switch {
	case !open:
		return 0, 0, nil, errors.New("simplii: no BALANCE FORWARD line")
	case !done:
		return 0, 0, nil, errors.New("simplii: no closing balance line")
	}
	return opening, closing, rows, checkLast(rows)
}

// startRow builds a row from a dated line, taking money tokens off its end.
func startRow(m []string, to time.Time) (row, error) {
	date, err := rowDate(to, m[1], m[2])
	if err != nil {
		return row{}, err
	}
	posted, err := rowDate(to, m[3], m[4])
	if err != nil {
		return row{}, err
	}
	words := strings.Fields(m[5])
	n := len(words)
	for n > 0 && tokenRe.MatchString(words[n-1]) {
		n--
	}
	r := row{tx: statement.Txn{Date: date, Posted: posted, Description: strings.Join(words[:n], " ")}}
	for _, w := range words[n:] {
		v, err := money.Parse(w, 2)
		if err != nil {
			return row{}, err
		}
		r.tokens = append(r.tokens, v)
	}
	return r, nil
}

// checkLast fails when the last row does not hold exactly two money tokens.
func checkLast(rows []row) error {
	if len(rows) == 0 {
		return nil
	}
	r := rows[len(rows)-1]
	if len(r.tokens) != 2 {
		return fmt.Errorf("simplii: row %q needs 2 money tokens, has %d", r.tx.Description, len(r.tokens))
	}
	return nil
}

// tokenLine reports whether line holds only money tokens.
func tokenLine(line string) bool {
	words := strings.Fields(line)
	for _, w := range words {
		if !tokenRe.MatchString(w) {
			return false
		}
	}
	return len(words) > 0
}

// path is one way of reading the rows so far. ambiguous means another reading
// reached the same balance with different amounts.
type path struct {
	amounts   []money.Minor
	ambiguous bool
}

// read picks each row's amount and balance from its tokens {a, b}: amount ±a
// with balance b, or ±b with balance a, keeping only readings where the
// previous balance plus the amount is the balance. It follows every reading
// at once, keyed by balance, so a later row or the closing balance can decide
// an earlier one. Token order is ignored because -raw prints it either way.
func read(opening, closing money.Minor, rows []row) ([]statement.Txn, error) {
	paths := map[money.Minor]path{opening: {}}
	for _, r := range rows {
		a, b := r.tokens[0], r.tokens[1]
		next := map[money.Minor]path{}
		for prev, p := range paths {
			seen := map[money.Minor]bool{}
			for _, c := range [][2]money.Minor{{a, b}, {-a, b}, {b, a}, {-b, a}} {
				amount, bal := c[0], c[1]
				if prev+amount != bal || seen[bal] {
					continue
				}
				seen[bal] = true
				_, clash := next[bal]
				next[bal] = path{
					amounts:   append(append([]money.Minor(nil), p.amounts...), amount),
					ambiguous: p.ambiguous || clash,
				}
			}
		}
		if len(next) == 0 {
			return nil, fmt.Errorf("simplii: rows don't follow the balances at %q", r.tx.Description)
		}
		paths = next
	}
	p, ok := paths[closing]
	switch {
	case !ok:
		return nil, errors.New("simplii: rows don't follow the balances to the closing balance")
	case p.ambiguous:
		return nil, errors.New("simplii: rows read more than one way")
	}
	txns := make([]statement.Txn, len(rows))
	bal := opening
	for i, r := range rows {
		bal += p.amounts[i]
		v := bal
		txns[i] = r.tx
		txns[i].Amount, txns[i].Balance = p.amounts[i], &v
	}
	return txns, nil
}

// rowDate dates a "Mon DD" inside a statement ending on to. Months after the
// closing month belong to the year before, so a December row in a statement
// closing in January lands in the earlier year.
func rowDate(to time.Time, month, day string) (time.Time, error) {
	year := to.Year()
	if m, err := time.Parse("Jan", month); err == nil && m.Month() > to.Month() {
		year--
	}
	t, err := time.Parse("Jan 2 2006", fmt.Sprintf("%s %s %04d", month, day, year))
	if err != nil {
		return time.Time{}, fmt.Errorf("simplii: bad row date %s %s: %w", month, day, err)
	}
	return t, nil
}
