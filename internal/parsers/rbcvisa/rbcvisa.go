// Package rbcvisa parses RBC Visa credit card statements downloaded as PDF,
// working from pdftotext's -raw text.
package rbcvisa

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"finex/internal/money"
	"finex/internal/statement"
)

var (
	fileNameRe = regexp.MustCompile(`^Visa Statement-(\d{4}) \d{4}-\d{2}-\d{2}\.pdf$`)
	cardRe     = regexp.MustCompile(`\d{4} \d{2}\*\* \*\*\*\* (\d{4})`)
	periodRe   = regexp.MustCompile(`STATEMENT FROM ([A-Z]{3}) (\d{2})(?:, (\d{4}))? TO ([A-Z]{3}) (\d{2}), (\d{4})`)
	openingRe  = regexp.MustCompile(`(?m)^PREVIOUS ACCOUNT BALANCE (-?\$[\d,]+\.\d{2})$`)
	closingRe  = regexp.MustCompile(`(?m)^NEW BALANCE (-?\$[\d,]+\.\d{2})$`)
	rowRe      = regexp.MustCompile(`^([A-Z]{3}) (\d{2}) ([A-Z]{3}) (\d{2}) (.+)$`)
	refRe      = regexp.MustCompile(`^\d{23}$`)
	fxRe       = regexp.MustCompile(`Foreign Currency-(\w{3}) ([\d,.]+) Exchange rate-([\d.]+)`)
	amountRe   = regexp.MustCompile(`^-?\$[\d,]+\.\d{2}$`)
	inlineRe   = regexp.MustCompile(`^(.+) (-?\$[\d,]+\.\d{2})$`)
)

// Parser returns the RBC Visa PDF parser.
func Parser() statement.Parser {
	return statement.Parser{
		ID:          "rbc-visa-pdf",
		Institution: "RBC",
		Format:      "PDF",
		Kinds:       []statement.Kind{statement.Credit},
		Proof:       statement.ProofStatement,
		Detect:      detect,
		Parse:       parse,
	}
}

func detect(f statement.File) statement.Confidence {
	if text, err := f.Text("-raw"); err == nil &&
		strings.Contains(text, "RBC") && strings.Contains(text, "Visa") && strings.Contains(text, "STATEMENT FROM") {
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
	st := statement.Statement{Currency: "CAD", Kind: statement.Credit}

	if m := cardRe.FindStringSubmatch(text); m != nil {
		st.Account, st.IDMethod = m[1], "content"
	} else if m := fileNameRe.FindStringSubmatch(f.Name); m != nil {
		st.Account, st.IDMethod = m[1], "filename"
	}

	m := periodRe.FindStringSubmatch(text)
	if m == nil {
		return nil, errors.New("rbcvisa: no STATEMENT FROM ... TO ... line")
	}
	toYear, _ := strconv.Atoi(m[6])
	st.To, err = civil(toYear, m[4], m[5])
	if err != nil {
		return nil, err
	}
	if m[3] != "" {
		fromYear, _ := strconv.Atoi(m[3])
		st.From, err = civil(fromYear, m[1], m[2])
	} else {
		st.From, err = rowDate(st.To, m[1], m[2])
	}
	if err != nil {
		return nil, err
	}

	if st.Opening, err = balance(text, openingRe, "PREVIOUS ACCOUNT BALANCE"); err != nil {
		return nil, err
	}
	if st.Closing, err = balance(text, closingRe, "NEW BALANCE"); err != nil {
		return nil, err
	}

	if st.Txns, err = rows(text, st.To); err != nil {
		return nil, err
	}
	return []statement.Statement{st}, nil
}

// rows reads the transaction rows. A row starts with a line holding the
// transaction and posting dates, may hold a 23-digit reference and a foreign
// currency line, and ends at its first amount line. A dated line that ends in
// an amount is a complete row; a reference or FX line right after it is its own.
func rows(text string, to time.Time) ([]statement.Txn, error) {
	var txns []statement.Txn
	var cur *statement.Txn
	done := -1 // index of the inline-amount row that may still take ref/FX lines
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if cur == nil {
			m := rowRe.FindStringSubmatch(line)
			if m == nil {
				if done >= 0 {
					if err := extra(&txns[done], line); err != nil {
						return nil, err
					}
				}
				continue
			}
			done = -1
			date, err := rowDate(to, m[1], m[2])
			if err != nil {
				return nil, err
			}
			posted, err := rowDate(to, m[3], m[4])
			if err != nil {
				return nil, err
			}
			cur = &statement.Txn{Date: date, Posted: posted, Description: m[5]}
			if im := inlineRe.FindStringSubmatch(m[5]); im != nil {
				if cur.Amount, err = rowAmount(im[2]); err != nil {
					return nil, err
				}
				cur.Description = im[1]
				txns = append(txns, *cur)
				cur, done = nil, len(txns)-1
			}
			continue
		}
		switch {
		case rowRe.MatchString(line):
			// Two rows would merge into one, which reconcile could only flag.
			return nil, fmt.Errorf("rbcvisa: row %q starts before row %q has an amount", line, cur.Description)
		case amountRe.MatchString(line):
			amount, err := rowAmount(line)
			if err != nil {
				return nil, err
			}
			cur.Amount = amount
			txns = append(txns, *cur)
			cur = nil
		default:
			if err := extra(cur, line); err != nil {
				return nil, err
			}
		}
	}
	if cur != nil {
		return nil, fmt.Errorf("rbcvisa: row %q has no amount", cur.Description)
	}
	return txns, nil
}

