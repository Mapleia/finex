// Package wscash parses Wealthsimple Cash (chequing) monthly statements
// downloaded as PDF, working from pdftotext's -raw text.
package wscash

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"finex/internal/money"
	"finex/internal/statement"
)

// title marks a Wealthsimple Cash statement's text.
const title = "Wealthsimple Cash monthly statement"

var (
	// fileNameRe captures the account id and the 3-letter currency that ends it.
	fileNameRe = regexp.MustCompile(`^Chequing-monthly-statement-([A-Za-z0-9]+)([A-Z]{3})-(\d{4})-(\d{2})-v_\d+\.pdf$`)
	// periodRe matches "Dec 15 - Jan 14, 2024"; only the closing date has a year.
	periodRe = regexp.MustCompile(`([A-Z][a-z]{2}) (\d{1,2}) - ([A-Z][a-z]{2}) (\d{1,2}), (\d{4})`)
	// balanceRe matches "JAN 1 BALANCE $100.00". The first is the opening, the last the closing.
	balanceRe = regexp.MustCompile(`^[A-Z]{3} \d{1,2} BALANCE (-?\$[\d,]+\.\d{2})$`)
	// rowRe matches a row start: a date, then the description and maybe the amounts.
	rowRe = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})(?:\s+(.*))?$`)
	// amountsRe matches a line that ends in the amount and the balance after it.
	amountsRe = regexp.MustCompile(`^(?:(.*?)\s+)?(-?\$[\d,]+\.\d{2}) (-?\$[\d,]+\.\d{2})$`)
)

// Parser returns the Wealthsimple Cash PDF parser.
func Parser() statement.Parser {
	return statement.Parser{
		ID:          "wealthsimple-cash-pdf",
		Institution: "Wealthsimple",
		Format:      "PDF",
		Kinds:       []statement.Kind{statement.Chequing},
		Proof:       statement.ProofRunning,
		Detect:      detect,
		Parse:       parse,
	}
}

func detect(f statement.File) statement.Confidence {
	if !bytes.HasPrefix(f.Data, []byte("%PDF-")) {
		return statement.None
	}
	if text, err := f.Text("-raw"); err == nil && strings.Contains(text, title) {
		return statement.Content
	}
	if fileNameRe.MatchString(f.Name) {
		return statement.Name
	}
	return statement.None
}

func parse(f statement.File) ([]statement.Statement, error) {
	text, err := f.Text("-raw")
	if err != nil {
		return nil, err
	}
	st := statement.Statement{Currency: "CAD", Kind: statement.Chequing}
	if m := fileNameRe.FindStringSubmatch(f.Name); m != nil {
		// The parser only knows CAD statements; another currency is a layout it hasn't seen.
		if m[2] != "CAD" {
			return nil, fmt.Errorf("wscash: unsupported currency %s in file name", m[2])
		}
		st.Account, st.IDMethod = m[1], "filename"
	}

	m := periodRe.FindStringSubmatch(text)
	if m == nil {
		return nil, errors.New("wscash: no statement period line")
	}
	year, _ := strconv.Atoi(m[5])
	if st.To, err = civil(year, m[3], m[4]); err != nil {
		return nil, err
	}
	if st.From, err = periodStart(st.To, m[1], m[2]); err != nil {
		return nil, err
	}

	lines := strings.Split(text, "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	var balances []money.Minor
	for _, line := range lines {
		if bm := balanceRe.FindStringSubmatch(line); bm != nil {
			v, err := money.Parse(bm[1], 2)
			if err != nil {
				return nil, err
			}
			balances = append(balances, v)
		}
	}
	if len(balances) < 2 {
		return nil, errors.New("wscash: want an opening and a closing BALANCE line")
	}
	st.Opening, st.Closing = &balances[0], &balances[len(balances)-1]

	if st.Txns, err = rows(lines); err != nil {
		return nil, err
	}
	return []statement.Statement{st}, nil
}

// rows reads the transaction rows. A row starts with a dated line and ends at
// the first line that ends in an amount and a balance; lines in between are
// its wrapped description. Lines outside a row are ignored.
func rows(lines []string) ([]statement.Txn, error) {
	var txns []statement.Txn
	var cur *statement.Txn
	var desc []string
	for _, line := range lines {
		if cur == nil {
			m := rowRe.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			d, err := time.Parse("2006-01-02", m[1])
			if err != nil {
				return nil, fmt.Errorf("wscash: bad row date %q: %w", m[1], err)
			}
			cur, desc, line = &statement.Txn{Date: d}, nil, m[2]
		} else if rowRe.MatchString(line) || balanceRe.MatchString(line) {
			return nil, fmt.Errorf("wscash: row %q has no amount and balance", strings.Join(desc, " "))
		}

		am := amountsRe.FindStringSubmatch(line)
		if am == nil {
			desc = append(desc, line)
			continue
		}
		desc = append(desc, am[1])
		amount, err := money.Parse(am[2], 2)
		if err != nil {
			return nil, err
		}
		bal, err := money.Parse(am[3], 2)
		if err != nil {
			return nil, err
		}
		cur.Amount, cur.Balance = amount, &bal
		cur.Description = clean(strings.Join(desc, " "))
		if cur.Description == "" {
			return nil, fmt.Errorf("wscash: row on %s has no description", cur.Date.Format("2006-01-02"))
		}
		txns = append(txns, *cur)
		cur = nil
	}
	if cur != nil {
		return nil, fmt.Errorf("wscash: row %q has no amount and balance", strings.Join(desc, " "))
	}
	return txns, nil
}

// clean drops the U+FFFD that pdftotext prints for glyphs it cannot map (such
// as Interac's ®) and collapses runs of spaces, so rules and notes see plain
// text.
func clean(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "�", "")), " ")
}

// periodStart dates the period's "Mon D" start. A month after the closing
// month belongs to the year before, so a December to January period starts
// in December of the previous year.
func periodStart(to time.Time, month, day string) (time.Time, error) {
	year := to.Year()
	if m, err := time.Parse("Jan", month); err == nil && m.Month() > to.Month() {
		year--
	}
	return civil(year, month, day)
}

// civil turns a year, "Mon" and "D" into a date at UTC midnight.
func civil(year int, month, day string) (time.Time, error) {
	t, err := time.Parse("Jan 2 2006", fmt.Sprintf("%s %s %04d", month, day, year))
	if err != nil {
		return time.Time{}, fmt.Errorf("wscash: bad date %s %s: %w", month, day, err)
	}
	return t, nil
}
