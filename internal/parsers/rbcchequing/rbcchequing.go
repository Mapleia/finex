// Package rbcchequing parses RBC personal chequing and savings statements
// downloaded as PDF; both use one form. The text comes from pdftotext's -raw
// mode; its -table mode is read only for the columns, when the balances alone
// can't tell money in from money out.
package rbcchequing

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"finex/internal/money"
	"finex/internal/statement"
)

// token is one unsigned money amount as printed, such as 1,234.56.
const token = `\d{1,3}(?:,\d{3})*\.\d{2}`

// pageBreak is the form feed pdftotext prints after every page.
const pageBreak = "\x0c"

const (
	// titleStart starts the title line, which goes on with a word of kinds.
	titleStart   = "Your RBC personal "
	activityLine = "Details of your account activity"
	// columnsEnd ends the column titles, after which a page's rows start.
	columnsEnd = "Balance ($)"
	// notesLine starts text that runs to the end of the page.
	notesLine = "Important information about your account"
	// quietLine stands in place of the rows and both balance rows when there
	// are no transactions.
	quietLine = "- No activity for this period - - -"
)

// kinds maps the title's last word to the account kind.
var kinds = map[string]statement.Kind{"banking": statement.Chequing, "savings": statement.Savings}

var (
	fileNameRe = regexp.MustCompile(`^(?:Personal|Savings) Statement-\d{4} \d{4}-\d{2}-\d{2}\.pdf$`)
	titleRe    = regexp.MustCompile(`(?m)^` + titleStart + `(banking|savings)\b`)
	accountRe  = regexp.MustCompile(`(?m)^Your account number: (\d+)-(\d+)$`)
	periodRe   = regexp.MustCompile(`(?m)^From ([A-Z][a-z]+) (\d{1,2}), (\d{4}) to ([A-Z][a-z]+) (\d{1,2}), (\d{4})$`)

	openingRe     = regexp.MustCompile(`(?m)^Your opening balance(?: on .*)? \$(` + token + `)$`)
	firstRe       = regexp.MustCompile(`(?m)^Your opening balance \$`) // on an account's first statement
	depositsRe    = regexp.MustCompile(`(?m)^Total deposits into your account \+ (` + token + `)$`)
	withdrawalsRe = regexp.MustCompile(`(?m)^Total withdrawals from your account - (` + token + `)$`)
	closingRe     = regexp.MustCompile(`(?m)^Your closing balance on .* = \$(` + token + `)$`)

	openingRowRe = regexp.MustCompile(`^Opening Balance (` + token + `)$`)
	closingRowRe = regexp.MustCompile(`^Closing Balance \$(` + token + `)$`)
	// dateRe matches the date on the first row of a day, such as "9 Jan".
	dateRe  = regexp.MustCompile(`^(\d{1,2}) (Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec)(?: (.*))?$`)
	tokenRe = regexp.MustCompile(`^` + token + `$`)
	wordRe  = regexp.MustCompile(`\S+`)

	// The legal footer runs between these two lines. Some pages print their
	// rows after it.
	footerStartRe = regexp.MustCompile(`^Please .*this Account Statement`)
	footerEndRe   = regexp.MustCompile(`^The Royal Trust Company .*Number:`)
	// headerRe matches page header and margin lines: page number, mail code,
	// form code and titles. None has been seen among the rows.
	headerRe = regexp.MustCompile(`^(?:\d+ of \d+|\*\w+\*|[A-Za-z]+\d+_\d+_\d+.*|` + titleStart + `.*|` + activityLine + `.*)$`)
)

// Parser returns the RBC chequing and savings PDF parser. Ledgers store its ID,
// which dates from when it read chequing only.
func Parser() statement.Parser {
	return statement.Parser{
		ID:          "rbc-chequing-pdf",
		Institution: "RBC",
		Format:      "PDF",
		Kinds:       []statement.Kind{statement.Chequing, statement.Savings},
		Proof:       statement.ProofStatement,
		Detect:      detect,
		Parse:       parse,
	}
}

func detect(f statement.File) statement.Confidence {
	if !f.IsPDF() {
		return statement.None
	}
	if text, err := rawText(f); err == nil && titleRe.MatchString(text) &&
		strings.Contains(text, activityLine) && accountRe.MatchString(text) && periodRe.MatchString(text) {
		return statement.Content
	}
	if fileNameRe.MatchString(f.Name) {
		return statement.Name
	}
	return statement.None
}

