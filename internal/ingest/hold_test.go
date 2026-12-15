package ingest

import (
	"testing"
	"time"

	"finex/internal/ledger"
	"finex/internal/ledger/ledgertest"
	"finex/internal/money"
	"finex/internal/parsers"
	"finex/internal/statement"
)

var chequing = []statement.Kind{statement.Chequing}

// txn is a parsed row of the hold tests' statements.
func txn(date string, amount money.Minor, desc, source string) statement.Txn {
	return statement.Txn{Date: ledgertest.Date(date), Amount: amount, Description: desc, SourceID: source}
}

// march is a clean statement for wallet "chq" that starts the day after the
// one holdLedger stores.
func march() statement.Statement {
	st := statement.Statement{Account: "00001111", Currency: "CAD", Kind: statement.Chequing, IDMethod: "content",
		From: ledgertest.Date("2026-02-05"), To: ledgertest.Date("2026-03-04"),
		Txns: []statement.Txn{txn("2026-02-06", -500, "Sample Shop", "N1"), txn("2026-02-20", 2000, "Sample Pay", "N2")}}
	return balanced(st)
}

// balanced sets st's balances so its rows add up to them.
func balanced(st statement.Statement) statement.Statement {
	opening := money.Minor(10000)
	closing := opening + st.RowsSum()
	st.Opening, st.Closing = &opening, &closing
	return st
}

// holdLedger holds wallet "chq", identified by 1111, wallet "other", which
// fits any account number, and a statement of each. The one in "chq" runs
// from 2026-01-05 to 2026-02-04.
func holdLedger(t *testing.T) *ledger.Ledger {
	t.Helper()
	led := ledgertest.Open(t)
	reg := bankOf(chequing, statement.ProofNone)
	for _, a := range []ledger.Account{{ID: "chq", Match: "1111"}, {ID: "other"}} {
		a.Institution, a.Kind, a.Formats, a.Currency, a.Wallet = "Test", statement.Chequing, []string{"test-bank"}, "CAD", a.ID
		if err := led.AddAccount(reg, a); err != nil {
			t.Fatal(err)
		}
	}
	ledgertest.StoreFormat(t, led, now, "test-bank",
		ledgertest.Row{Account: "chq", Date: "2026-01-05", Amount: -100, Desc: "Sample Cafe", Source: "S1"},
		ledgertest.Row{Account: "chq", Date: "2026-01-20", Amount: -200, Desc: "Sample Fee"},
		ledgertest.Row{Account: "chq", Date: "2026-02-04", Amount: -300, Desc: "Sample Shop", Source: "S2"},
		ledgertest.Row{Account: "other", Date: "2026-01-05", Amount: -100, Desc: "Sample Cafe", Source: "S1"})
	return led
}

var bankFile = statement.NewFile("sample.pdf", []byte("sample"), nil)

func TestPlannedKnown(t *testing.T) {
	led := holdLedger(t)
	known := func(account string, rows ...statement.Txn) int {
		t.Helper()
		st := march()
		st.Txns = rows
		reg := bankOf(chequing, statement.ProofNone, st)
		p := Prepare(reg, led, bankFile)
		if len(p.Statements) != 1 || p.Statements[0].AccountID != "chq" {
			t.Fatalf("preview = %+v, want one statement for chq", p)
		}
		p.Statements[0].AccountID = account
		return Revise(reg, led, p).Statements[0].Known
	}
	s1, s2 := txn("2026-01-05", -100, "Sample Cafe", "S1"), txn("2026-02-04", -300, "Sample Shop", "S2")
	n1 := txn("2026-02-06", -500, "Sample Shop", "N1")
	corrected := s2
	corrected.Amount = -301
	for _, tc := range []struct {
		name, account string
		rows          []statement.Txn
		want          int
	}{
		{"two of three stored", "chq", []statement.Txn{s1, s2, n1}, 2},
		{"other amount", "chq", []statement.Txn{s1, corrected, n1}, 1},
		{"no SourceID", "chq", []statement.Txn{txn("2026-01-20", -200, "Sample Fee", ""), s1}, 1},
		{"no account", "", []statement.Txn{s1, s2, n1}, 0},
		{"another account", "other", []statement.Txn{s1, s2, n1}, 1},
	} {
		if got := known(tc.account, tc.rows...); got != tc.want {
			t.Errorf("%s: Known = %d, want %d", tc.name, got, tc.want)
		}
	}
}

