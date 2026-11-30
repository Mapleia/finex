// Package wise reads Wise balance-statement CSV files, one currency balance
// per file. Wise also offers a "transaction history" export, which has no
// running balance and is refused with a hint to download the balance statement.
package wise

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"

	"finex/internal/money"
	"finex/internal/statement"
)

// fileName matches names like statement_11111111_CAD_2024-01-01_2024-01-31.csv
// and captures the balance id, currency and the two period dates.
var fileName = regexp.MustCompile(`^statement_(\d+)_([A-Z]{3})_(\d{4}-\d{2}-\d{2})_(\d{4}-\d{2}-\d{2})\.csv$`)

// Parser returns the Wise balance-statement parser.
func Parser() statement.Parser {
	return statement.Parser{
		ID:          "wise-balance-csv",
		Institution: "Wise",
		Format:      "CSV",
		Kinds:       []statement.Kind{statement.Multicurrency},
		Proof:       statement.ProofRunning,
		SharedIDs:   true, // a conversion's TransferWise ID is on both balances' rows
		Detect:      detect,
		Parse:       parse,
		Reject:      reject,
	}
}

// header reads the first CSV record of f, ignoring a leading UTF-8 BOM.
func header(f statement.File) []string {
	data := bytes.TrimPrefix(f.Data, []byte("\xef\xbb\xbf"))
	rec, err := csv.NewReader(bytes.NewReader(data)).Read()
	if err != nil {
		return nil
	}
	return rec
}

func detect(f statement.File) statement.Confidence {
	h := header(f)
	if slices.Contains(h, "TransferWise ID") && slices.Contains(h, "Running Balance") {
		return statement.Content
	}
	return statement.None
}

func reject(f statement.File) string {
	h := header(f)
	if len(h) >= 4 && h[0] == "ID" && h[1] == "Status" && h[2] == "Direction" && h[3] == "Created on" {
		return "this is Wise's transaction history; download the balance statement (CSV) for each currency instead"
	}
	return ""
}

// parse returns no statements for a file with a header and no rows (a balance
// that was never used) and one statement otherwise.
func parse(f statement.File) ([]statement.Statement, error) {
	data := bytes.TrimPrefix(f.Data, []byte("\xef\xbb\xbf"))
	r := csv.NewReader(bytes.NewReader(data))
	head, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("wise: reading header: %w", err)
	}
	col := map[string]int{}
	for i, name := range head {
		col[name] = i
	}
	for _, name := range []string{"TransferWise ID", "Date", "Amount", "Currency", "Description", "Running Balance"} {
		if _, ok := col[name]; !ok {
			return nil, fmt.Errorf("wise: column %q not found", name)
		}
	}

	var s statement.Statement
	for line := 2; ; line++ {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("wise: row %d: %w", line, err)
		}
		cur := rec[col["Currency"]]
		if s.Currency == "" {
			s.Currency = cur
		} else if cur != s.Currency {
			return nil, fmt.Errorf("wise: row %d: currency %s in a %s statement", line, cur, s.Currency)
		}
		tx, err := parseRow(rec, col, cur)
		if err != nil {
			return nil, fmt.Errorf("wise: row %d: %w", line, err)
		}
		s.Txns = append(s.Txns, tx)
	}
	if len(s.Txns) == 0 {
		return nil, nil
	}

	// Wise lists the newest row first; statements are oldest first.
	slices.Reverse(s.Txns)
	oldest := s.Txns[0]
	opening := *oldest.Balance - oldest.Amount
	closing := *s.Txns[len(s.Txns)-1].Balance
	s.Opening, s.Closing = &opening, &closing
	s.Kind = statement.Multicurrency

	if m := fileName.FindStringSubmatch(f.Name); m != nil && m[2] == s.Currency {
		s.Account, s.IDMethod = m[1], "content"
		if s.From, err = time.Parse(time.DateOnly, m[3]); err != nil {
			return nil, fmt.Errorf("wise: file name: %w", err)
		}
		if s.To, err = time.Parse(time.DateOnly, m[4]); err != nil {
			return nil, fmt.Errorf("wise: file name: %w", err)
		}
	} else {
		s.From, s.To = oldest.Date, s.Txns[len(s.Txns)-1].Date
	}
	return []statement.Statement{s}, nil
}

// parseRow turns one CSV record into a Txn.
func parseRow(rec []string, col map[string]int, currency string) (statement.Txn, error) {
	decimals, err := money.DecimalsOf(currency)
	if err != nil {
		return statement.Txn{}, err
	}
	date, err := time.Parse("02-01-2006", rec[col["Date"]])
	if err != nil {
		return statement.Txn{}, err
	}
	amount, err := money.Parse(rec[col["Amount"]], decimals)
	if err != nil {
		return statement.Txn{}, err
	}
	text := rec[col["Running Balance"]]
	if strings.TrimSpace(text) == "" {
		return statement.Txn{}, errors.New("no running balance")
	}
	balance, err := money.Parse(text, decimals)
	if err != nil {
		return statement.Txn{}, err
	}
	// Wise reuses one TransferWise ID for a card charge and its refund, so the
	// direction is part of the SourceID. Transfer pairing strips it again. A
	// row with no ID gets no SourceID, so it is keyed by position instead.
	id := rec[col["TransferWise ID"]]
	if id != "" {
		if amount < 0 {
			id += "/out"
		} else {
			id += "/in"
		}
	}
	return statement.Txn{
		Date:        date,
		Amount:      amount,
		Description: rec[col["Description"]],
		SourceID:    id,
		Balance:     &balance,
	}, nil
}