// rawText returns f's -raw text with each line's words separated by one space.
func rawText(f statement.File) (string, error) {
	text, err := f.Text("-raw")
	if err != nil {
		return "", err
	}
	pages := strings.Split(text, pageBreak)
	for i, page := range pages {
		lines := strings.Split(page, "\n")
		for j, line := range lines {
			lines[j] = strings.Join(strings.Fields(line), " ")
		}
		pages[i] = strings.Join(lines, "\n")
	}
	// The line break lets a page's first line match ^ and its last match $.
	return strings.Join(pages, "\n"+pageBreak+"\n"), nil
}

func parse(f statement.File) ([]statement.Statement, error) {
	st, err := read(f)
	if err != nil {
		return nil, fmt.Errorf("rbcchequing: %w", err)
	}
	return []statement.Statement{st}, nil
}

// read is parse without the error prefix.
func read(f statement.File) (statement.Statement, error) {
	st := statement.Statement{Currency: "CAD", IDMethod: "content"}
	text, err := rawText(f)
	if err != nil {
		return st, err
	}
	m, err := statement.Only(text, titleRe, "account type")
	if err != nil {
		return st, err
	}
	st.Kind = kinds[m[1]]
	if m, err = statement.Only(text, accountRe, "account number"); err != nil {
		return st, err
	}
	st.Account = m[1] + m[2] // as the QBO's ACCTID has it

	if m, err = statement.Only(text, periodRe, "statement period"); err != nil {
		return st, err
	}
	if st.From, err = statement.CivilDate(m[3], m[1], m[2]); err != nil {
		return st, fmt.Errorf("statement period: %w", err)
	}
	if st.To, err = statement.CivilDate(m[6], m[4], m[5]); err != nil {
		return st, fmt.Errorf("statement period: %w", err)
	}
	// RBC prints the day the statement before this one closed, whose rows are
	// in that one. A first statement has none before it.
	if !firstRe.MatchString(text) {
		st.From = st.From.AddDate(0, 0, 1)
	}
	if st.To.Before(st.From) {
		return st, errors.New("the statement period ends before it starts")
	}

	var opening, deposits, withdrawals, closing money.Minor
	for _, v := range []struct {
		to    *money.Minor
		re    *regexp.Regexp
		label string
	}{
		{&opening, openingRe, "opening balance"},
		{&deposits, depositsRe, "deposits total"},
		{&withdrawals, withdrawalsRe, "withdrawals total"},
		{&closing, closingRe, "closing balance"},
	} {
		if m, err = statement.Only(text, v.re, v.label); err != nil {
			return st, err
		}
		if *v.to, err = money.Parse(m[1], 2); err != nil {
			return st, err
		}
	}
	if opening+deposits-withdrawals != closing {
		return st, errors.New("the summary doesn't add up: opening balance, deposits and withdrawals don't give the closing balance")
	}
	st.Opening, st.Closing = &opening, &closing

	rows, err := scan(text, st.From, st.To, opening, closing)
	if err != nil {
		return st, err
	}
	st.NoActivity = len(rows) == 0 && strings.Contains(text, quietLine)
	amounts, err := signed(f, opening, closing, rows)
	if err != nil {
		return st, err
	}
	for i, r := range rows {
		st.Txns = append(st.Txns, statement.Txn{Date: r.date, Amount: amounts[i], Description: r.description})
	}
	in, out := st.Flow()
	switch {
	case in != deposits:
		return st, errors.New("the rows paid in don't add up to the printed deposits total")
	case out != -withdrawals:
		return st, errors.New("the rows paid out don't add up to the printed withdrawals total")
	}
	return st, nil
}

// row is one transaction as printed, its amount unsigned.
type row struct {
	page        int // index of the page it is on
	date        time.Time
	description string
	tokens      []string // the amount, then the balance when one is printed
	amount      money.Minor
	balance     *money.Minor
	sign        money.Minor // 1 or -1 when its column says so, else 0
}

