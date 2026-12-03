// Package wscash parses Wealthsimple Cash and Chequing monthly statements
// downloaded as PDF, working from pdftotext's -table text.
package wscash

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"finex/internal/money"
	"finex/internal/statement"
)

// amount matches one printed amount; a minus prints as an en dash or a hyphen.
const amount = `([-–]?\$[\d,]+\.\d{2})`

var (
	// titleRe matches the title line, which -table pads after "Wealthsimple".
	// The account is named Chequing from 2025-04 and Cash before.
	titleRe = regexp.MustCompile(`(?m)^Wealthsimple\s+(?:Cash|Chequing) monthly statement\s*$`)
	// fileNameRe captures the account id and the 3-letter currency that ends it.
	fileNameRe = regexp.MustCompile(`^Chequing-monthly-statement-([A-Za-z0-9]+)([A-Z]{3})-(\d{4})-(\d{2})-v_\d+\.pdf$`)
	// periodRe matches "Dec 15 - Jan 14, 2024"; only the closing date has a year.
	periodRe = regexp.MustCompile(`([A-Z][a-z]{2}) (\d{1,2}) - ([A-Z][a-z]{2}) (\d{1,2}), (\d{4})`)
	// labelsRe matches the summary line ending "JAN 1 BALANCE  JAN 31 BALANCE".
	labelsRe = regexp.MustCompile(`[A-Z]{3} \d{1,2} BALANCE\s+[A-Z]{3} \d{1,2} BALANCE$`)
	// balancesRe matches the line under the labels, which ends in both amounts.
	balancesRe = regexp.MustCompile(amount + `\s+` + amount + `$`)
	// dateRe matches a line that starts at the left margin with a date.
	dateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}\b`)
	// rowRe matches a row: the date, the posted date (printed from 2024-04),
	// the description, the amount and the balance after it.
	rowRe = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})\s+(?:(\d{4}-\d{2}-\d{2})\s+)?(.*?)\s+` + amount + `\s+` + amount + `$`)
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
	if !f.IsPDF() {
		return statement.None
	}
	if text, err := f.Text("-table"); err == nil && titleRe.MatchString(text) {
		return statement.Content
	}
	if fileNameRe.MatchString(f.Name) {
		return statement.Name
	}
	return statement.None
}

func parse(f statement.File) ([]statement.Statement, error) {
	text, err := f.Text("-table")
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
	if st.To, err = statement.CivilDate(m[5], m[3], m[4]); err != nil {
		return nil, fmt.Errorf("wscash: statement period: %w", err)
	}
	if st.From, err = statement.YearlessDate(st.To, m[1], m[2]); err != nil {
		return nil, fmt.Errorf("wscash: %w", err)
	}

	lines := strings.Split(text, "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " \t\r")
	}
	if st.Opening, st.Closing, err = balances(lines); err != nil {
		return nil, err
	}
	if st.Txns, err = rows(lines); err != nil {
		return nil, err
	}
	return []statement.Statement{st}, nil
}

// balances reads the opening and closing balances from the summary: a line
// ending in two BALANCE labels, then a non-blank line ending in two amounts.
func balances(lines []string) (opening, closing *money.Minor, err error) {
	for i, line := range lines {
		if !labelsRe.MatchString(line) {
			continue
		}
		next := ""
		for _, l := range lines[i+1:] {
			if next = strings.TrimSpace(l); next != "" {
				break
			}
		}
		m := balancesRe.FindStringSubmatch(next)
		if m == nil {
			return nil, nil, errors.New("wscash: BALANCE labels not followed by two amounts")
		}
		o, err := parseAmount(m[1])
		if err != nil {
			return nil, nil, err
		}
		c, err := parseAmount(m[2])
		if err != nil {
			return nil, nil, err
		}
		return &o, &c, nil
	}
	return nil, nil, errors.New("wscash: no opening and closing BALANCE labels")
}

// rows reads the transaction rows. A row is one line that starts with a date
// at the left margin and ends in its amount and balance. A wrapped
// description goes on in the indented lines below it, up to the next line
// that starts at the margin; blank lines are skipped.
func rows(lines []string) ([]statement.Txn, error) {
	var txns []statement.Txn
	open := false // the last row may still take description lines
	var desc []string
	// closeRow sets the open row's description from its lines.
	closeRow := func() error {
		if !open {
			return nil
		}
		open = false
		tx := &txns[len(txns)-1]
		if tx.Description = clean(strings.Join(desc, " ")); tx.Description == "" {
			return fmt.Errorf("wscash: row on %s has no description", tx.Date.Format(time.DateOnly))
		}
		return nil
	}
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if open && (line[0] == ' ' || line[0] == '\t') {
			desc = append(desc, line)
			continue
		}
		if err := closeRow(); err != nil {
			return nil, err
		}
		if !dateRe.MatchString(line) {
			continue
		}
		m := rowRe.FindStringSubmatch(line)
		if m == nil {
			return nil, fmt.Errorf("wscash: row %q has no amount and balance", line)
		}
		tx, err := row(m)
		if err != nil {
			return nil, err
		}
		txns, desc, open = append(txns, tx), []string{m[3]}, true
	}
	if err := closeRow(); err != nil {
		return nil, err
	}
	return txns, nil
}

// row builds a transaction from a rowRe match, all but its description.
func row(m []string) (statement.Txn, error) {
	var tx statement.Txn
	var err error
	if tx.Date, err = time.Parse(time.DateOnly, m[1]); err != nil {
		return tx, fmt.Errorf("wscash: bad row date %q: %w", m[1], err)
	}
	if m[2] != "" {
		if tx.Posted, err = time.Parse(time.DateOnly, m[2]); err != nil {
			return tx, fmt.Errorf("wscash: bad row date %q: %w", m[2], err)
		}
	}
	if tx.Amount, err = parseAmount(m[4]); err != nil {
		return tx, err
	}
	bal, err := parseAmount(m[5])
	if err != nil {
		return tx, err
	}
	tx.Balance = &bal
	return tx, nil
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
