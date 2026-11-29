// Package wscash parses Wealthsimple Cash (chequing) monthly statements
// downloaded as PDF, working from pdftotext's -raw text.
package wscash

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

// title marks a Wealthsimple Cash statement's text.
const title = "Wealthsimple Cash monthly statement"

var (
	// fileNameRe captures the account id and the 3-letter currency that ends it.
	fileNameRe = regexp.MustCompile(`^Chequing-monthly-statement-([A-Za-z0-9]+)([A-Z]{3})-(\d{4})-(\d{2})-v_\d+\.pdf$`)
	// periodRe matches "Dec 15 - Jan 14, 2024"; only the closing date has a
	// year. Verified on one real file.
	periodRe = regexp.MustCompile(`([A-Z][a-z]{2}) (\d{1,2}) - ([A-Z][a-z]{2}) (\d{1,2}), (\d{4})`)
	// balanceRe matches the summary label "JAN 1 BALANCE"; its amount is the
	// next line. The first is the opening, the last the closing. Verified on
	// one real file.
	balanceRe = regexp.MustCompile(`^[A-Z]{3} \d{1,2} BALANCE$`)
	// amountRe matches one amount. A minus may print as "-" or as an en dash
	// (the en dash verified on one real file).
	amountRe = regexp.MustCompile(`^[-–]?\$[\d,]+\.\d{2}$`)
	// rowRe matches a row start: a date, then the description and maybe the
	// amounts. Verified on one real file.
	rowRe = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})(?:\s+(.*))?$`)
	// amountsRe matches a line that ends in the amount and the balance after
	// it. Verified on one real file, inline and on a line of its own.
	amountsRe = regexp.MustCompile(`^(?:(.*?)\s+)?([-–]?\$[\d,]+\.\d{2}) ([-–]?\$[\d,]+\.\d{2})$`)
	// pageRe matches the page footer, such as "Page 1 of 2". Verified on one
	// real file.
	pageRe = regexp.MustCompile(`^Page \d+ of \d+$`)
	// footerRe matches the issuer's address line printed above the page
	// footer. Verified on one real file.
	footerRe = regexp.MustCompile(`^Wealthsimple Payments Inc\.,`)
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
	if st.To, err = time.Parse("Jan 2 2006", m[3]+" "+m[4]+" "+m[5]); err != nil {
		return nil, fmt.Errorf("wscash: bad date in statement period: %w", err)
	}
	if st.From, err = statement.YearlessDate(st.To, m[1], m[2]); err != nil {
		return nil, fmt.Errorf("wscash: %w", err)
	}

	lines := strings.Split(text, "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	var balances []money.Minor
	for i, line := range lines {
		if !balanceRe.MatchString(line) {
			continue
		}
		if i+1 == len(lines) || !amountRe.MatchString(lines[i+1]) {
			return nil, fmt.Errorf("wscash: %s: BALANCE line not followed by an amount", line)
		}
		v, err := parseAmount(lines[i+1])
		if err != nil {
			return nil, err
		}
		balances = append(balances, v)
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
// its wrapped description. Inside a row the page footer and the next page's
// title and period lines are skipped. Lines outside a row are ignored.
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
			d, err := time.Parse(time.DateOnly, m[1])
			if err != nil {
				return nil, fmt.Errorf("wscash: bad row date %q: %w", m[1], err)
			}
			cur, desc, line = &statement.Txn{Date: d}, nil, m[2]
		} else if rowRe.MatchString(line) || balanceRe.MatchString(line) {
			return nil, fmt.Errorf("wscash: row %q has no amount and balance", strings.Join(desc, " "))
		} else if pageRe.MatchString(line) || footerRe.MatchString(line) || line == title || periodRe.FindString(line) == line {
			continue
		}

		am := amountsRe.FindStringSubmatch(line)
		if am == nil {
			desc = append(desc, line)
			continue
		}
		desc = append(desc, am[1])
		amount, err := parseAmount(am[2])
		if err != nil {
			return nil, err
		}
		bal, err := parseAmount(am[3])
		if err != nil {
			return nil, err
		}
		cur.Amount, cur.Balance = amount, &bal
		cur.Description = clean(strings.Join(desc, " "))
		if cur.Description == "" {
			return nil, fmt.Errorf("wscash: row on %s has no description", cur.Date.Format(time.DateOnly))
		}
		txns = append(txns, *cur)
		cur = nil
	}
	if cur != nil {
		return nil, fmt.Errorf("wscash: row %q has no amount and balance", strings.Join(desc, " "))
	}
	return txns, nil
}

// parseAmount parses a printed amount, reading an en dash as a minus sign.
func parseAmount(s string) (money.Minor, error) {
	return money.Parse(strings.Replace(s, "–", "-", 1), 2)
}

// glyphs drops the ® that follows "Interac e-Transfer" and the U+FFFD that
// pdftotext prints for glyphs it cannot map.
var glyphs = strings.NewReplacer("®", "", "�", "")

// clean removes glyphs and collapses runs of spaces, so rules and notes see
// plain text.
func clean(s string) string {
	return strings.Join(strings.Fields(glyphs.Replace(s)), " ")
}
