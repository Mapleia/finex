// Package simpliivisa parses Simplii Visa credit card statements downloaded
// as PDF, working from pdftotext's -raw text.
package simpliivisa

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	"finex/internal/money"
	"finex/internal/statement"
)

// Section headers, verified on one real file. Each one is a whole line; the
// section decides a row's sign. Any other line starting with sectionPrefix
// ends the current section, so a row under an unknown header is an error
// rather than taking the last sign. On the real file every other "Your " line
// is a summary or message heading outside the transaction sections.
const (
	paymentsHeader = "Your payments"
	chargesHeader  = "Your new charges and credits"
	sectionPrefix  = "Your "
)

// simpliiMarker must appear in the text for Content, since the card mask
// alone does not name Simplii (Simplii cards are issued by CIBC). Verified on
// one real file.
const simpliiMarker = "Simplii"

var (
	// cardRe is the masked card number. Verified on one real file; the first
	// four digits are not fixed.
	cardRe = regexp.MustCompile(`\d{4} XXXX XXXX (\d{4})`)
	// periodRe is "<Month> D to <Month> D, YYYY". Verified on one real file.
	periodRe = regexp.MustCompile(`([A-Z][a-z]+) (\d{1,2}) to ([A-Z][a-z]+) (\d{1,2}), (\d{4})`)
	// openingRe and closingRe are the balance labels. Verified on one real
	// file: the summary prints "New balance = $x" and the payment slip
	// repeats "New balance $x".
	openingRe = regexp.MustCompile(`(?m)^Previous balance (.+)$`)
	closingRe = regexp.MustCompile(`(?m)^New balance (?:= )?(.+)$`)
	// rowRe matches "Mon DD Mon DD[ <rest>]": transaction date, posting date,
	// then the description and amount. Verified on one real file: a charge
	// may print its dates alone, with the description and amount on the next
	// line.
	rowRe = regexp.MustCompile(`^([A-Z][a-z]{2}) (\d{1,2}) ([A-Z][a-z]{2}) (\d{1,2})(?: (.+))?$`)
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
	if st.To, err = time.Parse("January 2 2006", m[3]+" "+m[4]+" "+m[5]); err != nil {
		return nil, fmt.Errorf("simpliivisa: bad date in statement period: %w", err)
	}
	if st.From, err = statement.YearlessDate(st.To, m[1], m[2]); err != nil {
		return nil, fmt.Errorf("simpliivisa: %w", err)
	}

	if st.Opening, err = balance(text, openingRe, "Previous balance"); err != nil {
		return nil, err
	}
	if st.Closing, err = balance(text, closingRe, "New balance"); err != nil {
		return nil, err
	}
	// The summary and the payment slip both print New balance; they must agree.
	all := closingRe.FindAllStringSubmatch(text, -1)
	for _, c := range all[1:] {
		if strings.TrimSpace(c[1]) != strings.TrimSpace(all[0][1]) {
			return nil, errors.New("simpliivisa: New balance lines disagree")
		}
	}
	if st.Txns, err = rows(text, st.To); err != nil {
		return nil, err
	}
	return []statement.Statement{st}, nil
}

// rows reads the rows. Both sections print positive amounts, so the section a
// row sits in gives its sign: payments in, charges out. A row whose dates are
// alone on their line takes the next line as its description and amount.
func rows(text string, to time.Time) ([]statement.Txn, error) {
	var txns []statement.Txn
	var sign money.Minor // 0 outside a known section
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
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
		rest := m[5]
		if rest == "" {
			next := ""
			if i+1 < len(lines) {
				next = strings.TrimSpace(lines[i+1])
			}
			if next == "" || rowRe.MatchString(next) || strings.HasPrefix(next, sectionPrefix) {
				return nil, fmt.Errorf("simpliivisa: row %q has no description line", line)
			}
			rest, line = next, line+" "+next
			i++
		}
		am := rowAmountRe.FindStringSubmatch(rest)
		if am == nil || strings.HasSuffix(am[1], " -") {
			// A credit's printed form (-, CR, parentheses) has not been
			// seen, so refuse rather than pick a sign.
			return nil, fmt.Errorf("simpliivisa: row %q has an amount this parser cannot read; credits in this section have not been seen", line)
		}
		amount, err := money.Parse(am[2], 2)
		if err != nil {
			return nil, err
		}
		date, err := statement.YearlessDate(to, m[1], m[2])
		if err != nil {
			return nil, fmt.Errorf("simpliivisa: %w", err)
		}
		posted, err := statement.YearlessDate(to, m[3], m[4])
		if err != nil {
			return nil, fmt.Errorf("simpliivisa: %w", err)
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