// TestHold changes one thing of a clean statement per case, so each rule is
// seen to hold a file back alone. Each preview reaches Hold with its findings
// wiped, as a stale or forged one would.
func TestHold(t *testing.T) {
	const (
		dates    = "the file doesn't give its dates"
		wallet   = "finex can't tell which wallet it belongs to"
		unproven = "the bank printed no balances to check it against"
		waits    = "its dates overlap another file waiting in the list"
	)
	span := func(account, from, to string) []Span {
		return []Span{{AccountID: account, From: ledgertest.Date(from), To: ledgertest.Date(to)}}
	}
	for _, tc := range []struct {
		name    string
		proof   statement.Proof // ProofStatement when zero, unless none
		none    bool            // the parser has ProofNone
		st      func(*statement.Statement)
		edit    func(*Preview) // a change made after Prepare
		led     func(*testing.T, *ledger.Ledger)
		waiting []Span
		want    string
	}{
		{name: "clean, the day after a stored statement"},
		{name: "no statements", edit: func(p *Preview) { p.Statements = nil }, want: "it has no transactions"},
		{name: "no rows", st: func(st *statement.Statement) { st.Txns = nil; *st = balanced(*st) }, want: "it has no transactions"},
		{name: "no account number", st: func(st *statement.Statement) { st.Account = "" }, want: wallet},
		{name: "another wallet picked", edit: func(p *Preview) { p.Statements[0].AccountID = "other" }, want: wallet},
		{name: "dates typed by hand", edit: func(p *Preview) { p.Statements[0].NeedsPeriod = true }, want: dates},
		{name: "no From", edit: func(p *Preview) { p.Statements[0].St.From = time.Time{} }, want: dates},
		{name: "no To", edit: func(p *Preview) { p.Statements[0].St.To = time.Time{} }, want: dates},
		{name: "To before From", st: func(st *statement.Statement) { st.From, st.To = st.To, st.From }, want: dates},
		{name: "one day, From at a later hour", st: func(st *statement.Statement) {
			st.From, st.To = ledgertest.Date("2026-02-05").Add(9*time.Hour), ledgertest.Date("2026-02-05")
		}},
		{name: "refused", led: func(t *testing.T, led *ledger.Ledger) {
			// The first export opened after the statement's first row.
			id := ledgertest.Txns(t, led, "chq")[0].ID
			if _, err := led.ConfirmBatch("chq", []int64{id}, nil, ledgertest.Date("2026-02-10"), now); err != nil {
				t.Fatal(err)
			}
		}, want: "a statement in it can't be added"},
		{name: "no opening", proof: statement.ProofRunning, st: func(st *statement.Statement) {
			seed := *st.Opening + st.Txns[0].Amount
			st.Txns[0].Balance, st.Opening = &seed, nil
		}, want: unproven},
		{name: "no closing", proof: statement.ProofRunning, st: func(st *statement.Statement) {
			st.Txns[1].Balance, st.Closing = st.Closing, nil
		}, want: unproven},
		{name: "opening worked out from the closing", proof: statement.ProofFinal, want: unproven},
		{name: "format with no proof", none: true, want: unproven},
		{name: "running balances that add up", proof: statement.ProofRunning},
		{name: "one row with a running balance", proof: statement.ProofRunning, st: func(st *statement.Statement) {
			st.Txns = st.Txns[:1]
			*st = balanced(*st)
			st.Txns[0].Balance = st.Closing
		}, want: unproven},
		{name: "doesn't add up", st: func(st *statement.Statement) { *st.Closing++ }, want: "its balances don't add up"},
		{name: "shares a day with a stored statement", st: func(st *statement.Statement) { st.From = ledgertest.Date("2026-02-04") },
			want: "its dates overlap a statement already in this wallet"},
		{name: "shares that day at a later hour", st: func(st *statement.Statement) { st.From = ledgertest.Date("2026-02-04").Add(9 * time.Hour) },
			want: "its dates overlap a statement already in this wallet"},
		{name: "shares a day with a waiting file", waiting: span("chq", "2026-03-04", "2026-04-03"), want: waits},
		{name: "the day before a waiting file", waiting: span("chq", "2026-03-05", "2026-04-03")},
		{name: "waiting file of another wallet", waiting: span("other", "2026-03-04", "2026-04-03")},
		{name: "every row known", st: func(st *statement.Statement) {
			st.Txns = []statement.Txn{txn("2026-02-04", -300, "Sample Shop", "S2")}
			*st = balanced(*st)
		}, want: "all its rows are already in this wallet"},
		{name: "one row known", st: func(st *statement.Statement) {
			st.Txns[0] = txn("2026-02-04", -300, "Sample Shop", "S2")
			*st = balanced(*st)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			led := holdLedger(t)
			if tc.led != nil {
				tc.led(t, led)
			}
			st := march()
			if tc.st != nil {
				tc.st(&st)
			}
			proof := tc.proof
			if proof == statement.ProofNone && !tc.none {
				proof = statement.ProofStatement
			}
			reg := bankOf(chequing, proof, st)
			p := Prepare(reg, led, bankFile)
			if tc.edit != nil {
				tc.edit(&p)
			}
			for i := range p.Statements {
				pl := &p.Statements[i]
				pl.Problems, pl.Refused, pl.Known = nil, "", 0
			}
			if got, err := Hold(reg, led, p, tc.waiting); err != nil || got != tc.want {
				t.Errorf("Hold = %q, %v; want %q\npreview: %+v", got, err, tc.want, p)
			}
		})
	}
}

