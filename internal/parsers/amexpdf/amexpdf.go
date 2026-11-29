// Package amexpdf parses American Express credit card statements downloaded
// as PDF, working from pdftotext's -table text.
package amexpdf

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"finex/internal/money"
	"finex/internal/statement"
)

// Patterns marked "assumed" are not yet checked against a real statement.
var (
	// accountRe reads the digits after the masked account number (assumed).
	accountRe = regexp.MustCompile(`(?m)X{4} X{6} (\d+)\s*$`)
	// periodRe reads "Apr 14, 2023 to May 13, 2023" (assumed).
	periodRe = regexp.MustCompile(`([A-Z][a-z]{2}) (\d{1,2}), (\d{4}) to ([A-Z][a-z]{2}) (\d{1,2}), (\d{4})`)
	// openingRe and closingRe read the header balances (assumed labels).
	openingRe = regexp.MustCompile(`Previous Balance[ \t]+(-?\$[\d,]+\.\d{2})`)
	closingRe = regexp.MustCompile(`New Balance[ \t]+(-?\$[\d,]+\.\d{2})`)
	// rowRe matches a line starting with the transaction and posted dates.
	rowRe = regexp.MustCompile(`^([A-Z][a-z]{2}) (\d{1,2}) {2,}([A-Z][a-z]{2}) (\d{1,2}) {2,}(.*)$`)
	// restRe splits the rest of a row into description and amount.
	restRe = regexp.MustCompile(`^(.+?) {2,}(-?\d{1,3}(?:,\d{3})*\.\d{2})$`)
	// fxRe reads a foreign detail line such as "115.00 USD @ 1.3633" (assumed).
	// A refund may print a minus; the group keeps the magnitude only.
	fxRe = regexp.MustCompile(`^-?(\d{1,3}(?:,\d{3})*(?:\.\d+)?) ([A-Z]{3}) @ (\d*\.?\d+)$`)
)

// Parser returns the Amex PDF parser.
func Parser() statement.Parser {
	return statement.Parser{
		ID:          "amex-pdf",
		Institution: "Amex",
		Format:      "PDF",
		Kinds:       []statement.Kind{statement.Credit},
		Proof:       statement.ProofStatement,
		Detect:      detect,
		Parse:       parse,
	}
}

// detect claims a PDF whose text names American Express and prints both
// balance labels. The file name is a bare date, so it never decides.
func detect(f statement.File) statement.Confidence {
	if !bytes.HasPrefix(f.Data, []byte("%PDF-")) {
		return statement.None
	}
	text, err := f.Text("-table")
	if err == nil && strings.Contains(text, "American Express") &&
		openingRe.MatchString(text) && closingRe.MatchString(text) {
		return statement.Content
	}
	return statement.None
}

func parse(f statement.File) ([]statement.Statement, error) {
	text, err := f.Text("-table")
	if err != nil {
		return nil, err
	}
	st := statement.Statement{Currency: "CAD", Kind: statement.Credit}
	if accountRe.MatchString(text) {
		m, err := only(text, accountRe, "account number")
		if err != nil {
			return nil, err
		}
		st.Account, st.IDMethod = m[1], "content"
	}

	m, err := only(text, periodRe, "statement period")
	if err != nil {
		return nil, err
	}
	fromYear, _ := strconv.Atoi(m[3])
	toYear, _ := strconv.Atoi(m[6])
	if st.From, err = civil(fromYear, m[1], m[2]); err != nil {
		return nil, err
	}
	if st.To, err = civil(toYear, m[4], m[5]); err != nil {
		return nil, err
	}

	if st.Opening, err = balance(text, openingRe, "Previous Balance"); err != nil {
		return nil, err
	}
	if st.Closing, err = balance(text, closingRe, "New Balance"); err != nil {
		return nil, err
	}
	if st.Txns, err = rows(text, st.To); err != nil {
		return nil, err
	}
	return []statement.Statement{st}, nil
}

// rows reads every line that starts with two dates as a row, and a foreign
// detail line right after a row as that row's foreign amount. Other lines
// are skipped; a row they hide shows up as a failed statement proof.
func rows(text string, to time.Time) ([]statement.Txn, error) {
	var txns []statement.Txn
	last := -1 // index of the row on the previous non-blank line
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		m := rowRe.FindStringSubmatch(line)
		if m == nil {
			if fm := fxRe.FindStringSubmatch(line); fm != nil && last >= 0 {
				if err := foreign(&txns[last], fm); err != nil {
					return nil, err
				}
			}
			last = -1
			continue
		}
		rest := restRe.FindStringSubmatch(m[5])
		if rest == nil {
			return nil, fmt.Errorf("amexpdf: row %q has no readable amount", line)
		}
		date, err := rowDate(to, m[1], m[2])
		if err != nil {
			return nil, err
		}
		posted, err := rowDate(to, m[3], m[4])
		if err != nil {
			return nil, err
		}
		amount, err := money.Parse(rest[2], 2)
		if err != nil {
			return nil, err
		}
		// Amex prints charges positive; in wallet sign they are money out.
		txns = append(txns, statement.Txn{Date: date, Posted: posted, Amount: -amount, Description: strings.TrimSpace(rest[1])})
		last = len(txns) - 1
	}
	return txns, nil
}

// foreign fills tx's foreign fields from a foreign detail line match. A
// currency money does not know is an error, since its decimals would be a guess.
func foreign(tx *statement.Txn, m []string) error {
	decimals, ok := money.Decimals(m[2])
	if !ok {
		return fmt.Errorf("amexpdf: unsupported foreign currency %s", m[2])
	}
	amount, err := money.Parse(m[1], decimals)
	if err != nil {
		return err
	}
	tx.ForeignAmount, tx.ForeignCurrency, tx.Rate = amount, m[2], m[3]
	if strings.HasPrefix(tx.Rate, ".") {
		tx.Rate = "0" + tx.Rate
	}
	return nil
}

// only returns re's match in text. No match, or matches whose captured
// groups disagree, is an error: the statement would read more than one way.
// Spacing outside the groups may differ between pages.
func only(text string, re *regexp.Regexp, label string) ([]string, error) {
	all := re.FindAllStringSubmatch(text, -1)
	if len(all) == 0 {
		return nil, fmt.Errorf("amexpdf: no %s", label)
	}
	for _, m := range all[1:] {
		if !slices.Equal(m[1:], all[0][1:]) {
			return nil, fmt.Errorf("amexpdf: %s printed as both %q and %q", label, all[0][0], m[0])
		}
	}
	return all[0], nil
}

// balance reads the amount after label, negated into wallet sign: an owed
// card balance is money out of the wallet.
func balance(text string, re *regexp.Regexp, label string) (*money.Minor, error) {
	m, err := only(text, re, label)
	if err != nil {
		return nil, err
	}
	v, err := money.Parse(m[1], 2)
	if err != nil {
		return nil, err
	}
	v = -v
	return &v, nil
}

// rowDate dates a "Mon D" inside a statement ending on to. Months after the
// closing month belong to the year before, so a statement from December to
// January puts its December rows in the previous year.
func rowDate(to time.Time, month, day string) (time.Time, error) {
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
		return time.Time{}, fmt.Errorf("amexpdf: bad date %s %s: %w", month, day, err)
	}
	return t, nil
}