// scan reads the rows between the Opening Balance and Closing Balance rows,
// which must agree with the summary, or none when the page says there was no
// activity. A row is one or more lines, the last ending in its amount. On each
// page the rows follow the column titles, before or after the legal footer.
func scan(text string, from, to time.Time, opening, closing money.Minor) ([]row, error) {
	var (
		rows   []row
		open   bool      // the Opening Balance row was read
		quiet  bool      // quietLine was read
		date   time.Time // of the last dated row
		parts  []string  // description lines of a row whose amount is still to come
		noText = func() error {
			if len(parts) > 0 {
				return fmt.Errorf("text with no amount after row %d", len(rows))
			}
			return nil
		}
	)
	for p, page := range strings.Split(text, pageBreak) {
		started, footer := false, false
	lines:
		for line := range strings.SplitSeq(page, "\n") {
			switch {
			case line == "":
				continue
			case !started:
				started = strings.HasSuffix(line, columnsEnd)
				continue
			case footer:
				footer = !footerEndRe.MatchString(line)
				continue
			case footerStartRe.MatchString(line):
				if err := noText(); err != nil {
					return nil, err
				}
				footer = true
				continue
			case strings.HasPrefix(line, notesLine):
				break lines
			case headerRe.MatchString(line):
				return nil, fmt.Errorf("page %d has page header text among its rows", p+1)
			}

			if quiet {
				return nil, errors.New("there is text after the line that says there was no activity")
			}
			if line == quietLine && !open {
				quiet = true
				continue
			}
			if m := openingRowRe.FindStringSubmatch(line); m != nil {
				if open {
					return nil, errors.New("there is a second Opening Balance row")
				}
				if v, err := money.Parse(m[1], 2); err != nil || v != opening {
					return nil, errors.New("the Opening Balance row differs from the summary")
				}
				open = true
				continue
			}
			if !open {
				return nil, errors.New("there is text before the Opening Balance row")
			}
			if m := closingRowRe.FindStringSubmatch(line); m != nil {
				if err := noText(); err != nil {
					return nil, err
				}
				if v, err := money.Parse(m[1], 2); err != nil || v != closing {
					return nil, errors.New("the Closing Balance row differs from the summary")
				}
				return rows, nil
			}

			if m := dateRe.FindStringSubmatch(line); m != nil {
				if err := noText(); err != nil {
					return nil, err
				}
				var err error
				if date, err = statement.YearlessDate(to, m[2], m[1]); err != nil {
					return nil, fmt.Errorf("row %d: %w", len(rows)+1, err)
				}
				if date.Before(from) || date.After(to) {
					return nil, fmt.Errorf("row %d is dated %s, outside the statement period", len(rows)+1, date.Format(time.DateOnly))
				}
				line = m[3]
			}
			words := strings.Fields(line)
			n := len(words)
			for n > 0 && len(words)-n < 2 && tokenRe.MatchString(words[n-1]) {
				n--
			}
			parts = append(parts, words[:n]...)
			if n == len(words) {
				continue
			}
			r, err := newRow(p, date, strings.Join(parts, " "), words[n:])
			if err != nil {
				return nil, fmt.Errorf("row %d %w", len(rows)+1, err)
			}
			rows, parts = append(rows, r), nil
		}
		// A row is never split over two pages.
		if err := noText(); err != nil {
			return nil, err
		}
	}
	switch {
	case quiet:
		return nil, nil
	case !open:
		return nil, errors.New("there is no Opening Balance row")
	}
	return nil, errors.New("there is no Closing Balance row")
}

// newRow builds a row from its description and its one or two tokens. Its
// errors go on from "row N".
func newRow(page int, date time.Time, description string, tokens []string) (row, error) {
	r := row{page: page, date: date, description: description, tokens: tokens}
	switch {
	case date.IsZero():
		return r, errors.New("has no date")
	case description == "":
		return r, errors.New("has no description")
	}
	var err error
	if r.amount, err = money.Parse(tokens[0], 2); err != nil {
		return r, fmt.Errorf("has a bad amount: %w", err)
	}
	if len(tokens) == 2 {
		v, err := money.Parse(tokens[1], 2)
		if err != nil {
			return r, fmt.Errorf("has a bad balance: %w", err)
		}
		r.balance = &v
	}
	return r, nil
}

