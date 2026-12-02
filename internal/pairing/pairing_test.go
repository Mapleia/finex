package pairing

import (
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"finex/internal/ledger"
	"finex/internal/ledger/ledgertest"
	"finex/internal/money"
	"finex/internal/parsers"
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
	l := ledgertest.Open(t)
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

// r is one row to store: account, date, posted, amount, description, source ID.
type r ledgertest.Row

// commit stores rows as one file at now and returns their ids in order.
func commit(t *testing.T, l *ledger.Ledger, rows ...r) []int64 {
	t.Helper()
	conv := make([]ledgertest.Row, len(rows))
	for i, x := range rows {
		conv[i] = ledgertest.Row(x)
	}
	return ledgertest.Store(t, l, now, conv...)
}

func one(t *testing.T, l *ledger.Ledger, x r) int64 { t.Helper(); return commit(t, l, x)[0] }

// txn returns the stored row with this id.
func txn(t *testing.T, l *ledger.Ledger, id int64) ledger.Txn {
	t.Helper()
	accts, err := l.Accounts()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range accts {
		for _, x := range ledgertest.Txns(t, l, a.ID) {
			if x.ID == id {
				return x
			}
		}
	}
	t.Fatalf("txn %d not found", id)
	return ledger.Txn{}
}

func live(t *testing.T, l *ledger.Ledger) []ledger.Pair {
	t.Helper()
	var out []ledger.Pair
	for _, p := range ledgertest.Pairs(t, l) {
		if !p.Refused {
			out = append(out, p)
		}
	}
	return out
}

func auto(t *testing.T, l *ledger.Ledger) Result {
	t.Helper()
	res, err := Auto(l, []string{"sample-csv"}, now)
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
	if ps := ledgertest.Pairs(t, l); len(ps) != 0 {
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
	ledgertest.SetCategory(t, l, ids[0], "E-wallet")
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
	auto(t, l) // as appcore does after each write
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
			if err := l.Unpair(ledgertest.Pairs(t, l)[0].ID); err != nil {
				t.Fatal(err)
			}
		}, nil, phrase},
		{"both exported", nil, func(t *testing.T, l *ledger.Ledger, x rows) { export(t, l, x.out); export(t, l, x.in) }, nil, phrase},
		{"in categorized Rent", nil, func(t *testing.T, l *ledger.Ledger, x rows) { ledgertest.SetCategory(t, l, x.in, "Rent") }, nil, phrase},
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
			before := ledgertest.Pairs(t, l)
			if err := Confirm(l, o, i, nil, now); err == nil || !strings.Contains(err.Error(), tt.phrase) {
				t.Fatalf("Confirm error = %v, want one containing %q", err, tt.phrase)
			}
			if got := ledgertest.Pairs(t, l); !reflect.DeepEqual(got, before) {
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
	ledgertest.SetCategory(t, l, ids[1], "Coffee")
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
	if err := MirrorTo(l, id, "gic", true, "SAMPLE GIC", now); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestMirrorTo(t *testing.T) {
	l := newLedger(t, true)
	id := mirrorGIC(t, l)
	g := ledgertest.Txns(t, l, "gic")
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
	if n := len(ledgertest.Txns(t, l, "gic")); n != 2 {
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
			ledgertest.SetCategory(t, l, ids[2], "Coffee")
			auto(t, l)
			x := rows{gic: ids[0], usd: ids[1], coffee: ids[2], paired: ids[3]}
			before := ledgertest.Pairs(t, l)
			if err := MirrorTo(l, tt.pick(x), tt.account, true, tt.pattern, now); err == nil || !strings.Contains(err.Error(), tt.phrase) {
				t.Fatalf("MirrorTo error = %v, want one containing %q", err, tt.phrase)
			}
			if got := ledgertest.Pairs(t, l); !reflect.DeepEqual(got, before) {
				t.Errorf("Pairs = %+v", got)
			}
			if n := len(ledgertest.Txns(t, l, "gic")); n != 0 {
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
	ledgertest.SetCategory(t, l, id, "Investments")
	if got := auto(t, l); got != (Result{}) {
		t.Errorf("Auto = %+v", got)
	}
	if n := len(ledgertest.Txns(t, l, "gic")); n != 1 {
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
				if err := MirrorTo(l, c, "gic", true, "SAMPLE GIC", now); err != nil {
					t.Fatal(err)
				}
				if n := len(ledgertest.Txns(t, l, "gic")); n != 2 {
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
	if n := len(ledgertest.Txns(t, l, "gic")); n != 0 {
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
	export(t, l, ledgertest.Txns(t, l, "gic")[0].ID)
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

// outcome commits files in order, running Auto after each, and returns the
// live pairs and the questions by description.
func outcome(t *testing.T, mirrored bool, files ...[]r) (pairs, qs []string) {
	t.Helper()
	l := newLedger(t, mirrored)
	for _, f := range files {
		commit(t, l, f...)
		auto(t, l)
	}
	return describe(t, l)
}

func describe(t *testing.T, l *ledger.Ledger) (pairs, qs []string) {
	t.Helper()
	for _, p := range pending(t, l) {
		pairs = append(pairs, p.Out.Txn.Description+" > "+p.In.Txn.Description+" "+string(p.How))
	}
	for _, q := range questions(t, l) {
		s := q.Row.Txn.Description + ":"
		for _, c := range q.Candidates {
			s += " " + c.Txn.Description
		}
		qs = append(qs, s+" sendTo="+q.SendTo)
	}
	slices.Sort(pairs)
	slices.Sort(qs)
	return pairs, qs
}

func TestImportOrderDoesNotMatter(t *testing.T) {
	fileA := []r{
		{"chq", "2024-03-04", "", -35000, "PAYMENT SAMPLE VISA", ""},
		{"chq", "2024-02-01", "", -20000, "WITHDRAWAL", ""},
		{"chq", "2024-04-10", "", -30000, "SAMPLE OUT 1", ""},
		{"chq", "2024-04-11", "", -30000, "SAMPLE OUT 2", ""},
		{"chq", "2024-04-21", "", -25000, "SAMPLE OUT B", ""},
	}
	fileB := []r{
		{"visa", "2024-03-06", "2024-03-07", 35000, "PAYMENT THANK YOU", ""},
		{"wise-cad", "2024-02-02", "", 20000, "Received money", ""},
		{"tfsa", "2024-04-12", "", 30000, "SAMPLE IN 1", ""},
		{"wise-cad", "2024-04-12", "", 30000, "SAMPLE IN 2", ""},
		{"tfsa", "2024-04-22", "", 25000, "SAMPLE IN B", ""},
	}
	// A rival 4 days before SAMPLE OUT B, in an older chq statement.
	fileC := []r{{"chq", "2024-04-17", "", -25000, "SAMPLE OUT A", ""}}
	pa, qa := outcome(t, false, fileA, fileB, fileC)
	if len(pa) != 2 || len(qa) != 3 {
		t.Fatalf("A, B, C: pairs %q, questions %q", pa, qa)
	}
	all := append(append(slices.Clone(fileA), fileB...), fileC...)
	for _, order := range [][][]r{{fileA, fileC, fileB}, {fileB, fileA, fileC}, {fileB, fileC, fileA}, {fileC, fileA, fileB}, {fileC, fileB, fileA}, {all}} {
		pb, qb := outcome(t, false, order...)
		if !reflect.DeepEqual(pa, pb) || !reflect.DeepEqual(qa, qb) {
			t.Errorf("A, B, C: %q %q\nother order: %q %q", pa, qa, pb, qb)
		}
	}
}

// TestIDPairBeatsAmountPairInAnyOrder: the CAD side of a conversion first
// meets an unrelated deposit of the same amount. When the USD side arrives,
// the id pair replaces the automatic amount pair, whatever the order.
func TestIDPairBeatsAmountPairInAnyOrder(t *testing.T) {
	cad := []r{{"wise-cad", "2024-01-10", "", -10000, "SAMPLE CONVERSION OUT", "BALANCE-4/out"}}
	usd := []r{{"wise-usd", "2024-01-10", "", 7350, "SAMPLE CONVERSION IN", "BALANCE-4/in"}}
	chq := []r{{"chq", "2024-01-11", "", 10000, "SAMPLE DEPOSIT", ""}}
	want := []string{"SAMPLE CONVERSION OUT > SAMPLE CONVERSION IN id"}
	for _, order := range [][][]r{{cad, usd, chq}, {cad, chq, usd}, {usd, cad, chq}, {usd, chq, cad}, {chq, cad, usd}, {chq, usd, cad}} {
		pairs, qs := outcome(t, false, order...)
		if !reflect.DeepEqual(pairs, want) || len(qs) != 0 {
			t.Errorf("order %s, %s, %s: pairs %q, questions %q; want %q and none",
				order[0][0].Desc, order[1][0].Desc, order[2][0].Desc, pairs, qs, want)
		}
	}
	// The dropped partner is open again: no longer a Transfer.
	l := newLedger(t, false)
	commit(t, l, cad...)
	deposit := commit(t, l, chq...)[0]
	auto(t, l)
	commit(t, l, usd...)
	auto(t, l)
	if c := txn(t, l, deposit).Category; c != "" {
		t.Errorf("deposit Category = %q, want none", c)
	}
}

// TestIDPairLeavesExportedAmountPair: an amount pair with an exported side
// stays, and the id pair is not made.
func TestIDPairLeavesExportedAmountPair(t *testing.T) {
	l := newLedger(t, false)
	ids := commit(t, l, r{"wise-cad", "2024-01-10", "", -10000, "SAMPLE CONVERSION OUT", "BALANCE-4/out"},
		r{"chq", "2024-01-11", "", 10000, "SAMPLE DEPOSIT", ""})
	auto(t, l)
	export(t, l, ids[1])
	commit(t, l, r{"wise-usd", "2024-01-10", "", 7350, "SAMPLE CONVERSION IN", "BALANCE-4/in"})
	if got := auto(t, l); got != (Result{}) {
		t.Errorf("Auto = %+v, want nothing", got)
	}
	if ps := live(t, l); len(ps) != 1 || ps[0].How != ledger.ByAmount || ps[0].OutID != ids[0] {
		t.Errorf("Pairs = %+v, want the amount pair kept", ps)
	}
}

// TestRecategorizedSideUndoesAutoPair: pairing owns only uncategorized and
// Transfer rows, so giving one side of an automatic amount pair another
// category drops the pair and blanks the other side. A user's pair stays.
func TestRecategorizedSideUndoesAutoPair(t *testing.T) {
	l := newLedger(t, false)
	ids := commit(t, l, r{"chq", "2024-05-01", "", -30000, "SAMPLE OUT", ""}, r{"visa", "2024-05-02", "", 30000, "SAMPLE IN", ""},
		r{"chq", "2024-06-01", "", -40000, "SAMPLE OUT 2", ""}, r{"chq", "2024-06-02", "", -40000, "SAMPLE OUT 3", ""},
		r{"tfsa", "2024-06-03", "", 40000, "SAMPLE IN 2", ""})
	auto(t, l)
	if err := Confirm(l, ids[2], ids[4], nil, now); err != nil {
		t.Fatal(err)
	}
	if err := l.SetCategories([]string{"Rent"}); err != nil {
		t.Fatal(err)
	}
	ledgertest.SetCategory(t, l, ids[0], "Rent")
	ledgertest.SetCategory(t, l, ids[2], "Rent")
	auto(t, l)
	if ps := live(t, l); len(ps) != 1 || ps[0].How != ledger.ByUser {
		t.Errorf("Pairs = %+v, want only the user's pair", ps)
	}
	if c := txn(t, l, ids[1]).Category; c != "" {
		t.Errorf("other side Category = %q, want none", c)
	}
	if c := txn(t, l, ids[0]).Category; c != "Rent" {
		t.Errorf("recategorized side Category = %q, want Rent", c)
	}
}

// TestHeldRowKeepsAutoPair: a rival doesn't reopen an automatic pair whose
// side sits in a saved, unconfirmed export.
func TestHeldRowKeepsAutoPair(t *testing.T) {
	l := newLedger(t, false)
	ids := commit(t, l, r{"chq", "2024-05-01", "", -30000, "SAMPLE OUT", ""}, r{"visa", "2024-05-02", "", 30000, "SAMPLE IN", ""})
	auto(t, l)
	if err := l.Hold([]int64{ids[0]}); err != nil {
		t.Fatal(err)
	}
	commit(t, l, r{"tfsa", "2024-05-03", "", 30000, "SAMPLE RIVAL", ""})
	auto(t, l)
	if ps := live(t, l); len(ps) != 1 || ps[0].OutID != ids[0] || ps[0].InID != ids[1] {
		t.Errorf("Pairs = %+v, want the held pair kept", ps)
	}
	if c := txn(t, l, ids[0]).Category; c != ledger.TransferCategory {
		t.Errorf("held row Category = %q", c)
	}
}

func TestLateRivalTurnsAutoPairIntoQuestion(t *testing.T) {
	l := newLedger(t, false)
	ids := commit(t, l, r{"chq", "2024-04-11", "", -30000, "SAMPLE OUT B", ""}, r{"tfsa", "2024-04-12", "", 30000, "SAMPLE IN", ""})
	if got := auto(t, l); got != (Result{ByAmount: 1}) {
		t.Fatalf("Auto = %+v", got)
	}
	rival := one(t, l, r{"chq", "2024-04-07", "", -30000, "SAMPLE OUT A", ""})
	if err := Confirm(l, rival, ids[1], nil, now); err == nil || !strings.Contains(err.Error(), "reload") {
		t.Errorf("Confirm against a row still auto-paired: %v", err)
	}
	if got := auto(t, l); got != (Result{}) {
		t.Fatalf("Auto with the rival = %+v", got)
	}
	if ps := ledgertest.Pairs(t, l); len(ps) != 0 {
		t.Errorf("Pairs = %+v, want the auto pair gone and no refusal", ps)
	}
	q := questions(t, l)
	if len(q) != 1 || q[0].Row.Txn.ID != ids[1] || !reflect.DeepEqual(candIDs(q[0]), []int64{ids[0], rival}) {
		t.Errorf("Questions = %+v", q)
	}
	for _, id := range ids {
		if c := txn(t, l, id).Category; c != "" {
			t.Errorf("txn %d Category = %q", id, c)
		}
	}

	// A user's pair, and an auto pair with an exported side, stay.
	for _, keep := range []string{"user", "exported"} {
		l := newLedger(t, false)
		ids := commit(t, l, r{"chq", "2024-04-11", "", -30000, "SAMPLE OUT B", ""}, r{"tfsa", "2024-04-12", "", 30000, "SAMPLE IN", ""})
		if keep == "user" {
			if err := Confirm(l, ids[0], ids[1], nil, now); err != nil {
				t.Fatal(err)
			}
		} else {
			auto(t, l)
			export(t, l, ids[1])
		}
		one(t, l, r{"chq", "2024-04-07", "", -30000, "SAMPLE OUT A", ""})
		auto(t, l)
		if ps := live(t, l); len(ps) != 1 || ps[0].OutID != ids[0] {
			t.Errorf("%s: Pairs = %+v", keep, ps)
		}
		if q := questions(t, l); len(q) != 0 {
			t.Errorf("%s: Questions = %+v", keep, q)
		}
	}
}

// With a rule to gic, either order asks, and confirming gives the same pair.
func TestMirrorRuleBothOrdersAsk(t *testing.T) {
	chq := []r{{"chq", "2024-07-03", "", -50000, "SAMPLE GIC PURCHASE", ""}}
	tfsa := []r{{"tfsa", "2024-07-05", "", 50000, "SAMPLE DEPOSIT", ""}}
	var finals [][]string
	for _, order := range [][][]r{{chq, tfsa}, {tfsa, chq}} {
		l := newLedger(t, true)
		mirrorGIC(t, l)
		for _, f := range order {
			commit(t, l, f...)
			auto(t, l)
		}
		if q := questions(t, l); len(q) != 1 {
			t.Fatalf("Questions = %+v", q)
		}
		c, tf := ledgertest.Txns(t, l, "chq")[1].ID, ledgertest.Txns(t, l, "tfsa")[0].ID
		if err := Confirm(l, c, tf, nil, now); err != nil {
			t.Fatal(err)
		}
		p, qs := describe(t, l)
		if len(qs) != 0 || len(ledgertest.Txns(t, l, "gic")) != 1 {
			t.Errorf("questions %q, gic rows %d", qs, len(ledgertest.Txns(t, l, "gic")))
		}
		finals = append(finals, p)
	}
	if !reflect.DeepEqual(finals[0], finals[1]) {
		t.Errorf("final pairs differ: %q vs %q", finals[0], finals[1])
	}
}

func TestReject(t *testing.T) {
	l := newLedger(t, false)
	invest, online, deposit := ambiguous(t, l, "04")
	if err := Reject(l, deposit, now); err != nil {
		t.Fatal(err)
	}
	if q := questions(t, l); len(q) != 0 {
		t.Errorf("Questions = %+v", q)
	}
	ps := ledgertest.Pairs(t, l)
	if len(ps) != 2 || !ps[0].Refused || !ps[1].Refused || ps[0].InID != deposit || ps[1].InID != deposit ||
		!slices.Contains([]int64{invest, online}, ps[0].OutID) || ps[0].OutID == ps[1].OutID {
		t.Errorf("Pairs = %+v", ps)
	}
	if got := auto(t, l); got != (Result{}) {
		t.Errorf("Auto = %+v", got)
	}

	// Rejecting a SendTo question declines the mirror too.
	l = newLedger(t, true)
	mirrorGIC(t, l)
	ids := commit(t, l, r{"chq", "2024-07-03", "", -50000, "SAMPLE GIC PURCHASE", ""}, r{"tfsa", "2024-07-05", "", 50000, "SAMPLE DEPOSIT", ""})
	auto(t, l)
	if err := Reject(l, ids[0], now); err != nil {
		t.Fatal(err)
	}
	if got := auto(t, l); got != (Result{}) {
		t.Errorf("Auto = %+v", got)
	}
	if q := questions(t, l); len(q) != 0 {
		t.Errorf("Questions = %+v", q)
	}
	refs, _ := l.MirrorRefusals()
	if !slices.Contains(refs, ledger.MirrorRefusal{TxnID: ids[0], AccountID: "gic"}) {
		t.Errorf("MirrorRefusals = %+v", refs)
	}
	if n := len(ledgertest.Txns(t, l, "gic")); n != 1 {
		t.Errorf("gic has %d rows", n)
	}

	phrase := map[string]string{"zero id": "is zero", "not asked": "isn't asked about any more; reload"}
	for name, id := range map[string]int64{"zero id": 0, "not asked": ids[1]} {
		before := ledgertest.Pairs(t, l)
		if err := Reject(l, id, now); err == nil || !strings.Contains(err.Error(), phrase[name]) {
			t.Errorf("%s: Reject error = %v, want one containing %q", name, err, phrase[name])
		}
		if !reflect.DeepEqual(ledgertest.Pairs(t, l), before) {
			t.Errorf("%s: a refused Reject changed Pairs", name)
		}
	}
}

func TestIDPairNeedsExactlyOneEachSide(t *testing.T) {
	l := newLedger(t, false)
	commit(t, l,
		r{"wise-cad", "2024-01-10", "", -10000, "SAMPLE", "BALANCE-7/out"},
		r{"chq", "2024-01-10", "", -10100, "SAMPLE", "BALANCE-7/out"},
		r{"wise-usd", "2024-01-10", "", 7350, "SAMPLE", "BALANCE-7/in"},
		// Both sides in one account.
		r{"wise-cad", "2024-01-10", "", -10200, "SAMPLE", "BALANCE-9/out"},
		r{"wise-cad", "2024-01-10", "", 7400, "SAMPLE", "BALANCE-9/in"},
		// A zero row never pairs.
		r{"wise-cad", "2024-01-10", "", -500, "SAMPLE", "BALANCE-8/out"},
		r{"wise-usd", "2024-01-10", "", 0, "SAMPLE", "BALANCE-8/in"})
	if got := auto(t, l); got != (Result{}) {
		t.Errorf("Auto = %+v", got)
	}
	if q := questions(t, l); len(q) != 0 {
		t.Errorf("Questions = %+v", q)
	}
}

func TestIDPairChecks(t *testing.T) {
	for _, tt := range []string{"unpaired", "categorized", "both exported"} {
		t.Run(tt, func(t *testing.T) {
			l := newLedger(t, false)
			ids := commit(t, l, r{"wise-cad", "2024-01-10", "", -10000, "SAMPLE", "BALANCE-4/out"}, r{"wise-usd", "2024-01-10", "", 7350, "SAMPLE", "BALANCE-4/in"})
			switch tt {
			case "unpaired":
				if got := auto(t, l); got != (Result{ByID: 1}) {
					t.Fatalf("Auto = %+v", got)
				}
				if err := l.Unpair(live(t, l)[0].ID); err != nil {
					t.Fatal(err)
				}
			case "categorized":
				ledgertest.SetCategory(t, l, ids[0], "Fees")
			case "both exported":
				export(t, l, ids[0])
				export(t, l, ids[1])
			}
			if got := auto(t, l); got != (Result{}) {
				t.Errorf("Auto = %+v", got)
			}
			if ps := live(t, l); len(ps) != 0 {
				t.Errorf("Pairs = %+v", ps)
			}
		})
	}
}

// TestIDPairNeedsDeclaredFormatAndWindow: a shared id pairs only rows of one
// format that declares shared ids, within the window. Amounts may differ.
func TestIDPairNeedsDeclaredFormatAndWindow(t *testing.T) {
	cases := []struct {
		name            string
		outFmt, inFmt   string
		outDate, inDate string
		outAmt, inAmt   int64
		want            Result
	}{
		{"declared, same day, other currency", "sample-csv", "sample-csv", "2024-01-10", "2024-01-10", -10000, 7350, Result{ByID: 1}},
		{"declared, 5 days apart", "sample-csv", "sample-csv", "2024-01-10", "2024-01-15", -10000, 7350, Result{ByID: 1}},
		{"declared, 6 days apart", "sample-csv", "sample-csv", "2024-01-10", "2024-01-16", -10000, 7350, Result{}},
		{"declared, months and amounts apart", "sample-csv", "sample-csv", "2024-01-10", "2024-06-30", -12345, 99, Result{}},
		{"two formats", "sample-csv", "other-csv", "2024-01-10", "2024-01-10", -10000, 7350, Result{}},
		{"undeclared format", "other-csv", "other-csv", "2024-01-10", "2024-01-10", -10000, 7350, Result{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			l := newLedger(t, false)
			ledgertest.StoreFormat(t, l, now, tc.outFmt, ledgertest.Row{Account: "wise-cad", Date: tc.outDate, Amount: money.Minor(tc.outAmt), Desc: "SAMPLE", Source: "90000001/out"})
			ledgertest.StoreFormat(t, l, now, tc.inFmt, ledgertest.Row{Account: "wise-usd", Date: tc.inDate, Amount: money.Minor(tc.inAmt), Desc: "SAMPLE", Source: "90000001/in"})
			if got := auto(t, l); got != tc.want {
				t.Errorf("Auto = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestZeroAmountRowsNeverPair(t *testing.T) {
	l := newLedger(t, true)
	if err := MirrorTo(l, one(t, l, r{"chq", "2024-06-03", "", -1000, "SAMPLE ZERO", ""}), "gic", true, "SAMPLE ZERO", now); err != nil {
		t.Fatal(err)
	}
	ids := commit(t, l, r{"chq", "2024-07-03", "", 0, "SAMPLE ZERO", ""}, r{"visa", "2024-07-03", "", 0, "SAMPLE ZERO", ""})
	if got := auto(t, l); got != (Result{}) {
		t.Errorf("Auto = %+v", got)
	}
	for _, o := range offers(t, l) {
		if slices.Contains(ids, o.Row.Txn.ID) {
			t.Errorf("a zero row is offered: %+v", o)
		}
	}
	if q := questions(t, l); len(q) != 0 {
		t.Errorf("Questions = %+v", q)
	}
}

func TestAutoWithExportedRow(t *testing.T) {
	l := newLedger(t, true)
	c := one(t, l, r{"chq", "2024-03-04", "", -35000, "SAMPLE PAYMENT", ""})
	if err := l.SetCategory([]int64{c}, ledger.TransferCategory, []string{"SAMPLE"}); err != nil {
		t.Fatal(err)
	}
	export(t, l, c)
	before := txn(t, l, c)
	one(t, l, r{"visa", "2024-03-05", "", 35000, "SAMPLE", ""})
	if got := auto(t, l); got != (Result{ByAmount: 1}) {
		t.Errorf("Auto = %+v", got)
	}
	if got := txn(t, l, c); !reflect.DeepEqual(got, before) {
		t.Errorf("exported row changed:\n got  %+v\n want %+v", got, before)
	}

	// Two exported rows never pair.
	ids := commit(t, l, r{"chq", "2024-08-01", "", -1000, "SAMPLE", ""}, r{"visa", "2024-08-01", "", 1000, "SAMPLE", ""})
	if _, err := l.ConfirmBatch("chq", ids[:1], nil, time.Time{}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := l.ConfirmBatch("visa", ids[1:], nil, d("2024-01-01"), now); err != nil {
		t.Fatal(err)
	}
	if got := auto(t, l); got != (Result{}) {
		t.Errorf("Auto with two exported rows = %+v", got)
	}

	// An exported row is never sent to a mirrored wallet.
	mirrorGIC(t, l)
	g := one(t, l, r{"chq", "2024-09-03", "", -50000, "SAMPLE GIC PURCHASE", ""})
	if _, err := l.ConfirmBatch("chq", []int64{g}, nil, time.Time{}, now); err != nil {
		t.Fatal(err)
	}
	if got := auto(t, l); got != (Result{}) {
		t.Errorf("Auto with an exported GIC row = %+v", got)
	}
}

func TestAutoMirrorsInSide(t *testing.T) {
	l := newLedger(t, true)
	mirrorGIC(t, l)
	one(t, l, r{"chq", "2024-09-03", "", 51000, "SAMPLE GIC REDEMPTION", ""})
	if got := auto(t, l); got != (Result{Mirrored: 1}) {
		t.Fatalf("Auto = %+v", got)
	}
	if g := ledgertest.Txns(t, l, "gic"); len(g) != 2 || g[1].Amount != -51000 {
		t.Errorf("gic rows = %+v", g)
	}
}

func TestConfirmChecksItsInput(t *testing.T) {
	cases := []struct {
		name     string
		swap     bool
		remember func(invest, deposit int64) *Remember
		phrase   string
	}{
		{"swapped sides", true, nil, "aren't a transfer candidate any more; reload"},
		{"remember another row", false, func(i, d int64) *Remember { return &Remember{TxnID: 9999, Pattern: "SAMPLE"} }, "is not one of the pair"},
		{"remember zero row", false, func(i, d int64) *Remember { return &Remember{Pattern: "SAMPLE"} }, "is not one of the pair"},
		{"blank pattern", false, func(i, d int64) *Remember { return &Remember{TxnID: i, Pattern: " "} }, "the pattern to remember is empty"},
		{"pattern not matching", false, func(i, d int64) *Remember { return &Remember{TxnID: i, Pattern: "SAMPLE NOPE"} }, "doesn't match"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			l := newLedger(t, false)
			invest, _, deposit := ambiguous(t, l, "04")
			o, i := invest, deposit
			if tt.swap {
				o, i = i, o
			}
			var rem *Remember
			if tt.remember != nil {
				rem = tt.remember(invest, deposit)
			}
			if err := Confirm(l, o, i, rem, now); err == nil || !strings.Contains(err.Error(), tt.phrase) {
				t.Fatalf("Confirm error = %v, want one containing %q", err, tt.phrase)
			}
			if ps := ledgertest.Pairs(t, l); len(ps) != 0 {
				t.Errorf("Pairs = %+v", ps)
			}
		})
	}

	// Remembering the in side puts the rule on its account.
	l := newLedger(t, false)
	invest, _, deposit := ambiguous(t, l, "04")
	if err := Confirm(l, invest, deposit, &Remember{TxnID: deposit, Pattern: "SAMPLE BANK"}, now); err != nil {
		t.Fatal(err)
	}
	rules, _ := l.PairRules()
	if len(rules) != 1 || rules[0].AccountID != "tfsa" || rules[0].OtherAccountID != "chq" || rules[0].Pattern != "SAMPLE BANK" {
		t.Errorf("PairRules = %+v", rules)
	}
}

func TestMirrorToChecksRow(t *testing.T) {
	l := newLedger(t, true)
	g := one(t, l, r{"chq", "2024-06-03", "", -50000, "SAMPLE GIC PURCHASE", ""})
	if err := MirrorTo(l, g, "gic", true, "SAMPLE NOPE", now); err == nil || !strings.Contains(err.Error(), "doesn't match") {
		t.Errorf("MirrorTo with a pattern that doesn't match: %v", err)
	}
	export(t, l, g)
	if err := MirrorTo(l, g, "gic", true, "SAMPLE GIC", now); err == nil || !strings.Contains(err.Error(), "reload") {
		t.Errorf("MirrorTo of an exported row: %v", err)
	}
	if n := len(ledgertest.Txns(t, l, "gic")); n != 0 {
		t.Errorf("gic has %d rows", n)
	}
}

// One pair the ledger refuses doesn't block the others.
func TestStoreEachSkipsTheOffender(t *testing.T) {
	l := newLedger(t, false)
	ids := commit(t, l,
		r{"chq", "2024-03-04", "", -1000, "SAMPLE", ""}, r{"visa", "2024-03-04", "", 1000, "SAMPLE", ""},
		r{"chq", "2024-03-05", "", -2000, "SAMPLE", ""}, r{"chq", "2024-03-05", "", 2000, "SAMPLE", ""})
	ps := []ledger.NewPair{{OutID: ids[2], InID: ids[3], How: ledger.ByAmount}, {OutID: ids[0], InID: ids[1], How: ledger.ByAmount}}
	n, err := storeEach(ps, func(b []ledger.NewPair) error { return l.AddPairs(b, nil, now) })
	if n != 1 || err == nil || !strings.Contains(err.Error(), "both rows are in account") {
		t.Errorf("storeEach = %d, %v", n, err)
	}
	if p := live(t, l); len(p) != 1 || p[0].OutID != ids[0] {
		t.Errorf("Pairs = %+v", p)
	}
}

func TestUnpairMirrorStaysUnpaired(t *testing.T) {
	l := newLedger(t, true)
	addMirrored(t, l, "gic2", "Sample GIC 2")
	if err := MirrorTo(l, one(t, l, r{"chq", "2024-06-03", "", -50000, "SAMPLE GIC PURCHASE", ""}), "gic", true, "SAMPLE GIC", now); err != nil {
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

// TestPendingKeepsHeldPairs: a pair held in a saved export on both sides isn't
// in Spendee yet, so it stays listed.
func TestPendingKeepsHeldPairs(t *testing.T) {
	l := newLedger(t, false)
	ids := commit(t, l, r{"chq", "2024-03-04", "", -35000, "SAMPLE A", ""}, r{"visa", "2024-03-05", "", 35000, "SAMPLE A", ""})
	if got := auto(t, l); got != (Result{ByAmount: 1}) {
		t.Fatalf("Auto = %+v", got)
	}
	if err := l.Hold(ids); err != nil {
		t.Fatal(err)
	}
	if p := pending(t, l); len(p) != 1 || !p[0].Out.Txn.Held || !p[0].In.Txn.Held {
		t.Errorf("Pending = %+v, want the held pair", p)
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

// TestRealLedgerPairInvariants plants one synthetic transfer in a copy of a
// real ledger, runs Auto and checks every live pair and question. It prints
// no values.
func TestRealLedgerPairInvariants(t *testing.T) {
	dir := os.Getenv("FINEX_PRIVATE_SAMPLES")
	if dir == "" {
		t.Skip("FINEX_PRIVATE_SAMPLES is not set")
	}
	in, err := os.Open(filepath.Join(dir, "ledger", "finex.db"))
	if err != nil {
		t.Fatal("FINEX_PRIVATE_SAMPLES has no ledger/finex.db")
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

	// The planted transfer goes between two new synthetic accounts, so no
	// real rule or row decides it.
	reg := &statement.Registry{}
	reg.Add(statement.Parser{ID: "sample-plant", Institution: "Sample Plant", Format: "CSV", Kinds: []statement.Kind{statement.Chequing}})
	for _, id := range []string{"sample-plant-a", "sample-plant-b"} {
		if err := l.AddAccount(reg, ledger.Account{ID: id, Institution: "Sample Plant", Kind: statement.Chequing,
			Formats: []string{"sample-plant"}, Currency: "CAD", Wallet: "Sample " + id, Match: id}); err != nil {
			t.Fatal("adding the synthetic accounts failed")
		}
	}
	planted := commit(t, l, r{"sample-plant-a", "2099-01-15", "", -123457, "SAMPLE PLANTED", ""}, r{"sample-plant-b", "2099-01-17", "", 123457, "SAMPLE PLANTED", ""})

	accts, err := l.Accounts()
	if err != nil {
		t.Fatal("reading accounts failed")
	}
	currency := map[string]string{}
	for _, a := range accts {
		currency[a.ID] = a.Currency
	}
	all := func() map[int64]ledger.Txn {
		m := map[int64]ledger.Txn{}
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
	var shared []string
	for _, p := range parsers.Registry().All() {
		if p.SharedIDs {
			shared = append(shared, p.ID)
		}
	}
	// Inside a transaction, as appcore runs it.
	var res Result
	if err := l.Atomic(func(tx *ledger.Ledger) (err error) { res, err = Auto(tx, shared, now); return err }); err != nil {
		t.Fatal("Auto failed")
	}
	if res.ByAmount < 1 {
		t.Error("pair invariant broken: the planted transfer was not paired")
	}
	if again, err := Auto(l, shared, now); err != nil || again != (Result{}) {
		t.Error("pair invariant broken: a second Auto changed something")
	}
	after := all()
	for id, x := range before {
		if x.BatchID != 0 && !reflect.DeepEqual(after[id], x) {
			t.Errorf("pair invariant broken: exported row %d changed", id)
		}
	}
	ps, err := l.Pairs()
	if err != nil {
		t.Fatal("reading pairs failed")
	}
	used := map[int64]bool{}
	var plantedPaired bool
	for _, p := range ps {
		if p.Refused {
			continue
		}
		o, i := after[p.OutID], after[p.InID]
		switch {
		case o.ID == 0 || i.ID == 0:
			t.Errorf("pair invariant broken: pair %d names a missing row", p.ID)
		case o.AccountID == i.AccountID:
			t.Errorf("pair invariant broken: pair %d is within one account", p.ID)
		case !(o.Amount < 0 && i.Amount > 0):
			t.Errorf("pair invariant broken: pair %d signs", p.ID)
		case p.How == ledger.ByID && (ledger.BareSourceID(o.SourceID) == "" || ledger.BareSourceID(o.SourceID) != ledger.BareSourceID(i.SourceID) ||
			o.Format != i.Format || !slices.Contains(shared, o.Format) || !ledger.Near(o, i)):
			t.Errorf("pair invariant broken: id pair %d shares no id in one shared format within the window", p.ID)
		case p.How != ledger.ByID && o.Amount != -i.Amount:
			t.Errorf("pair invariant broken: pair %d magnitudes", p.ID)
		case (p.How == ledger.ByAmount || p.How == ledger.ByUser) && (currency[o.AccountID] != currency[i.AccountID] || !ledger.Near(o, i)):
			t.Errorf("pair invariant broken: pair %d currency or window", p.ID)
		case used[p.OutID] || used[p.InID]:
			t.Errorf("pair invariant broken: pair %d reuses a row", p.ID)
		}
		used[p.OutID], used[p.InID] = true, true
		plantedPaired = plantedPaired || (p.OutID == planted[0] && p.InID == planted[1])
	}
	if !plantedPaired {
		t.Error("pair invariant broken: the planted rows are not paired with each other")
	}
	qs, err := Questions(l)
	if err != nil {
		t.Fatal("Questions failed")
	}
	for _, q := range qs {
		for _, c := range q.Candidates {
			a, b := q.Row.Txn, c.Txn
			if a.Amount != -b.Amount || a.Amount == 0 || a.AccountID == b.AccountID || q.Row.Currency != c.Currency || !ledger.Near(a, b) {
				t.Errorf("pair invariant broken: question on row %d has a bad candidate", a.ID)
			}
		}
	}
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

// TestMirrorToWithoutRemembering checks that remember=false sends the row
// without a pair rule, whatever the pattern holds, and that the next row like
// it is not mirrored by itself.
func TestMirrorToWithoutRemembering(t *testing.T) {
	for _, pattern := range []string{"", "SAMPLE GIC", "SAMPLE NOPE"} {
		l := newLedger(t, true)
		id := one(t, l, r{"chq", "2024-06-03", "", -50000, "SAMPLE GIC PURCHASE", ""})
		if err := MirrorTo(l, id, "gic", false, pattern, now); err != nil {
			t.Fatalf("pattern %q: %v", pattern, err)
		}
		if p := pending(t, l); len(p) != 1 || p[0].How != ledger.ByMirror || p[0].Out.Txn.ID != id {
			t.Errorf("pattern %q: Pending = %+v", pattern, p)
		}
		if rules, err := l.PairRules(); err != nil || len(rules) != 0 {
			t.Errorf("pattern %q: rules = %+v, %v; want none", pattern, rules, err)
		}
		one(t, l, r{"chq", "2024-07-03", "", -50000, "SAMPLE GIC PURCHASE", ""})
		if got := auto(t, l); got.Mirrored != 0 {
			t.Errorf("pattern %q: Auto mirrored %d rows with no rule", pattern, got.Mirrored)
		}
	}
}