// extra applies a reference or foreign currency line to tx and ignores others.
func extra(tx *statement.Txn, line string) error {
	switch {
	case refRe.MatchString(line):
		tx.SourceID = line
	case fxRe.MatchString(line):
		m := fxRe.FindStringSubmatch(line)
		amount, err := foreignAmount(m[2], m[1])
		if err != nil {
			return err
		}
		tx.ForeignCurrency, tx.ForeignAmount = m[1], amount
		tx.Rate = m[3]
		if strings.HasPrefix(tx.Rate, ".") {
			tx.Rate = "0" + tx.Rate
		}
	}
	return nil
}

// rowAmount parses a printed row amount into wallet sign: the card prints a
// charge as positive.
func rowAmount(s string) (money.Minor, error) {
	amount, err := money.Parse(s, 2)
	return -amount, err
}

// balance finds the amount printed after label, negated into wallet sign: an
// owed card balance is money out of the wallet.
func balance(text string, re *regexp.Regexp, label string) (*money.Minor, error) {
	m := re.FindStringSubmatch(text)
	if m == nil {
		return nil, fmt.Errorf("rbcvisa: no %s line", label)
	}
	v, err := money.Parse(m[1], 2)
	if err != nil {
		return nil, err
	}
	v = -v
	return &v, nil
}

// foreignAmount parses a foreign currency amount as printed. A currency
// money does not know is an error, since its decimals would be a guess.
func foreignAmount(s, currency string) (money.Minor, error) {
	decimals, ok := money.Decimals(currency)
	if !ok {
		return 0, fmt.Errorf("rbcvisa: unsupported foreign currency %s", currency)
	}
	return money.Parse(s, decimals)
}

// rowDate dates a "MMM DD" inside a statement ending on to. Months after the
// closing month belong to the year before, so a statement from December to
// January puts its December rows in the previous year.
func rowDate(to time.Time, month, day string) (time.Time, error) {
	year := to.Year()
	if m, err := time.Parse("Jan", month); err == nil && m.Month() > to.Month() {
		year--
	}
	return civil(year, month, day)
}

// civil turns a year, "MMM" and "DD" into a date at UTC midnight.
func civil(year int, month, day string) (time.Time, error) {
	t, err := time.Parse("Jan 02 2006", fmt.Sprintf("%s %s %04d", month, day, year))
	if err != nil {
		return time.Time{}, fmt.Errorf("rbcvisa: bad date %s %s: %w", month, day, err)
	}
	return t, nil
}
