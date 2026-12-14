// Package ledgertest holds helpers for tests of packages that sit above
// ledger. Tests inside package ledger keep their own helpers, since importing
// this package from there would be an import cycle.
package ledgertest

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"finex/internal/ledger"
	"finex/internal/money"
	"finex/internal/parsers/wise"
	"finex/internal/reconcile"
	"finex/internal/statement"
)

// Open opens an empty ledger in a temp dir and closes it when the test ends.
func Open(t *testing.T) *ledger.Ledger {
	t.Helper()
	l, err := ledger.Open(filepath.Join(t.TempDir(), "finex.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}

// Txns returns the stored rows of an account or fails the test.
func Txns(t *testing.T, l *ledger.Ledger, account string) []ledger.Txn {
	t.Helper()
	x, err := l.Txns(account)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

// Pairs returns every stored pair or fails the test.
func Pairs(t *testing.T, l *ledger.Ledger) []ledger.Pair {
	t.Helper()
	ps, err := l.Pairs()
	if err != nil {
		t.Fatal(err)
	}
	return ps
}

// SetCategory gives one row a category and labels by hand, or fails the test.
func SetCategory(t *testing.T, l *ledger.Ledger, id int64, cat string, labels ...string) {
	t.Helper()
	if err := l.SetCategoryEach([]ledger.CategoryChange{{ID: id, Category: cat, Labels: labels}}); err != nil {
		t.Fatal(err)
	}
}

// Row is one synthetic row for Store. Date and Posted are YYYY-MM-DD; an
// empty Posted is the zero time.
type Row struct {
	Account, Date, Posted string
	Amount                money.Minor
	Desc, Source          string
}

var fileSeq atomic.Int64

// Store ingests rows at time at as one file of parser "sample-csv", one
// statement per account, each in the account's own currency and kind. It
// returns the new row ids in the order of rows.
func Store(t *testing.T, l *ledger.Ledger, at time.Time, rows ...Row) []int64 {
	t.Helper()
	return StoreFormat(t, l, at, "sample-csv", rows...)
}

// StoreFormat is Store for a file read by parser parserID.
func StoreFormat(t *testing.T, l *ledger.Ledger, at time.Time, parserID string, rows ...Row) []int64 {
	t.Helper()
	var recs []ledger.StatementRecord
	idx := map[string]int{}
	for _, x := range rows {
		date, posted := Date(x.Date), Date(x.Posted)
		i, ok := idx[x.Account]
		if !ok {
			a, _, err := l.Account(x.Account)
			if err != nil {
				t.Fatal(err)
			}
			i = len(recs)
			idx[x.Account] = i
			recs = append(recs, ledger.StatementRecord{AccountID: x.Account, IDMethod: "content",
				St: statement.Statement{Currency: a.Currency, Kind: a.Kind, From: date, To: date}})
		}
		st := &recs[i].St
		st.Txns = append(st.Txns, statement.Txn{Date: date, Posted: posted, Amount: x.Amount, Description: x.Desc, SourceID: x.Source})
		if date.Before(st.From) {
			st.From = date
		}
		if date.After(st.To) {
			st.To = date
		}
	}
	sha := fmt.Sprintf("file-%d", fileSeq.Add(1))
	if _, err := l.Ingest(ledger.FileRecord{SHA: sha, Name: sha, ParserID: parserID, IngestedAt: at}, recs); err != nil {
		t.Fatal(err)
	}
	// Each statement's rows are stored in order, so the ids of an account's
	// newest statement, sorted, are this file's.
	newest := map[string][]int64{}
	for acct := range idx {
		newest[acct] = newestIDs(t, l, acct)
	}
	ids := make([]int64, len(rows))
	taken := map[string]int{}
	for i, x := range rows {
		ids[i] = newest[x.Account][taken[x.Account]]
		taken[x.Account]++
	}
	return ids
}

// Statement stores one statement with no rows for the account, in its own
// file, and returns its id. from and to are YYYY-MM-DD; a nil opening is one
// the statement doesn't print.
func Statement(t *testing.T, l *ledger.Ledger, account, from, to string, opening *money.Minor) int64 {
	t.Helper()
	a, _, err := l.Account(account)
	if err != nil {
		t.Fatal(err)
	}
	sha := fmt.Sprintf("file-%d", fileSeq.Add(1))
	st := statement.Statement{Currency: a.Currency, Kind: a.Kind, From: Date(from), To: Date(to), Opening: opening}
	if _, err := l.Ingest(ledger.FileRecord{SHA: sha, Name: sha, ParserID: "sample-csv", IngestedAt: st.To},
		[]ledger.StatementRecord{{AccountID: account, IDMethod: "content", St: st}}); err != nil {
		t.Fatal(err)
	}
	return newestStatement(t, l, account)
}

// newestStatement returns the id of the account's latest stored statement.
func newestStatement(t *testing.T, l *ledger.Ledger, account string) int64 {
	t.Helper()
	sts, err := l.Statements(account)
	if err != nil {
		t.Fatal(err)
	}
	var last int64
	for _, s := range sts {
		last = max(last, s.ID)
	}
	return last
}

// newestIDs returns the row ids of the account's latest statement, ascending.
func newestIDs(t *testing.T, l *ledger.Ledger, account string) []int64 {
	t.Helper()
	last := newestStatement(t, l, account)
	var ids []int64
	for _, x := range Txns(t, l, account) {
		if x.StatementID == last {
			ids = append(ids, x.ID)
		}
	}
	slices.Sort(ids)
	return ids
}

// Date reads a YYYY-MM-DD date as UTC midnight; "" is the zero time. It
// panics on anything else, so it works outside a test function too.
func Date(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return d
}

// WiseFixture reads a file from the Wise parser's testdata. The path is
// relative to a test in internal/<package>.
func WiseFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "parsers", "wise", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// IngestWise parses data as a Wise statement file called name, checks it
// against its balance proof, and stores it for the account at time at.
func IngestWise(t *testing.T, l *ledger.Ledger, accountID, name string, data []byte, at time.Time) {
	t.Helper()
	p := wise.Parser()
	sts, err := p.Parse(statement.NewFile(name, data, nil))
	if err != nil {
		t.Fatal(err)
	}
	var recs []ledger.StatementRecord
	for _, st := range sts {
		recs = append(recs, ledger.StatementRecord{AccountID: accountID, IDMethod: "content", St: st, Problems: reconcile.Check(st, p.Proof)})
	}
	if _, err := l.Ingest(ledger.FileRecord{SHA: ledger.FileSHA(data), Name: name, ParserID: p.ID, IngestedAt: at}, recs); err != nil {
		t.Fatal(err)
	}
}
