// Package simpliivisa parses Simplii Visa credit card statements downloaded
// as PDF, working from pdftotext's -raw text.
package simpliivisa

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"finex/internal/money"
	"finex/internal/statement"
)

// Section headers. Each one is a whole line; the section decides a row's sign.
// Any other line starting with sectionPrefix ends the current section, so a
// row under an unknown header is an error rather than taking the last sign.
// The prefix is assumed.
const (
	paymentsHeader = "Your payments"
	chargesHeader  = "Your new charges and credits"
	sectionPrefix  = "Your "
)

// simpliiMarker must appear in the text for Content. The card prefix 4500 is
// shared with CIBC cards, so it alone does not name Simplii. Assumed wording.
const simpliiMarker = "Simplii"

var (
	cardRe    = regexp.MustCompile(`4500 XXXX XXXX (\d{4})`)
	periodRe  = regexp.MustCompile(`([A-Z][a-z]+) (\d{1,2}) to ([A-Z][a-z]+) (\d{1,2}), (\d{4})`)
	openingRe = regexp.MustCompile(`(?m)^Previous balance (.+)$`)
	closingRe = regexp.MustCompile(`(?m)^New balance (.+)$`) // label assumed
	// rowRe matches "Mon DD Mon DD <rest>": transaction date, posting date,
	// then the description and amount. The shape is assumed.
	rowRe = regexp.MustCompile(`^([A-Z][a-z]{2}) (\d{1,2}) ([A-Z][a-z]{2}) (\d{1,2}) (.+)$`)
	// rowAmountRe splits a row's description from its amount. The only
	// amount form seen is plain and positive: no sign, CR or parentheses.
	rowAmountRe = regexp.MustCompile(`^(.+) (\d[\d,]*\.\d\d)$`)
	balanceRe   = regexp.MustCompile(`^\$\d[\d,]*\.\d\d$`)
)

// Parser returns the Simplii Visa PDF parser.
func Parser() statement.Parser {
	return statement.Parser{
		ID:          "simplii-visa-pdf",
		Institution: "Simplii",
		Format:      "PDF",
		Kinds:       []statement.Kind{statement.Credit},
		Proof:       statement.ProofStatement,
		Detect:      detect,
		Parse:       parse,
	}
}

func detect(f statement.File) statement.Confidence {
	if !bytes.HasPrefix(f.Data, []byte("%PDF-")) {
		return statement.None
	}
	text, err := f.Text("-raw")
	if err == nil && strings.Contains(text, simpliiMarker) && cardRe.MatchString(text) && periodRe.MatchString(text) {
		return statement.Content
	}
	return statement.None
}

func parse(f statement.File) ([]statement.Statement, error) {
	text, err := f.Text("-raw")
	if err != nil {
		return nil, err
	}
	st := statement.Statement{Currency: "CAD", Kind: statement.Credit}
	if m := cardRe.FindStringSubmatch(text); m != nil {
		st.Account, st.IDMethod = m[1], "content"
	}

	m := periodRe.FindStringSubmatch(text)
	if m == nil {
		return nil, errors.New("simpliivisa: no \"<Month> D to <Month> D, YYYY\" period line")
	}
	year, _ := strconv.Atoi(m[5])
	if st.To, err = civil("January 2 2006", year, m[3], m[4]); err != nil {
		return nil, err
	}
	if st.From, err = dated("January 2 2006", st.To, m[1], m[2]); err != nil {
		return nil, err
	}

	if st.Opening, err = balance(text, openingRe, "Previous balance"); err != nil {
		return nil, err
	}
	if st.Closing, err = balance(text, closingRe, "New balance"); err != nil {
		return nil, err
	}
	if st.Txns, err = rows(text, st.To); err != nil {
		return nil, err
	}
	return []statement.Statement{st}, nil
}

// rows reads the one-line rows. Both sections print positive amounts, so the
// section a row sits in gives its sign: payments in, charges out.
func rows(text string, to time.Time) ([]statement.Txn, error) {
	var txns []statement.Txn
	var sign money.Minor // 0 outside a known section
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == paymentsHeader:
			sign = 1
			continue
		case line == chargesHeader:
			sign = -1
			continue
		case strings.HasPrefix(line, sectionPrefix):
			sign = 0
			continue
		}
		m := rowRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		if sign == 0 {
			return nil, fmt.Errorf("simpliivisa: row %q is outside a known section", line)
		}
		am := rowAmountRe.FindStringSubmatch(m[5])
		if am == nil || strings.HasSuffix(am[1], " -") {
			// A credit's printed form (-, CR, parentheses) has not been
			// seen, so refuse rather than pick a sign.
			return nil, fmt.Errorf("simpliivisa: row %q has an amount this parser cannot read; credits in this section have not been seen", line)
		}
		amount, err := money.Parse(am[2], 2)
		if err != nil {
			return nil, err
		}
		date, err := dated("Jan 2 2006", to, m[1], m[2])
		if err != nil {
			return nil, err
		}
		posted, err := dated("Jan 2 2006", to, m[3], m[4])
		if err != nil {
			return nil, err
		}
		txns = append(txns, statement.Txn{
			Date: date, Posted: posted, Amount: sign * amount, Description: description(am[1]),
		})
	}
	return txns, nil
}

// description drops a leading marker glyph (a token with no letter or digit,
// such as the cash-back multiplier) from a charge's description.
func description(s string) string {
	first, rest, ok := strings.Cut(s, " ")
	if ok && !strings.ContainsFunc(first, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
		return rest
	}
	return s
}

// balance reads the amount after label, negated into wallet sign: an owed
// card balance is money out of the wallet. Only "$x.xx" is accepted; a credit
// balance's printed form has not been seen.
func balance(text string, re *regexp.Regexp, label string) (*money.Minor, error) {
	m := re.FindStringSubmatch(text)
	if m == nil {
		return nil, fmt.Errorf("simpliivisa: no %s line", label)
	}
	s := strings.TrimSpace(m[1])
	if !balanceRe.MatchString(s) {
		return nil, fmt.Errorf("simpliivisa: %s %q is not in the $x.xx form", label, s)
	}
	v, err := money.Parse(s, 2)
	if err != nil {
		return nil, err
	}
	v = -v
	return &v, nil
}

// dated dates a month and day with no year inside a statement ending on to.
// Months after the closing month belong to the year before, so a December to
// January statement puts its December dates in the previous year.
func dated(layout string, to time.Time, month, day string) (time.Time, error) {
	year := to.Year()
	if m, err := time.Parse(strings.Fields(layout)[0], month); err == nil && m.Month() > to.Month() {
		year--
	}
	return civil(layout, year, month, day)
}

// civil turns a year, month name and day into a date at UTC midnight. layout
// is "Jan 2 2006" or "January 2 2006".
func civil(layout string, year int, month, day string) (time.Time, error) {
	t, err := time.Parse(layout, fmt.Sprintf("%s %s %04d", month, day, year))
	if err != nil {
		return time.Time{}, fmt.Errorf("simpliivisa: bad date %s %s: %w", month, day, err)
	}
	return t, nil
}
