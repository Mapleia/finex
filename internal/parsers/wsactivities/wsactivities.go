// Package wsactivities reads Wealthsimple's activities export, one CSV that
// covers every account. It keeps only money movements (deposits, transfers,
// withdrawals) and gives one statement per account and currency. The export
// prints no balances and no row ids.
package wsactivities

import (
	"bytes"
	"cmp"
	"encoding/csv"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"finex/internal/money"
	"finex/internal/statement"
)

// fileName matches names like activities-export-2025-03-01.csv.
var fileName = regexp.MustCompile(`^activities-export-\d{4}-\d{2}-\d{2}\.csv$`)

// The columns the parser reads, found by header name, and the values it
// matches.
const (
	colDate        = "effective_date"
	colAccount     = "account_type"
	colActivity    = "activity_type"
	colDescription = "description"
	colCurrency    = "currency"
	colAmount      = "net_cash_amount"
	moneyMovement  = "MoneyMovement" // the only activity_type kept
	rowDateLayout  = time.DateOnly   // effective_date shape (assumed)
	utf8BOM        = "\xef\xbb\xbf"
)

// Parser returns the Wealthsimple activities-export parser.
func Parser() statement.Parser {
	return statement.Parser{
		ID:          "wealthsimple-activities-csv",
		Institution: "Wealthsimple",
		Format:      "CSV",
		Kinds:       []statement.Kind{statement.Investment},
		Proof:       statement.ProofNone,
		Detect:      detect,
		Parse:       parse,
	}
}

// reader returns a CSV reader over f's data without a leading UTF-8 BOM.
func reader(f statement.File) *csv.Reader {
	return csv.NewReader(bytes.NewReader(bytes.TrimPrefix(f.Data, []byte(utf8BOM))))
}

func detect(f statement.File) statement.Confidence {
	h, _ := reader(f).Read()
	if slices.Contains(h, colAccount) && slices.Contains(h, colActivity) && slices.Contains(h, colAmount) {
		return statement.Content
	}
	if fileName.MatchString(f.Name) {
		return statement.Name
	}
	return statement.None
}

// wallet is one (account_type, currency) pair.
type wallet struct{ account, currency string }

// parse returns one statement per wallet, sorted by account then currency,
// and no statements for a file with no money movements.
func parse(f statement.File) ([]statement.Statement, error) {
	r := reader(f)
	head, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("wsactivities: reading header: %w", err)
	}
	col := map[string]int{}
	for i, name := range head {
		col[name] = i
	}
	for _, name := range []string{colDate, colAccount, colActivity, colDescription, colCurrency, colAmount} {
		if _, ok := col[name]; !ok {
			return nil, fmt.Errorf("wsactivities: column %q not found", name)
		}
	}

	byWallet := map[wallet]*statement.Statement{}
	seen := map[string]int{} // SourceID base -> times seen in this file
	for line := 2; ; line++ {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("wsactivities: row %d: %w", line, err)
		}
		if strings.TrimSpace(rec[col[colActivity]]) != moneyMovement {
			continue
		}
		w := wallet{strings.TrimSpace(rec[col[colAccount]]), strings.TrimSpace(rec[col[colCurrency]])}
		tx, err := parseRow(rec, col, w)
		if err != nil {
			return nil, fmt.Errorf("wsactivities: row %d: %w", line, err)
		}
		// The export is cumulative and has no ids, so a row is keyed by its
		// content. The counter keeps two identical rows in one file apart and
		// gives them the same ids again when the file is re-dropped. The
		// description's whitespace is collapsed so re-spacing keeps the id.
		base := fmt.Sprintf("%s|%s|%s|%d|%s", w.account, w.currency, tx.Date.Format(time.DateOnly), tx.Amount, tx.Description)
		seen[base]++
		tx.SourceID = fmt.Sprintf("%s#%d", base, seen[base])

		s := byWallet[w]
		if s == nil {
			s = &statement.Statement{
				Account:  w.account,
				Currency: w.currency,
				Kind:     statement.Investment,
				IDMethod: "content",
			}
			byWallet[w] = s
		}
		s.Txns = append(s.Txns, tx)
	}

	keys := slices.SortedFunc(maps.Keys(byWallet), func(a, b wallet) int {
		return cmp.Or(cmp.Compare(a.account, b.account), cmp.Compare(a.currency, b.currency))
	})
	var out []statement.Statement
	for _, w := range keys {
		s := byWallet[w]
		slices.SortStableFunc(s.Txns, func(a, b statement.Txn) int { return a.Date.Compare(b.Date) })
		s.From, s.To = s.Txns[0].Date, s.Txns[len(s.Txns)-1].Date
		out = append(out, *s)
	}
	return out, nil
}

// parseRow reads a kept row's date, amount and description. An empty account
// or an unknown currency is an error.
func parseRow(rec []string, col map[string]int, w wallet) (statement.Txn, error) {
	if w.account == "" {
		return statement.Txn{}, fmt.Errorf("empty %s", colAccount)
	}
	decimals, ok := money.Decimals(w.currency)
	if !ok {
		return statement.Txn{}, fmt.Errorf("unsupported currency %q", w.currency)
	}
	date, err := time.Parse(rowDateLayout, rec[col[colDate]])
	if err != nil {
		return statement.Txn{}, err
	}
	// Signed as printed (assumed: positive = into the account).
	amount, err := money.Parse(rec[col[colAmount]], decimals)
	if err != nil {
		return statement.Txn{}, err
	}
	return statement.Txn{Date: date, Amount: amount, Description: strings.Join(strings.Fields(rec[col[colDescription]]), " ")}, nil
}