func TestHoldTwoStatements(t *testing.T) {
	next := march()
	next.From, next.To = ledgertest.Date("2026-03-05"), ledgertest.Date("2026-04-04")
	next.Txns = []statement.Txn{txn("2026-03-06", -700, "Sample Shop", "N3")}
	next = balanced(next)
	overlapping := next
	overlapping.From = ledgertest.Date("2026-03-04")
	off := next
	closing := *next.Closing + 1
	off.Closing = &closing
	for _, tc := range []struct {
		name string
		sts  []statement.Statement
		want string
	}{
		{"both clean", []statement.Statement{march(), next}, ""},
		{"second doesn't add up", []statement.Statement{march(), off}, "its balances don't add up"},
		{"they share a day", []statement.Statement{march(), overlapping}, "its dates overlap another file waiting in the list"},
	} {
		led := holdLedger(t)
		reg := bankOf(chequing, statement.ProofStatement, tc.sts...)
		if got, err := Hold(reg, led, Prepare(reg, led, bankFile), nil); err != nil || got != tc.want {
			t.Errorf("%s: Hold = %q, %v; want %q", tc.name, got, err, tc.want)
		}
	}
}

// A preview that can't be committed is an error, never "nothing holds it".
func TestHoldRefusesUnusablePreviews(t *testing.T) {
	led := holdLedger(t)
	reg := bankOf(chequing, statement.ProofStatement, march())
	for _, spoil := range []func(*Preview){
		func(p *Preview) { p.Duplicate = &ledger.FileRecord{Name: "x"} },
		func(p *Preview) { p.ParserID = "gone" },
	} {
		p := Prepare(reg, led, bankFile)
		spoil(&p)
		if got, err := Hold(reg, led, p, nil); err == nil {
			t.Errorf("Hold(%+v) = %q, want an error", p, got)
		}
	}
}

func TestIngestStoresSource(t *testing.T) {
	led := testLedger(t)
	reg := parsers.Registry()
	src := ledger.FileSource{Path: `C:\in\all.zip`, Entry: "jan/a.csv", Auto: true}
	parsed := Parse(reg, cadFixture(t, cadName))
	parsed.Source = src
	mustCommit(t, led, Check(reg, led, parsed))

	if f, ok, err := led.FileBySHA(parsed.SHA); err != nil || !ok || f.FileSource != src {
		t.Errorf("FileBySHA = %+v, %v, %v; want source %+v", f, ok, err, src)
	}
	files, err := led.StatementFiles("wise-cad")
	if err != nil || len(files) != 1 {
		t.Fatalf("StatementFiles = %v, %v; want one", files, err)
	}
	for _, f := range files {
		if f.Path != src.Path || !f.Auto {
			t.Errorf("StatementFile = %+v, want the path and Auto of %+v", f, src)
		}
	}
	if p := Check(reg, led, parsed); p.Duplicate == nil || p.Source != src {
		t.Errorf("duplicate's preview = %+v, want it to keep its source", p)
	}
}

// TestHoldNoActivity: a statement with no rows passes only when the bank says
// there was no activity and it opens on the wallet's last closing balance.
func TestHoldNoActivity(t *testing.T) {
	const (
		empty = "it has no transactions"
		loose = "it has no transactions, and doesn't open on this wallet's last closing balance"
	)
	for _, tc := range []struct {
		name  string
		proof statement.Proof
		first bool // the wallet's last statement prints no closing balance
		st    func(*statement.Statement)
		want  string
	}{
		{name: "follows on", proof: statement.ProofStatement},
		{name: "the bank doesn't say so", proof: statement.ProofStatement, st: func(st *statement.Statement) { st.NoActivity = false }, want: empty},
		{name: "no balances before it", proof: statement.ProofStatement, first: true, want: loose},
		{name: "another balance", proof: statement.ProofStatement, st: func(st *statement.Statement) { *st = balanced(*st) }, want: loose},
		{name: "older than the last statement", proof: statement.ProofStatement, st: func(st *statement.Statement) {
			st.From, st.To = ledgertest.Date("2025-12-05"), ledgertest.Date("2026-01-04")
		}, want: loose},
		{name: "closes elsewhere", proof: statement.ProofStatement, st: func(st *statement.Statement) {
			closing := *st.Closing + 1
			st.Closing = &closing
		}, want: "its balances don't add up"},
		{name: "the period again", proof: statement.ProofStatement, st: func(st *statement.Statement) { st.From, st.To = march().From, march().To },
			want: "a statement in it can't be added"},
		{name: "format that can't prove it", proof: statement.ProofRunning, want: "the bank printed no balances to check it against"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			led := holdLedger(t)
			if !tc.first {
				reg := bankOf(chequing, statement.ProofStatement, march())
				p := Prepare(reg, led, statement.NewFile("march.pdf", []byte("march"), nil))
				if _, err := Commit(reg, led, p, now); err != nil {
					t.Fatal(err)
				}
			}
			st := march()
			st.From, st.To = ledgertest.Date("2026-03-05"), ledgertest.Date("2026-04-04")
			st.Txns, st.NoActivity = nil, true
			st.Opening, st.Closing = march().Closing, march().Closing
			if tc.st != nil {
				tc.st(&st)
			}
			reg := bankOf(chequing, tc.proof, st)
			if got, err := Hold(reg, led, Prepare(reg, led, bankFile), nil); err != nil || got != tc.want {
				t.Errorf("Hold = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}