// signed returns the rows' amounts, withdrawals negative. The printed balances
// decide the signs; the -table columns are read only when the balances leave
// more than one way.
func signed(f statement.File, opening, closing money.Minor, rows []row) ([]money.Minor, error) {
	amounts, err := statement.ReadRows(opening, closing, readings(rows))
	var re *statement.ReadingError
	if err == nil || !errors.As(err, &re) {
		return amounts, err
	}
	name := func(i int) string { return fmt.Sprintf("row %d (%s)", i+1, rows[i].date.Format(time.DateOnly)) }
	if !re.Ambiguous {
		if re.Row == len(rows) {
			return nil, errors.New("the rows don't add up to the closing balance")
		}
		return nil, fmt.Errorf("the balance printed on %s doesn't follow from the rows before it", name(re.Row))
	}
	table, err := f.Text("-table")
	if err != nil {
		return nil, err
	}
	readColumns(table, rows)
	amounts, err = statement.ReadRows(opening, closing, readings(rows))
	switch {
	case err == nil || !errors.As(err, &re):
		return amounts, err
	case re.Ambiguous:
		return nil, fmt.Errorf("the rows up to %s can be read two ways, and the columns don't tell withdrawals from deposits", name(re.Row))
	}
	return nil, errors.New("the withdrawal and deposit columns don't agree with the printed balances")
}

// readings lists the ways to read each row: its column's sign, or both signs
// when the column isn't known. The printed deposits total adds nothing here:
// with the rows' amounts fixed, a balance already implies the deposits so far.
func readings(rows []row) [][]statement.Reading {
	out := make([][]statement.Reading, len(rows))
	for i, r := range rows {
		if r.sign != 0 {
			out[i] = []statement.Reading{{Amount: r.sign * r.amount, Balance: r.balance}}
			continue
		}
		out[i] = []statement.Reading{{Amount: r.amount, Balance: r.balance}, {Amount: -r.amount, Balance: r.balance}}
	}
	return out
}

// minColumnGap is the least distance, in characters, between the Withdrawals
// and Deposits columns. Amounts in one column start less than this apart even
// if they line up on the right (9.99 and 99,999.99 differ by 5).
const minColumnGap = 6

// readColumns sets the sign of the rows of each page whose amounts stand in
// exactly two columns of the -table text: Withdrawals on the left, Deposits on
// the right. Columns move from page to page, so only amounts on one page are
// compared. The other rows keep sign 0.
func readColumns(table string, rows []row) {
	pages := strings.Split(table, pageBreak)
	for len(rows) > 0 {
		page := rows[0].page
		n := 1
		for n < len(rows) && rows[n].page == page {
			n++
		}
		if page < len(pages) {
			setSigns(rows[:n], amountStarts(pages[page], rows[:n]))
		}
		rows = rows[n:]
	}
}

// amountStarts returns the column at which each row's amount starts on its
// -table page, or nil when the page doesn't end in the same rows. The summary
// and the Opening Balance row come before the rows; the Closing Balance is
// printed with "$", so it isn't a token.
func amountStarts(page string, rows []row) []int {
	type printed struct {
		tokens []string
		starts []int
	}
	var lines []printed
	for line := range strings.SplitSeq(page, "\n") {
		var l printed
		for _, at := range wordRe.FindAllStringIndex(line, -1) {
			if word := line[at[0]:at[1]]; tokenRe.MatchString(word) {
				l.tokens = append(l.tokens, word)
				l.starts = append(l.starts, utf8.RuneCountInString(line[:at[0]]))
			}
		}
		if len(l.tokens) > 0 {
			lines = append(lines, l)
		}
	}
	if len(lines) < len(rows) {
		return nil
	}
	lines = lines[len(lines)-len(rows):]
	starts := make([]int, len(rows))
	for i, r := range rows {
		l, k := lines[i], len(lines[i].tokens)-len(r.tokens)
		if k < 0 || !slices.Equal(l.tokens[k:], r.tokens) {
			return nil
		}
		starts[i] = l.starts[k]
	}
	return starts
}

// setSigns gives each row the sign of its column when starts fall into exactly
// two columns.
func setSigns(rows []row, starts []int) {
	sorted := slices.Sorted(slices.Values(starts))
	gaps, deposits := 0, 0
	for i := 1; i < len(sorted); i++ {
		if sorted[i]-sorted[i-1] >= minColumnGap {
			gaps++
			deposits = sorted[i]
		}
	}
	if gaps != 1 {
		return
	}
	for i := range rows {
		rows[i].sign = -1
		if starts[i] >= deposits {
			rows[i].sign = 1
		}
	}
}
