package pairing

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"finex/internal/ledger"
	"finex/internal/money"
	"finex/internal/statement"
)

var now = time.Date(2024, 12, 1, 0, 0, 0, 0, time.UTC)

// d reads a YYYY-MM-DD date; "" is the zero time.
func d(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return t
}

// newLedger holds chq, visa, wise-cad, tfsa (CAD), wise-usd (USD) and, when
// mirrored is set, gic (CAD mirrored, wallet "Sample GIC").
func newLedger(t *testing.T, mirrored bool) *ledger.Ledger {
	t.Helper()
	l, err := ledger.Open(filepath.Join(t.TempDir(), "finex.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	reg := &statement.Registry{}
	reg.Add(statement.Parser{ID: "sample-csv", Institution: "Sample Bank", Format: "CSV", Kinds: []statement.Kind{
		statement.Chequing, statement.Credit, statement.Multicurrency, statement.Investment}})
	accts := []ledger.Account{
		{ID: "chq", Kind: statement.Chequing, Currency: "CAD", Match: "1111"},
		{ID: "visa", Kind: statement.Credit, Currency: "CAD", Match: "2222"},
		{ID: "wise-cad", Kind: statement.Multicurrency, Currency: "CAD", Match: "3333"},
		{ID: "wise-usd", Kind: statement.Multicurrency, Currency: "USD", Match: "4444"},
		{ID: "tfsa", Kind: statement.Investment, Currency: "CAD", Match: "5555"},
	}
	for _, a := range accts {
		a.Institution, a.Formats, a.Wallet = "Sample Bank", []string{"sample-csv"}, "Wallet "+a.ID
		if err := l.AddAccount(reg, a); err != nil {
			t.Fatal(err)
		}
	}
	if mirrored {
		addMirrored(t, l, "gic", "Sample GIC")
	}
	return l
}

func addMirrored(t *testing.T, l *ledger.Ledger, id, wallet string) {
	t.Helper()
	if err := l.AddAccount(&statement.Registry{}, ledger.Account{ID: id, Institution: "Sample Bank",
		Kind: statement.Mirrored, Currency: "CAD", Wallet: wallet}); err != nil {
		t.Fatal(err)
	}
}

// r is one row to commit.
type r struct {
	account, date, posted string
	amount                money.Minor
	desc, source          string
}

var fileSeq int

// commit stores rows as one file, one statement per account, and returns
// their ids in order.
func commit(t *testing.T, l *ledger.Ledger, rows ...r) []int64 {
	t.Helper()
	fileSeq++
	var recs []ledger.StatementRecord
	idx := map[string]int{}
	for _, x := range rows {
		i, ok := idx[x.account]
		if !ok {
			a, _, err := l.Account(x.account)
			if err != nil {
				t.Fatal(err)
			}
			i = len(recs)
			idx[x.account] = i
			recs = append(recs, ledger.StatementRecord{AccountID: x.account, IDMethod: "content",
				St: statement.Statement{Currency: a.Currency, Kind: a.Kind, From: d(x.date), To: d(x.date)}})
		}
		st := &recs[i].St
		st.Txns = append(st.Txns, statement.Txn{Date: d(x.date), Posted: d(x.posted), Amount: x.amount, Description: x.desc, SourceID: x.source})
		if d(x.date).Before(st.From) {
			st.From = d(x.date)
		}
		if d(x.date).After(st.To) {
			st.To = d(x.date)
		}
	}
	sha := fmt.Sprintf("file-%d", fileSeq)
	if _, err := l.Ingest(ledger.FileRecord{SHA: sha, Name: sha, ParserID: "sample-csv", IngestedAt: now}, recs); err != nil {
		t.Fatal(err)
	}
	// Each statement's rows are stored in order, so the newest ids per
	// account are this file's.
	ids := make([]int64, len(rows))
	seen := map[string]int{}
	for i, x := range rows {
		txns := mustTxns(t, l, x.account)
		var mine []int64
		for _, tx := range txns {
			if tx.StatementID == lastStatement(t, l, x.account) {
				mine = append(mine, tx.ID)
			}
		}
		slices.Sort(mine)
		ids[i] = mine[seen[x.account]]
		seen[x.account]++
	}
	return ids
}

func lastStatement(t *testing.T, l *ledger.Ledger, account string) int64 {
	t.Helper()
	sts, err := l.Statements(account)
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	for _, s := range sts {
		id = max(id, s.ID)
	}
	return id
}

func one(t *testing.T, l *ledger.Ledger, x r) int64 { t.Helper(); return commit(t, l, x)[0] }

func mustTxns(t *testing.T, l *ledger.Ledger, account string) []ledger.Txn {
	t.Helper()
	x, err := l.Txns(account)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

// txn returns the stored row id.
func txn(t *testing.T, l *ledger.Ledger, id int64) ledger.Txn {
	t.Helper()
	accts, err := l.Accounts()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range accts {
		for _, x := range mustTxns(t, l, a.ID) {
			if x.ID == id {
				return x
			}
		}
	}
	t.Fatalf("txn %d not found", id)
	return ledger.Txn{}
}

func mustPairs(t *testing.T, l *ledger.Ledger) []ledger.Pair {
	t.Helper()
	ps, err := l.Pairs()
	if err != nil {
		t.Fatal(err)
	}
	return ps
}

func live(t *testing.T, l *ledger.Ledger) []ledger.Pair {
	t.Helper()
	var out []ledger.Pair
	for _, p := range mustPairs(t, l) {
		if !p.Refused {
			out = append(out, p)
		}
	}
	return out
}

func auto(t *testing.T, l *ledger.Ledger) Result {
	t.Helper()
	res, err := Auto(l, now)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func questions(t *testing.T, l *ledger.Ledger) []Question {
	t.Helper()
	q, err := Questions(l)
	if err != nil {
		t.Fatal(err)
	}
	return q
}

func offers(t *testing.T, l *ledger.Ledger) []Offer {
	t.Helper()
	o, err := Offers(l)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func pending(t *testing.T, l *ledger.Ledger) []Pairing {
	t.Helper()
	p, err := Pending(l)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func setCat(t *testing.T, l *ledger.Ledger, id int64, cat string) {
	t.Helper()
	if err := l.SetCategory([]int64{id}, cat, nil); err != nil {
		t.Fatal(err)
	}
}

func export(t *testing.T, l *ledger.Ledger, id int64) {
	t.Helper()
	x := txn(t, l, id)
	if _, err := l.ConfirmBatch(x.AccountID, []int64{id}, nil, d("2024-01-01"), now); err != nil {
		t.Fatal(err)
	}
}

func candIDs(q Question) []int64 {
	var ids []int64
	for _, c := range q.Candidates {
		ids = append(ids, c.Txn.ID)
	}
	return ids
}

func TestAutoByID(t *testing.T) {
	l := newLedger(t, false)
	ids := commit(t, l,
		r{"wise-cad", "2024-01-10", "", -10000, "Converted 100.00 CAD to 73.50 USD", "BALANCE-4/out"},
		r{"wise-usd", "2024-01-10", "", 7350, "Converted 100.00 CAD to 73.50 USD", "BALANCE-4/in"},
		r{"wise-cad", "2024-01-10", "", -60, "Fee", "FEE-BALANCE-4/out"},
	)
	if got := auto(t, l); got != (Result{ByID: 1}) {
		t.Fatalf("Auto = %+v", got)
	}
	ps := live(t, l)
	if len(ps) != 1 || ps[0].OutID != ids[0] || ps[0].InID != ids[1] || ps[0].How != ledger.ByID {
		t.Errorf("Pairs = %+v", ps)
	}
	for _, id := range ids[:2] {
		if c := txn(t, l, id).Category; c != ledger.TransferCategory {
			t.Errorf("txn %d Category = %q", id, c)
		}
	}
	if c := txn(t, l, ids[2]).Category; c != "" {
		t.Errorf("fee Category = %q", c)
	}
}

func TestAutoByAmount(t *testing.T) {
	l := newLedger(t, false)
	ids := commit(t, l,
		r{"chq", "2024-03-04", "", -35000, "PAYMENT SAMPLE VISA", ""},
		r{"visa", "2024-03-06", "2024-03-07", 35000, "PAYMENT THANK YOU", ""},
	)
	if got := auto(t, l); got != (Result{ByAmount: 1}) {
		t.Fatalf("Auto = %+v", got)
	}
	if ps := live(t, l); len(ps) != 1 || ps[0].OutID != ids[0] || ps[0].InID != ids[1] || ps[0].How != ledger.ByAmount {
		t.Errorf("Pairs = %+v", ps)
	}
}

func TestCardPaymentPairsWhateverTheWording(t *testing.T) {
	for _, wording := range []string{"PAYMENT THANK YOU", "PAYMENT RECEIVED", "Paiement reçu"} {
		t.Run(wording, func(t *testing.T) {
			l := newLedger(t, false)
			commit(t, l, r{"chq", "2024-03-04", "", -50000, "ONLINE BANKING PAYMENT", ""}, r{"visa", "2024-03-06", "", 50000, wording, ""})
			if got := auto(t, l); got != (Result{ByAmount: 1}) {
				t.Errorf("Auto = %+v", got)
			}
		})
	}
}

func TestBareWithdrawalPairs(t *testing.T) {
	l := newLedger(t, false)
	commit(t, l, r{"chq", "2024-02-01", "", -20000, "WITHDRAWAL", ""}, r{"wise-cad", "2024-02-02", "", 20000, "Received money", ""})
	if got := auto(t, l); got != (Result{ByAmount: 1}) {
		t.Errorf("Auto = %+v", got)
	}
}

func TestDescriptionSayingTransferIsNotEnough(t *testing.T) {
	l := newLedger(t, false)
	id := one(t, l, r{"chq", "2024-02-10", "", -7500, "TRANSFER", ""})
	if got := auto(t, l); got != (Result{}) {
		t.Errorf("Auto = %+v", got)
	}
	if ps := mustPairs(t, l); len(ps) != 0 {
		t.Errorf("Pairs = %+v", ps)
	}
	if c := txn(t, l, id).Category; c != "" {
		t.Errorf("Category = %q", c)
	}
	if q := questions(t, l); len(q) != 0 {
		t.Errorf("Questions = %+v", q)
	}
}

func TestWindowInclusive(t *testing.T) {
	for in, want := range map[string]int{"2024-05-06": 1, "2024-05-07": 0} {
		l := newLedger(t, false)
		commit(t, l, r{"chq", "2024-05-01", "", -4200, "SAMPLE", ""}, r{"visa", in, "", 4200, "SAMPLE", ""})
		if got := auto(t, l); got.ByAmount != want {
			t.Errorf("in on %s: Auto = %+v, want ByAmount %d", in, got, want)
		}
		if q := questions(t, l); len(q) != 0 {
			t.Errorf("in on %s: Questions = %+v", in, q)
		}
	}
}

func TestWindowUsesPostedDate(t *testing.T) {
	l := newLedger(t, false)
	commit(t, l, r{"chq", "2024-05-01", "", -4200, "SAMPLE", ""}, r{"visa", "2024-05-08", "2024-05-06", 4200, "SAMPLE", ""})
	if got := auto(t, l); got != (Result{ByAmount: 1}) {
		t.Errorf("Auto = %+v", got)
	}
}

func TestAutoSkipsCategorized(t *testing.T) {
	l := newLedger(t, false)
	ids := commit(t, l, r{"wise-cad", "2024-05-01", "", -8000, "SAMPLE EWALLET TOPUP", ""}, r{"chq", "2024-05-03", "", 8000, "SAMPLE", ""})
	setCat(t, l, ids[0], "E-wallet")
	if got := auto(t, l); got != (Result{}) {
		t.Errorf("Auto = %+v", got)
	}
	if q := questions(t, l); len(q) != 0 {
		t.Errorf("Questions = %+v", q)
	}
}

func TestAutoSkipsOtherCurrencyAndSameAccount(t *testing.T) {
	l := newLedger(t, false)
	commit(t, l,
		r{"wise-usd", "2024-05-01", "", -2000, "SAMPLE", ""}, r{"chq", "2024-05-01", "", 2000, "SAMPLE", ""},
		r{"chq", "2024-05-02", "", -1500, "SAMPLE", ""}, r{"chq", "2024-05-02", "", 1500, "SAMPLE", ""})
	if got := auto(t, l); got != (Result{}) {
		t.Errorf("Auto = %+v", got)
	}
	if q := questions(t, l); len(q) != 0 {
		t.Errorf("Questions = %+v", q)
	}
}

// ambiguous stores two chq outs and one tfsa in, all of 500.00.
func ambiguous(t *testing.T, l *ledger.Ledger, month string) (invest, online, deposit int64) {
	t.Helper()
	ids := commit(t, l,
		r{"chq", "2024-" + month + "-01", "", -50000, "Transfer to SAMPLE INVEST", ""},
		r{"chq", "2024-" + month + "-02", "", -50000, "Online transfer", ""},
		r{"tfsa", "2024-" + month + "-03", "", 50000, "Deposit from SAMPLE BANK", ""})
	return ids[0], ids[1], ids[2]
}

func TestAutoAmbiguousAsks(t *testing.T) {
	l := newLedger(t, false)
	invest, online, deposit := ambiguous(t, l, "04")
	if got := auto(t, l); got != (Result{}) {
		t.Fatalf("Auto = %+v", got)
	}
	q := questions(t, l)
	if len(q) != 1 || q[0].Row.Txn.ID != deposit || !reflect.DeepEqual(candIDs(q[0]), []int64{online, invest}) {
		t.Fatalf("Questions = %+v", q)
	}
	if q[0].Row.Wallet != "Wallet tfsa" || q[0].Row.Currency != "CAD" || q[0].SendTo != "" || q[0].Candidates[0].MirrorPairID != 0 {
		t.Errorf("Question = %+v", q[0])
	}
}

// group stores two chq/visa outs and two tfsa/wise-cad ins, all of 300.00.
func group(t *testing.T, l *ledger.Ledger) (out1, out2, in1, in2 int64) {
	t.Helper()
	ids := commit(t, l,
		r{"chq", "2024-04-10", "", -30000, "SAMPLE OUT 1", ""},
		r{"chq", "2024-04-11", "", -30000, "SAMPLE OUT 2", ""},
		r{"tfsa", "2024-04-12", "", 30000, "SAMPLE IN 1", ""},
		r{"wise-cad", "2024-04-12", "", 30000, "SAMPLE IN 2", ""})
	return ids[0], ids[1], ids[2], ids[3]
}

func TestQuestionsOnePerGroup(t *testing.T) {
	l := newLedger(t, false)
	out1, out2, _, _ := group(t, l)
	if got := auto(t, l); got != (Result{}) {
		t.Fatalf("Auto = %+v", got)
	}
	q := questions(t, l)
	if len(q) != 2 || q[0].Row.Txn.ID != out2 || q[1].Row.Txn.ID != out1 {
		t.Errorf("Questions = %+v", q)
	}
}

func TestConfirmThenAutoPairsRest(t *testing.T) {
	l := newLedger(t, false)
	out1, out2, in1, in2 := group(t, l)
	if err := Confirm(l, out1, in2, nil, now); err != nil {
		t.Fatal(err)
	}
	if q := questions(t, l); len(q) != 0 {
		t.Errorf("Questions = %+v", q)
	}
	p := pending(t, l)
	if len(p) != 2 || p[0].How != ledger.ByAmount || p[0].Out.Txn.ID != out2 || p[0].In.Txn.ID != in1 ||
		p[1].How != ledger.ByUser || p[1].Out.Txn.ID != out1 || p[1].In.Txn.ID != in2 {
		t.Errorf("Pending = %+v", p)
	}
	if p[1].Out.Wallet != "Wallet chq" || p[1].In.Wallet != "Wallet wise-cad" {
		t.Errorf("Pending sides = %+v", p[1])
	}
}

func TestConfirmRemembersRule(t *testing.T) {
	l := newLedger(t, false)
	invest, _, deposit := ambiguous(t, l, "04")
	if err := Confirm(l, invest, deposit, &Remember{TxnID: invest, Pattern: "SAMPLE INVEST"}, now); err != nil {
		t.Fatal(err)
	}
	rules, err := l.PairRules()
	if err != nil || len(rules) != 1 || rules[0].AccountID != "chq" || rules[0].Mode != ledger.Contains ||
		rules[0].Pattern != "SAMPLE INVEST" || rules[0].OtherAccountID != "tfsa" {
		t.Fatalf("PairRules = %+v, %v", rules, err)
	}
	invest2, online2, deposit2 := ambiguous(t, l, "05")
	if got := auto(t, l); got != (Result{ByAmount: 1}) {
		t.Fatalf("Auto = %+v", got)
	}
	ps := live(t, l)
	if p := ps[len(ps)-1]; p.OutID != invest2 || p.InID != deposit2 {
		t.Errorf("last pair = %+v", p)
	}
	for _, p := range ps {
		if p.OutID == online2 {
			t.Errorf("the online transfer was paired: %+v", p)
		}
	}
	if q := questions(t, l); len(q) != 0 {
		t.Errorf("Questions = %+v", q)
	}
}

func TestConfirmRefusesNonCandidate(t *testing.T) {
	type rows struct{ out, in, other int64 }
	const phrase = "aren't a transfer candidate any more; reload"
	tests := []struct {
		name   string
		rows   []r
		setup  func(*testing.T, *ledger.Ledger, rows)
		pick   func(rows) (int64, int64)
		phrase string
	}{
		{"zero id", nil, nil, func(x rows) (int64, int64) { return 0, x.in }, "is zero"},
		{"same account", []r{{"chq", "2024-05-01", "", -1000, "SAMPLE", ""}, {"chq", "2024-05-01", "", 1000, "SAMPLE", ""}}, nil, nil, phrase},
		{"amounts differ", []r{{"chq", "2024-05-01", "", -1000, "SAMPLE", ""}, {"visa", "2024-05-01", "", 1001, "SAMPLE", ""}}, nil, nil, phrase},
		{"6 days apart", []r{{"chq", "2024-05-01", "", -1000, "SAMPLE", ""}, {"visa", "2024-05-07", "", 1000, "SAMPLE", ""}}, nil, nil, phrase},
		{"already paired", nil, func(t *testing.T, l *ledger.Ledger, x rows) {
			if err := l.AddPairs([]ledger.NewPair{{OutID: x.out, InID: x.other, How: ledger.ByUser}}, nil, now); err != nil {
				t.Fatal(err)
			}
		}, nil, phrase},
		{"refused", nil, func(t *testing.T, l *ledger.Ledger, x rows) {
			if err := l.AddPairs([]ledger.NewPair{{OutID: x.out, InID: x.in, How: ledger.ByUser}}, nil, now); err != nil {
				t.Fatal(err)
			}
			if err := l.Unpair(mustPairs(t, l)[0].ID); err != nil {
				t.Fatal(err)
			}
		}, nil, phrase},
		{"both exported", nil, func(t *testing.T, l *ledger.Ledger, x rows) { export(t, l, x.out); export(t, l, x.in) }, nil, phrase},
		{"in categorized Rent", nil, func(t *testing.T, l *ledger.Ledger, x rows) { setCat(t, l, x.in, "Rent") }, nil, phrase},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := newLedger(t, false)
			rs := tt.rows
			if rs == nil {
				rs = []r{{"chq", "2024-05-01", "", -1000, "SAMPLE", ""}, {"visa", "2024-05-02", "", 1000, "SAMPLE", ""}, {"tfsa", "2024-05-02", "", 1000, "SAMPLE", ""}}
			}
			ids := commit(t, l, rs...)
			x := rows{out: ids[0], in: ids[1]}
			if len(ids) > 2 {
				x.other = ids[2]
			}
			if tt.setup != nil {
				tt.setup(t, l, x)
			}
			o, i := x.out, x.in
			if tt.pick != nil {
				o, i = tt.pick(x)
			}
			before := mustPairs(t, l)
			if err := Confirm(l, o, i, nil, now); err == nil || !strings.Contains(err.Error(), tt.phrase) {
				t.Fatalf("Confirm error = %v, want one containing %q", err, tt.phrase)
			}
			if got := mustPairs(t, l); !reflect.DeepEqual(got, before) {
				t.Errorf("Pairs = %+v, want %+v", got, before)
			}
		})
	}
}

func TestUnpairStaysUnpaired(t *testing.T) {
	l := newLedger(t, false)
	ids := commit(t, l,
		r{"chq", "2024-03-04", "", -35000, "PAYMENT SAMPLE VISA", ""},
		r{"visa", "2024-03-06", "2024-03-07", 35000, "PAYMENT THANK YOU", ""})
	auto(t, l)
	if err := l.Unpair(live(t, l)[0].ID); err != nil {
		t.Fatal(err)
	}
	if got := auto(t, l); got != (Result{}) {
		t.Errorf("Auto = %+v", got)
	}
	for _, id := range ids {
		if c := txn(t, l, id).Category; c != "" {
			t.Errorf("txn %d Category = %q", id, c)
		}
	}
	if q := questions(t, l); len(q) != 0 {
		t.Errorf("Questions = %+v", q)
	}
}

// offerRows stores a GIC purchase, a categorized coffee and a USD row.
func offerRows(t *testing.T, l *ledger.Ledger) (gic int64) {
	t.Helper()
	ids := commit(t, l,
		r{"chq", "2024-06-03", "", -50000, "SAMPLE GIC PURCHASE", ""},
		r{"chq", "2024-06-04", "", -2000, "SAMPLE COFFEE", ""},
		r{"wise-usd", "2024-06-04", "", -1000, "SAMPLE", ""})
	setCat(t, l, ids[1], "Coffee")
	return ids[0]
}

func TestOffers(t *testing.T) {
	l := newLedger(t, true)
	g := offerRows(t, l)
	o := offers(t, l)
	if len(o) != 1 || o[0].Row.Txn.ID != g || len(o[0].Wallets) != 1 || o[0].Wallets[0].ID != "gic" {
		t.Errorf("Offers = %+v", o)
	}
	l = newLedger(t, false)
	offerRows(t, l)
	if o := offers(t, l); len(o) != 0 {
		t.Errorf("Offers without a mirrored wallet = %+v", o)
	}
}

// mirrorGIC stores the June GIC purchase and sends it to gic.
func mirrorGIC(t *testing.T, l *ledger.Ledger) int64 {
	t.Helper()
	id := one(t, l, r{"chq", "2024-06-03", "", -50000, "SAMPLE GIC PURCHASE", ""})
	if err := MirrorTo(l, id, "gic", "SAMPLE GIC", now); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestMirrorTo(t *testing.T) {
	l := newLedger(t, true)
	id := mirrorGIC(t, l)
	g := mustTxns(t, l, "gic")
	if len(g) != 1 || g[0].Amount != 50000 {
		t.Fatalf("gic rows = %+v", g)
	}
	p := pending(t, l)
	if len(p) != 1 || p[0].How != ledger.ByMirror || p[0].Out.Txn.ID != id || p[0].In.Txn.ID != g[0].ID || p[0].In.Wallet != "Sample GIC" {
		t.Errorf("Pending = %+v", p)
	}
	if o := offers(t, l); len(o) != 0 {
		t.Errorf("Offers = %+v", o)
	}
	one(t, l, r{"chq", "2024-07-03", "", -50000, "SAMPLE GIC PURCHASE", ""})
	if got := auto(t, l); got != (Result{Mirrored: 1}) {
		t.Errorf("Auto = %+v", got)
	}
	if n := len(mustTxns(t, l, "gic")); n != 2 {
		t.Errorf("gic has %d rows", n)
	}
}

func TestMirrorToRefuses(t *testing.T) {
	type rows struct{ gic, usd, coffee, paired int64 }
	tests := []struct {
		name, account, pattern string
		pick                   func(rows) int64
		phrase                 string
	}{
		{"blank pattern", "gic", "  ", func(x rows) int64 { return x.gic }, "the pattern to remember is empty"},
		{"wise-usd row to gic", "gic", "SAMPLE", func(x rows) int64 { return x.usd }, "reload"},
		{"chq row to visa", "visa", "SAMPLE GIC", func(x rows) int64 { return x.gic }, "reload"},
		{"categorized row", "gic", "SAMPLE COFFEE", func(x rows) int64 { return x.coffee }, "reload"},
		{"already paired row", "gic", "SAMPLE", func(x rows) int64 { return x.paired }, "reload"},
		{"zero id", "gic", "SAMPLE", func(x rows) int64 { return 0 }, "is zero"},
		{"unknown wallet", "nope", "SAMPLE GIC", func(x rows) int64 { return x.gic }, "reload"},
		{"empty wallet", "", "SAMPLE GIC", func(x rows) int64 { return x.gic }, "account ID is empty"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := newLedger(t, true)
			ids := commit(t, l,
				r{"chq", "2024-06-03", "", -50000, "SAMPLE GIC PURCHASE", ""},
				r{"wise-usd", "2024-06-04", "", -1000, "SAMPLE", ""},
				r{"chq", "2024-06-04", "", -2000, "SAMPLE COFFEE", ""},
				r{"chq", "2024-08-01", "", -3000, "SAMPLE", ""},
				r{"visa", "2024-08-01", "", 3000, "SAMPLE", ""})
			setCat(t, l, ids[2], "Coffee")
			auto(t, l)
			x := rows{gic: ids[0], usd: ids[1], coffee: ids[2], paired: ids[3]}
			before := mustPairs(t, l)
			if err := MirrorTo(l, tt.pick(x), tt.account, tt.pattern, now); err == nil || !strings.Contains(err.Error(), tt.phrase) {
				t.Fatalf("MirrorTo error = %v, want one containing %q", err, tt.phrase)
			}
			if got := mustPairs(t, l); !reflect.DeepEqual(got, before) {
				t.Errorf("Pairs = %+v", got)
			}
			if n := len(mustTxns(t, l, "gic")); n != 0 {
				t.Errorf("gic has %d rows", n)
			}
			if rules, _ := l.PairRules(); len(rules) != 0 {
				t.Errorf("PairRules = %+v", rules)
			}
		})
	}
}

func TestAutoMirrorSkipsCategorized(t *testing.T) {
	l := newLedger(t, true)
	mirrorGIC(t, l)
	id := one(t, l, r{"chq", "2024-07-03", "", -50000, "SAMPLE GIC PURCHASE", ""})
	setCat(t, l, id, "Investments")
	if got := auto(t, l); got != (Result{}) {
		t.Errorf("Auto = %+v", got)
	}
	if n := len(mustTxns(t, l, "gic")); n != 1 {
		t.Errorf("gic has %d rows", n)
	}
}

func TestAutoMirrorYieldsToTrackedCandidate(t *testing.T) {
	for _, choice := range []string{"mirror", "confirm"} {
		t.Run(choice, func(t *testing.T) {
			l := newLedger(t, true)
			mirrorGIC(t, l)
			ids := commit(t, l, r{"chq", "2024-07-03", "", -50000, "SAMPLE GIC PURCHASE", ""}, r{"tfsa", "2024-07-05", "", 50000, "SAMPLE DEPOSIT", ""})
			c, tf := ids[0], ids[1]
			if got := auto(t, l); got != (Result{}) {
				t.Fatalf("Auto = %+v", got)
			}
			q := questions(t, l)
			if len(q) != 1 || q[0].Row.Txn.ID != c || !reflect.DeepEqual(candIDs(q[0]), []int64{tf}) || q[0].SendTo != "gic" {
				t.Fatalf("Questions = %+v", q)
			}
			for _, o := range offers(t, l) {
				if o.Row.Txn.ID == c {
					t.Errorf("the asked row is offered: %+v", o)
				}
			}
			if choice == "mirror" {
				if err := MirrorTo(l, c, "gic", "SAMPLE GIC", now); err != nil {
					t.Fatal(err)
				}
				if n := len(mustTxns(t, l, "gic")); n != 2 {
					t.Errorf("gic has %d rows", n)
				}
				return
			}
			if err := Confirm(l, c, tf, nil, now); err != nil {
				t.Fatal(err)
			}
			ps := live(t, l)
			if p := ps[len(ps)-1]; p.OutID != c || p.InID != tf || p.How != ledger.ByUser {
				t.Errorf("last pair = %+v", p)
			}
		})
	}
}

func TestMirrorOtherSideAsks(t *testing.T) {
	l := newLedger(t, true)
	c := mirrorGIC(t, l)
	tf := one(t, l, r{"tfsa", "2024-06-05", "", 50000, "SAMPLE DEPOSIT", ""})
	if got := auto(t, l); got != (Result{}) {
		t.Fatalf("Auto = %+v", got)
	}
	q := questions(t, l)
	if len(q) != 1 || q[0].Row.Txn.ID != tf || !reflect.DeepEqual(candIDs(q[0]), []int64{c}) ||
		q[0].Candidates[0].MirrorPairID == 0 || q[0].Candidates[0].MirrorWallet != "Sample GIC" {
		t.Fatalf("Questions = %+v", q)
	}
	if err := Confirm(l, c, tf, nil, now); err != nil {
		t.Fatal(err)
	}
	if n := len(mustTxns(t, l, "gic")); n != 0 {
		t.Errorf("gic has %d rows", n)
	}
	refs, err := l.MirrorRefusals()
	if err != nil || !reflect.DeepEqual(refs, []ledger.MirrorRefusal{{TxnID: c, AccountID: "gic"}}) {
		t.Errorf("MirrorRefusals = %+v, %v", refs, err)
	}
	ps := live(t, l)
	if len(ps) != 1 || ps[0].OutID != c || ps[0].InID != tf || ps[0].How != ledger.ByUser {
		t.Errorf("Pairs = %+v", ps)
	}
	for _, id := range []int64{c, tf} {
		if cat := txn(t, l, id).Category; cat != ledger.TransferCategory {
			t.Errorf("txn %d Category = %q", id, cat)
		}
	}

	// With the gic row exported, the mirror stands and the deposit stays open.
	l = newLedger(t, true)
	mirrorGIC(t, l)
	export(t, l, mustTxns(t, l, "gic")[0].ID)
	tf = one(t, l, r{"tfsa", "2024-06-05", "", 50000, "SAMPLE DEPOSIT", ""})
	auto(t, l)
	if q := questions(t, l); len(q) != 0 {
		t.Errorf("Questions = %+v", q)
	}
	for _, p := range live(t, l) {
		if p.InID == tf {
			t.Errorf("the deposit was paired: %+v", p)
		}
	}
}

func TestImportOrderDoesNotMatter(t *testing.T) {
	fileA := []r{
		{"chq", "2024-03-04", "", -35000, "PAYMENT SAMPLE VISA", ""},
		{"chq", "2024-02-01", "", -20000, "WITHDRAWAL", ""},
		{"chq", "2024-04-10", "", -30000, "SAMPLE OUT 1", ""},
		{"chq", "2024-04-11", "", -30000, "SAMPLE OUT 2", ""},
	}
	fileB := []r{
		{"visa", "2024-03-06", "2024-03-07", 35000, "PAYMENT THANK YOU", ""},
		{"wise-cad", "2024-02-02", "", 20000, "Received money", ""},
		{"tfsa", "2024-04-12", "", 30000, "SAMPLE IN 1", ""},
		{"wise-cad", "2024-04-12", "", 30000, "SAMPLE IN 2", ""},
	}
	outcome := func(first, second []r) (pairs, qs []string) {
		l := newLedger(t, false)
		commit(t, l, first...)
		auto(t, l)
		commit(t, l, second...)
		auto(t, l)
		for _, p := range pending(t, l) {
			pairs = append(pairs, p.Out.Txn.Description+" > "+p.In.Txn.Description+" "+string(p.How))
		}
		for _, q := range questions(t, l) {
			s := q.Row.Txn.Description + ":"
			for _, c := range q.Candidates {
				s += " " + c.Txn.Description
			}
			qs = append(qs, s)
		}
		slices.Sort(pairs)
		slices.Sort(qs)
		return pairs, qs
	}
	pa, qa := outcome(fileA, fileB)
	pb, qb := outcome(fileB, fileA)
	if len(pa) != 2 || len(qa) != 2 {
		t.Fatalf("A then B: pairs %q, questions %q", pa, qa)
	}
	if !reflect.DeepEqual(pa, pb) || !reflect.DeepEqual(qa, qb) {
		t.Errorf("A then B: %q %q\nB then A: %q %q", pa, qa, pb, qb)
	}
}

func TestUnpairMirrorStaysUnpaired(t *testing.T) {
	l := newLedger(t, true)
	addMirrored(t, l, "gic2", "Sample GIC 2")
	if err := MirrorTo(l, one(t, l, r{"chq", "2024-06-03", "", -50000, "SAMPLE GIC PURCHASE", ""}), "gic", "SAMPLE GIC", now); err != nil {
		t.Fatal(err)
	}
	id := one(t, l, r{"chq", "2024-07-03", "", -50000, "SAMPLE GIC PURCHASE", ""})
	if got := auto(t, l); got != (Result{Mirrored: 1}) {
		t.Fatalf("Auto = %+v", got)
	}
	for _, p := range live(t, l) {
		if p.OutID == id {
			if err := l.Unpair(p.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	if got := auto(t, l); got != (Result{}) {
		t.Errorf("Auto = %+v", got)
	}
	var found bool
	for _, o := range offers(t, l) {
		if o.Row.Txn.ID == id {
			found = true
			if len(o.Wallets) != 1 || o.Wallets[0].ID != "gic2" {
				t.Errorf("Wallets = %+v, want only gic2", o.Wallets)
			}
		}
	}
	if !found {
		t.Error("the unmirrored row is not offered")
	}
}

func TestPendingSkipsBothExported(t *testing.T) {
	l := newLedger(t, false)
	ids := commit(t, l,
		r{"chq", "2024-03-04", "", -35000, "SAMPLE A", ""}, r{"visa", "2024-03-05", "", 35000, "SAMPLE A", ""},
		r{"chq", "2024-03-10", "", -1000, "SAMPLE B", ""}, r{"visa", "2024-03-11", "", 1000, "SAMPLE B", ""})
	if got := auto(t, l); got != (Result{ByAmount: 2}) {
		t.Fatalf("Auto = %+v", got)
	}
	export(t, l, ids[0])
	if _, err := l.ConfirmBatch("visa", []int64{ids[1]}, nil, d("2024-01-01"), now); err != nil {
		t.Fatal(err)
	}
	if _, err := l.ConfirmBatch("chq", []int64{ids[2]}, nil, time.Time{}, now); err != nil {
		t.Fatal(err)
	}
	p := pending(t, l)
	if len(p) != 1 || p[0].Out.Txn.ID != ids[2] || p[0].In.Txn.ID != ids[3] {
		t.Errorf("Pending = %+v", p)
	}
}

func TestEmptyLedger(t *testing.T) {
	l := newLedger(t, true)
	if got := auto(t, l); got != (Result{}) {
		t.Errorf("Auto = %+v", got)
	}
	if q, o, p := questions(t, l), offers(t, l), pending(t, l); len(q)+len(o)+len(p) != 0 {
		t.Errorf("Questions %+v, Offers %+v, Pending %+v", q, o, p)
	}
}

// TestRealLedgerPairInvariants runs Auto over a copy of a real ledger and
// checks every live pair. It prints no values.
func TestRealLedgerPairInvariants(t *testing.T) {
	src := filepath.Join(os.Getenv("FINEX_PRIVATE_SAMPLES"), "ledger", "finex.db")
	if os.Getenv("FINEX_PRIVATE_SAMPLES") == "" {
		t.Skip("FINEX_PRIVATE_SAMPLES is not set")
	}
	in, err := os.Open(src)
	if err != nil {
		t.Skip("no ledger/finex.db in FINEX_PRIVATE_SAMPLES")
	}
	defer in.Close()
	dst := filepath.Join(t.TempDir(), "finex.db")
	out, err := os.Create(dst)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal("copying the ledger failed")
	}
	out.Close()
	l, err := ledger.Open(dst)
	if err != nil {
		t.Fatal("opening the ledger copy failed")
	}
	defer l.Close()
	all := func() map[int64]ledger.Txn {
		m := map[int64]ledger.Txn{}
		accts, err := l.Accounts()
		if err != nil {
			t.Fatal("reading accounts failed")
		}
		for _, a := range accts {
			x, err := l.Txns(a.ID)
			if err != nil {
				t.Fatal("reading rows failed")
			}
			for _, tx := range x {
				m[tx.ID] = tx
			}
		}
		return m
	}
	before := all()
	if _, err := Auto(l, now); err != nil {
		t.Fatal("Auto failed")
	}
	after := all()
	for id, x := range before {
		if x.BatchID != 0 && !reflect.DeepEqual(after[id], x) {
			t.Errorf("pair invariant broken: exported row %d changed", id)
		}
	}
	used := map[int64]bool{}
	ps, err := l.Pairs()
	if err != nil {
		t.Fatal("reading pairs failed")
	}
	var n int
	for _, p := range ps {
		if p.Refused {
			continue
		}
		n++
		o, i := after[p.OutID], after[p.InID]
		switch {
		case o.ID == 0 || i.ID == 0:
			t.Errorf("pair invariant broken: pair %d names a missing row", p.ID)
		case o.AccountID == i.AccountID:
			t.Errorf("pair invariant broken: pair %d is within one account", p.ID)
		case !(o.Amount < 0 && i.Amount > 0):
			t.Errorf("pair invariant broken: pair %d signs", p.ID)
		case p.How != ledger.ByID && o.Amount != -i.Amount:
			t.Errorf("pair invariant broken: pair %d magnitudes", p.ID)
		case used[p.OutID] || used[p.InID]:
			t.Errorf("pair invariant broken: pair %d reuses a row", p.ID)
		}
		used[p.OutID], used[p.InID] = true, true
	}
	t.Logf("%d live pairs checked", n)
}

func TestRuleKeepsItsAccount(t *testing.T) {
	l := newLedger(t, false)
	invest, _, deposit := ambiguous(t, l, "04")
	if err := Confirm(l, invest, deposit, &Remember{TxnID: invest, Pattern: "SAMPLE INVEST"}, now); err != nil {
		t.Fatal(err)
	}
	// The rule sends the chq row to tfsa, so the visa row is no candidate.
	ids := commit(t, l,
		r{"chq", "2024-05-01", "", -50000, "Transfer to SAMPLE INVEST", ""},
		r{"visa", "2024-05-02", "", 50000, "SAMPLE", ""},
		r{"tfsa", "2024-05-03", "", 50000, "SAMPLE", ""})
	if got := auto(t, l); got != (Result{ByAmount: 1}) {
		t.Fatalf("Auto = %+v", got)
	}
	ps := live(t, l)
	if p := ps[len(ps)-1]; p.OutID != ids[0] || p.InID != ids[2] {
		t.Errorf("last pair = %+v", p)
	}
}
