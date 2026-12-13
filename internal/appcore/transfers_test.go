package appcore

import (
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
	"finex/internal/pairing"
	"finex/internal/statement"
)

// xrow is one synthetic row to store.
type xrow struct {
	account, date string
	amount        money.Minor
	desc          string
}

// xferCore returns a core with Wise CAD accounts "a", "b" and "c".
func xferCore(t *testing.T) *Core {
	t.Helper()
	c, _ := newTestCore(t)
	for i, id := range []string{"a", "b", "c"} {
		addTestAccount(t, c, walletsAccount(id, strings.Repeat(string(rune('1'+2*i)), 8)))
	}
	return c
}

// xferGIC adds the mirrored CAD wallet "Sample GIC", ID "gic".
func xferGIC(t *testing.T, c *Core) {
	t.Helper()
	addTestAccount(t, c, ledger.Account{ID: "gic", Institution: "Sample Bank", Kind: statement.Mirrored,
		Currency: "CAD", Wallet: "Sample GIC"})
}

// xferAdd stores rows as one file, one statement per account, straight in the ledger.
func xferAdd(t *testing.T, c *Core, rows ...xrow) {
	t.Helper()
	conv := make([]ledgertest.Row, len(rows))
	for i, x := range rows {
		conv[i] = ledgertest.Row{Account: x.account, Date: x.date, Amount: x.amount, Desc: x.desc}
	}
	ledgertest.Store(t, c.led, c.cfg.Now(), conv...)
}

// xferID returns the ID of the one row with this description.
func xferID(t *testing.T, c *Core, desc string) int64 {
	t.Helper()
	accts, err := c.led.Accounts()
	if err != nil {
		t.Fatal(err)
	}
	var found []int64
	for _, a := range accts {
		txns, err := c.led.Txns(a.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range txns {
			if x.Description == desc {
				found = append(found, x.ID)
			}
		}
	}
	if len(found) != 1 {
		t.Fatalf("%d rows described %q, want 1", len(found), desc)
	}
	return found[0]
}

// xferTransfers returns the Transfers view or fails the test.
func xferTransfers(t *testing.T, c *Core) TransfersView {
	t.Helper()
	v, err := c.Transfers()
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// xferAmbiguous stores two outs in a and one in in b, all 500.00 within days.
func xferAmbiguous(t *testing.T, c *Core) (out1, out2, in int64) {
	t.Helper()
	xferAdd(t, c,
		xrow{"a", "2024-04-01", -50000, "SAMPLE ONE"},
		xrow{"a", "2024-04-02", -50000, "SAMPLE TWO"},
		xrow{"b", "2024-04-03", 50000, "SAMPLE DEPOSIT"})
	return xferID(t, c, "SAMPLE ONE"), xferID(t, c, "SAMPLE TWO"), xferID(t, c, "SAMPLE DEPOSIT")
}

// xferWrote fails the test when a write returned an error.
func xferWrote(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("write: %v", err)
	}
}

// xferGICPurchase returns a core with a mirrored wallet "gic" and a row of
// "a" that could be sent to it.
func xferGICPurchase(t *testing.T) (*Core, int64) {
	t.Helper()
	c := xferCore(t)
	xferGIC(t, c)
	xferAdd(t, c, xrow{"a", "2024-06-03", -50000, "SAMPLE GIC PURCHASE"})
	return c, xferID(t, c, "SAMPLE GIC PURCHASE")
}

// xferSentToGIC is xferGICPurchase after the row was sent to "gic" with the
// pattern "SAMPLE GIC".
func xferSentToGIC(t *testing.T) *Core {
	t.Helper()
	c, id := xferGICPurchase(t)
	err := c.MirrorTo(MirrorRequest{TxnID: id, AccountID: "gic", Remember: true, Pattern: "SAMPLE GIC"})
	xferWrote(t, err)
	return c
}

// xferAuto runs pairAll as a method that holds the lock would.
func xferAuto(t *testing.T, c *Core) int {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	n, _, err := c.pairAll()
	if err != nil {
		t.Fatal(err)
	}
	return n
}

const xferOutCSV = `"TransferWise ID",Date,"Date Time",Amount,Currency,Description,"Payment Reference","Running Balance","Exchange From","Exchange To","Exchange Rate","Payer Name","Payee Name","Payee Account Number",Merchant,"Card Last Four Digits","Card Holder Full Name",Attachment,Note,"Total fees","Exchange To Amount","Transaction Type","Transaction Details Type"
OUT-1,02-01-2024,02-01-2024 09:00:00.000,-100.00,CAD,Sent money to Sample Person,,0.00,,,,,Sample Person,,,,,,,0.00,,,
`

// xferCommitOut commits xferOutCSV, account b's -100.00 to Sample Person,
// the other side of walletsJan's +100.00.
func xferCommitOut(t *testing.T, c *Core) FileView {
	t.Helper()
	path := filepath.Join(t.TempDir(), "statement_33333333_CAD_2024-01-01_2024-01-31.csv")
	if err := os.WriteFile(path, []byte(xferOutCSV), 0o644); err != nil {
		t.Fatal(err)
	}
	v := c.AddFiles([]string{path})[0]
	if v.Status != "balanced" && v.Status != "red" {
		t.Fatalf("status %q (%s)", v.Status, v.Message)
	}
	got, err := c.CommitFile(v.SHA)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestCoreCommitPairs(t *testing.T) {
	c := xferCore(t)
	first := commitOne(t, c, walletsFixture(walletsJan))
	if first.Paired != 0 || first.Message != "" {
		t.Fatalf("first file = %+v, want nothing paired and no message", first)
	}
	if got := xferCommitOut(t, c); got.Paired != 1 || got.Message != "" {
		t.Errorf("second file = %+v, want 1 paired and no message", got)
	}
	if ps := xferTransfers(t, c).Pairs; len(ps) != 1 || ps[0].How != "amount" || ps[0].Out.Wallet != "Wise b" || ps[0].In.Wallet != "Wise a" {
		t.Errorf("Pairs = %+v", ps)
	}
}

// xferRule adds category cat and a contains rule for pattern, returning its id.
func xferRule(t *testing.T, c *Core, pattern, cat string) int64 {
	t.Helper()
	if err := c.led.AddCategories(cat); err != nil {
		t.Fatal(err)
	}
	id, err := c.led.AddRule(ledger.Rule{Mode: ledger.Contains, Pattern: pattern, Category: cat})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// xferRow returns the one row of account with this description.
func xferRow(t *testing.T, c *Core, account, desc string) ledger.Txn {
	t.Helper()
	var found []ledger.Txn
	for _, x := range ledgertest.Txns(t, c.led, account) {
		if x.Description == desc {
			found = append(found, x)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%d rows of %s described %q, want 1", len(found), account, desc)
	}
	return found[0]
}

// TestCoreCommitPairsRuleCategorized: pairing takes rows a rule categorized,
// both the side the rules met in an earlier file and the one they met in the
// same commit, and the taken rows lose their rule.
func TestCoreCommitPairsRuleCategorized(t *testing.T) {
	c := xferCore(t)
	income := xferRule(t, c, "Received money", "Income")
	bills := xferRule(t, c, "Sent money", "Bills")
	commitOne(t, c, walletsFixture(walletsJan))
	const in, out = "Received money from Sample Payer with reference TEST", "Sent money to Sample Person"
	if x := xferRow(t, c, "a", in); x.Category != "Income" || x.RuleID != income {
		t.Fatalf("after the first file: %q rule %d, want Income rule %d", x.Category, x.RuleID, income)
	}
	if got := xferCommitOut(t, c); got.Paired != 1 {
		t.Fatalf("second file paired %d, want 1", got.Paired)
	}
	for _, x := range []ledger.Txn{xferRow(t, c, "a", in), xferRow(t, c, "b", out)} {
		if x.Category != ledger.TransferCategory || x.RuleID != 0 {
			t.Errorf("paired %q = %q rule %d, want %s and no rule", x.Description, x.Category, x.RuleID, ledger.TransferCategory)
		}
	}
	if x := xferRow(t, c, "a", out); x.Category != "Bills" || x.RuleID != bills {
		t.Errorf("unpartnered payment = %q rule %d, want Bills rule %d", x.Category, x.RuleID, bills)
	}
}

// TestCoreUnpairRerunsRules: unpairing gives a side the rules match its
// rule's category back, and the other side stays uncategorized.
func TestCoreUnpairRerunsRules(t *testing.T) {
	c := xferCore(t)
	bills := xferRule(t, c, "SAMPLE OUT", "Bills")
	xferAdd(t, c,
		xrow{"a", "2024-05-01", -30000, "SAMPLE OUT"},
		xrow{"b", "2024-05-02", 30000, "SAMPLE IN"})
	if n := xferAuto(t, c); n != 1 {
		t.Fatalf("pairAll = %d, want 1", n)
	}
	xferWrote(t, c.Unpair(xferTransfers(t, c).Pairs[0].ID))
	if x := xferRow(t, c, "a", "SAMPLE OUT"); x.Category != "Bills" || x.RuleID != bills {
		t.Errorf("unpaired out side = %q rule %d, want Bills rule %d", x.Category, x.RuleID, bills)
	}
	if x := xferRow(t, c, "b", "SAMPLE IN"); x.Category != "" || x.RuleID != 0 {
		t.Errorf("unpaired in side = %q rule %d, want uncategorized", x.Category, x.RuleID)
	}
}

func TestCoreTransfersView(t *testing.T) {
	c := xferCore(t)
	v := xferTransfers(t, c)
	if v.Questions == nil || v.Offers == nil || v.Unpaired == nil || v.Pairs == nil || v.Rules == nil {
		t.Errorf("empty view has a nil slice: %+v", v)
	}
	_, _, in := xferAmbiguous(t, c)
	v = xferTransfers(t, c)
	if len(v.Questions) != 1 || len(v.Offers) != 0 || len(v.Pairs) != 0 {
		t.Fatalf("view = %+v, want one question", v)
	}
	q := v.Questions[0]
	if q.Row.TxnID != in || q.Row.Amount != "500.00" || q.Row.Wallet != "Wise b" || q.Row.Exported || q.Note != "" || q.SendTo != (WalletChoice{}) {
		t.Errorf("Row = %+v", q)
	}
	if len(q.Candidates) != 2 {
		t.Fatalf("Candidates = %+v", q.Candidates)
	}
	for _, cand := range q.Candidates {
		if cand.Amount != "-500.00" || cand.Wallet != "Wise a" || cand.MirrorWallet != "" || cand.Date == "" {
			t.Errorf("Candidate = %+v", cand)
		}
	}
}

// xferUnpairedDescs lists the descriptions of the view's unpaired rows, in order.
func xferUnpairedDescs(v TransfersView) []string {
	var out []string
	for _, u := range v.Unpaired {
		out = append(out, u.Row.Description)
	}
	return out
}

// TestCoreUnpairedTransfers: a hand-made Transfer row in no live pair is
// listed newest first with the candidates pairing would offer; paired,
// exported and question rows are not, and a refused pair leaves its row listed.
func TestCoreUnpairedTransfers(t *testing.T) {
	c := xferCore(t)
	xferAdd(t, c,
		xrow{"a", "2024-02-01", -7000, "SAMPLE PAIRED OUT"},
		xrow{"b", "2024-02-02", 7000, "SAMPLE PAIRED IN"})
	if n := xferAuto(t, c); n != 1 {
		t.Fatalf("pairAll = %d, want 1", n)
	}
	out1, _, in := xferAmbiguous(t, c) // in asks about out1 and out2
	xferAdd(t, c,
		xrow{"a", "2024-03-01", -3300, "SAMPLE EXPORTED"},
		xrow{"c", "2024-05-01", -1234, "SAMPLE LONE"})
	exported := xferID(t, c, "SAMPLE EXPORTED")
	if _, err := c.led.ConfirmBatch("a", []int64{exported}, nil, ledgertest.Date("2024-03-02"), c.cfg.Now()); err != nil {
		t.Fatal(err)
	}
	if err := c.led.AddCategories("Transfer"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{out1, in, exported, xferID(t, c, "SAMPLE LONE")} {
		ledgertest.SetCategory(t, c.led, id, ledger.TransferCategory)
	}

	v := xferTransfers(t, c)
	if got, want := xferUnpairedDescs(v), []string{"SAMPLE LONE", "SAMPLE ONE"}; !slices.Equal(got, want) {
		t.Fatalf("Unpaired = %v, want %v (paired, exported and question rows left out)", got, want)
	}
	if len(v.Questions) != 1 || v.Questions[0].Row.TxnID != in {
		t.Fatalf("Questions = %+v, want the one about the deposit", v.Questions)
	}
	if u := v.Unpaired[0]; len(u.Candidates) != 0 || u.Labels == nil || u.Row.Amount != "-12.34" {
		t.Errorf("lone row = %+v, want no candidates and non-nil labels", u)
	}
	u := v.Unpaired[1]
	if u.Row.TxnID != out1 || len(u.Candidates) != 1 {
		t.Fatalf("row with a candidate = %+v", u)
	}
	if cand := u.Candidates[0]; cand.TxnID != in || cand.Amount != "500.00" || cand.Wallet != "Wise b" || cand.MirrorWallet != "" {
		t.Errorf("candidate = %+v, want the deposit", cand)
	}

	xferWrote(t, c.NoneOfThese(in)) // refuses both pairs; the rows stay unpaired
	v = xferTransfers(t, c)
	if got, want := xferUnpairedDescs(v), []string{"SAMPLE LONE", "SAMPLE DEPOSIT", "SAMPLE ONE"}; !slices.Equal(got, want) {
		t.Fatalf("after NoneOfThese: Unpaired = %v, want %v", got, want)
	}
	if n := len(v.Unpaired[2].Candidates) + len(v.Unpaired[1].Candidates); n != 0 {
		t.Errorf("refused pairs still offer %d candidates", n)
	}
}

func TestCoreConfirmPairRechecks(t *testing.T) {
	c := xferCore(t)
	out1, out2, in := xferAmbiguous(t, c)
	bad := []PairRequest{
		{OutID: out1, InID: out2},                               // same account
		{OutID: 0, InID: in},                                    // empty id
		{OutID: out1, InID: in, RuleTxnID: 7, Pattern: "X"},     // rule row not in the pair
		{OutID: out1, InID: in, RuleTxnID: out1, Pattern: "  "}, // blank pattern
		{OutID: in, InID: out1},                                 // sides swapped
	}
	for _, r := range bad {
		if err := c.ConfirmPair(r); err == nil {
			t.Errorf("ConfirmPair(%+v): no error", r)
		}
	}
	if v := xferTransfers(t, c); len(v.Pairs) != 0 || len(v.Rules) != 0 || len(v.Questions) != 1 {
		t.Fatalf("a refused call wrote: %+v", v)
	}
	err := c.ConfirmPair(PairRequest{OutID: out1, InID: in, RuleTxnID: out1, Pattern: "SAMPLE ONE"})
	xferWrote(t, err)
	v := xferTransfers(t, c)
	if len(v.Pairs) != 1 || v.Pairs[0].How != "user" || v.Pairs[0].Out.TxnID != out1 || v.Pairs[0].In.TxnID != in {
		t.Errorf("Pairs = %+v", v.Pairs)
	}
	want := PairRuleView{ID: v.Rules[0].ID, Wallet: "Wise a", Mode: "contains", Pattern: "SAMPLE ONE", OtherWallet: "Wise b"}
	if len(v.Rules) != 1 || v.Rules[0] != want {
		t.Errorf("Rules = %+v, want %+v", v.Rules, want)
	}
	// The other out is now alone and the question is gone.
	if len(v.Questions) != 0 {
		t.Errorf("Questions = %+v", v.Questions)
	}
	err = c.RemovePairRule(v.Rules[0].ID)
	xferWrote(t, err)
	if err := c.RemovePairRule(0); err == nil {
		t.Error("RemovePairRule(0): no error")
	}
	if rs := xferTransfers(t, c).Rules; len(rs) != 0 {
		t.Errorf("Rules after remove = %+v", rs)
	}
}

func TestCoreMirroredAccount(t *testing.T) {
	c, _ := newTestCore(t)
	f := AccountForm{Institution: "Sample Bank", Kind: statement.Mirrored, Currency: "CAD", Wallet: "Sample GIC"}
	v, err := c.SaveAccount(f)
	if err != nil {
		t.Fatal(err)
	}
	if v.ID != "sample-gic" || v.Kind != statement.Mirrored || len(v.Formats) != 0 {
		t.Errorf("view = %+v", v)
	}
	f.Wallet, f.Formats = "Other GIC", []string{"wise-balance-csv"}
	if _, err := c.SaveAccount(f); err == nil {
		t.Error("a mirrored account with Formats was stored")
	}
	if as, err := c.Accounts(); err != nil || len(as) != 1 {
		t.Errorf("Accounts = %+v, %v; want one", as, err)
	}
}

func TestCoreMirrorTo(t *testing.T) {
	c, id := xferGICPurchase(t)
	v := xferTransfers(t, c)
	if len(v.Offers) != 1 || v.Offers[0].Row.TxnID != id || !reflect.DeepEqual(v.Offers[0].Wallets, []WalletChoice{{"gic", "Sample GIC"}}) {
		t.Fatalf("Offers = %+v", v.Offers)
	}
	for _, r := range []MirrorRequest{
		{TxnID: id, AccountID: "", Remember: true, Pattern: "SAMPLE GIC"},
		{TxnID: id, AccountID: "gic", Remember: true, Pattern: " "},
		{TxnID: 0, AccountID: "gic", Remember: true, Pattern: "SAMPLE GIC"},
		{TxnID: id, AccountID: "b", Remember: true, Pattern: "SAMPLE GIC"}, // not offered
	} {
		if err := c.MirrorTo(r); err == nil {
			t.Errorf("MirrorTo(%+v): no error", r)
		}
	}
	if v := xferTransfers(t, c); len(v.Pairs) != 0 || len(v.Rules) != 0 {
		t.Fatalf("a refused call wrote: %+v", v)
	}
	err := c.MirrorTo(MirrorRequest{TxnID: id, AccountID: "gic", Remember: true, Pattern: "SAMPLE GIC"})
	xferWrote(t, err)
	v = xferTransfers(t, c)
	if len(v.Pairs) != 1 || v.Pairs[0].How != "mirror" || v.Pairs[0].Out.TxnID != id || v.Pairs[0].In.Wallet != "Sample GIC" {
		t.Errorf("Pairs = %+v", v.Pairs)
	}
	if len(v.Rules) != 1 || v.Rules[0].OtherWallet != "Sample GIC" || len(v.Offers) != 0 {
		t.Errorf("view = %+v", v)
	}
}

func TestCoreUnpair(t *testing.T) {
	c := xferCore(t)
	xferAdd(t, c,
		xrow{"a", "2024-05-01", -30000, "SAMPLE OUT"},
		xrow{"b", "2024-05-02", 30000, "SAMPLE IN"})
	if n := xferAuto(t, c); n != 1 {
		t.Fatalf("pairAll = %d, want 1", n)
	}
	if q, err := c.Queue(); err != nil || len(q) != 0 {
		t.Fatalf("Queue after pairing = %+v, %v", q, err)
	}
	ps := xferTransfers(t, c).Pairs
	if len(ps) != 1 || ps[0].How != "amount" {
		t.Fatalf("Pairs = %+v", ps)
	}
	for _, id := range []int64{0, ps[0].ID + 99} {
		if err := c.Unpair(id); err == nil {
			t.Errorf("Unpair(%d): no error", id)
		}
	}
	err := c.Unpair(ps[0].ID)
	xferWrote(t, err)
	if got := xferTransfers(t, c).Pairs; len(got) != 0 {
		t.Errorf("Pairs after Unpair = %+v", got)
	}
	// The unpaired rows stay unpaired: the pair is refused.
	if q, err := c.Queue(); err != nil || len(q) != 2 {
		t.Errorf("Queue = %+v, %v; want both rows back", q, err)
	}
}

func TestCoreApplyPairs(t *testing.T) {
	c := xferCore(t)
	if err := c.led.AddCategories("Food", "Transfer"); err != nil {
		t.Fatal(err)
	}
	xferAdd(t, c,
		xrow{"a", "2024-05-01", -30000, "SAMPLE OUT"},
		xrow{"b", "2024-05-02", 30000, "SAMPLE IN"})
	out := xferID(t, c, "SAMPLE OUT")
	if err := c.led.SetCategory([]int64{out}, "Food", nil); err != nil {
		t.Fatal(err)
	}
	if n := xferAuto(t, c); n != 0 {
		t.Fatalf("a categorized row paired: %d", n)
	}
	if _, err := c.Apply(ApplyRequest{Text: "SAMPLE OUT", Mode: "exact", IDs: []int64{out}, Category: "Transfer"}); err != nil {
		t.Fatal(err)
	}
	ps := xferTransfers(t, c).Pairs
	if len(ps) != 1 || ps[0].Out.TxnID != out {
		t.Errorf("Pairs = %+v, want the row paired after Apply", ps)
	}
}

func TestCoreMirrorOtherSideNote(t *testing.T) {
	c := xferSentToGIC(t)
	xferAdd(t, c, xrow{"b", "2024-06-05", 50000, "SAMPLE DEPOSIT"})
	v := xferTransfers(t, c)
	if len(v.Questions) != 1 {
		t.Fatalf("Questions = %+v", v.Questions)
	}
	q := v.Questions[0]
	if q.Row.Description != "SAMPLE DEPOSIT" || len(q.Candidates) != 1 || q.Candidates[0].MirrorWallet != "Sample GIC" ||
		q.Note != "This looks like the other side of a row you sent to Sample GIC." {
		t.Errorf("Question = %+v", q)
	}
}

func TestCoreSendToNote(t *testing.T) {
	c := xferSentToGIC(t)
	// A second purchase the rule would send to gic, with a tracked row that could match it.
	xferAdd(t, c,
		xrow{"a", "2024-07-03", -50000, "SAMPLE GIC PURCHASE 2"},
		xrow{"b", "2024-07-04", 50000, "SAMPLE DEPOSIT"})
	v := xferTransfers(t, c)
	if len(v.Questions) != 1 {
		t.Fatalf("Questions = %+v", v.Questions)
	}
	q := v.Questions[0]
	if q.SendTo != (WalletChoice{"gic", "Sample GIC"}) ||
		q.Note != "A pair rule sends rows like this to Sample GIC, but a matching row is in a tracked wallet." {
		t.Errorf("Question = %+v", q)
	}
}

func TestCoreRemovePairRulePairs(t *testing.T) {
	c := xferSentToGIC(t)
	xferAdd(t, c,
		xrow{"a", "2024-07-03", -50000, "SAMPLE GIC PURCHASE 2"},
		xrow{"b", "2024-07-04", 50000, "SAMPLE DEPOSIT"})
	v := xferTransfers(t, c)
	if len(v.Questions) != 1 || len(v.Rules) != 1 {
		t.Fatalf("setup: view = %+v, want one question held by one rule", v)
	}
	err := c.RemovePairRule(v.Rules[0].ID)
	xferWrote(t, err)
	// Without the rule the row has one tracked candidate: pairing took it.
	v = xferTransfers(t, c)
	if len(v.Questions) != 0 || len(v.Pairs) != 2 {
		t.Errorf("after removing the rule: %d questions, %d pairs; want 0 and 2", len(v.Questions), len(v.Pairs))
	}
}

func TestCoreNoneOfThese(t *testing.T) {
	c := xferCore(t)
	_, _, in := xferAmbiguous(t, c)
	if err := c.NoneOfThese(0); err == nil {
		t.Error("NoneOfThese(0): no error")
	}
	if err := c.NoneOfThese(in + 99); err == nil {
		t.Error("NoneOfThese of a row nobody asked about: no error")
	}
	err := c.NoneOfThese(in)
	xferWrote(t, err)
	if v := xferTransfers(t, c); len(v.Questions) != 0 || len(v.Pairs) != 0 {
		t.Errorf("view = %+v, want no question and no pair", v)
	}
}

func TestCoreMaybeTransfers(t *testing.T) {
	c := xferCore(t)
	xferAdd(t, c,
		xrow{"a", "2024-03-01", -1000, "SAMPLE ONE"},
		xrow{"a", "2024-03-02", -2000, "SAMPLE TWO"},
		xrow{"b", "2024-03-03", 7000, "SAMPLE THREE"})
	want := map[string]string{
		"a": "2 rows could still be transfers to a wallet you haven't imported yet.",
		"b": "1 row could still be a transfer to a wallet you haven't imported yet.",
		"c": "",
	}
	for id, text := range want {
		if got := walletByID(t, c, id).MaybeTransfers; got != text {
			t.Errorf("wallet %s MaybeTransfers = %q, want %q", id, got, text)
		}
	}
	// A row with another category is not a maybe.
	if err := c.led.AddCategories("Food"); err != nil {
		t.Fatal(err)
	}
	if err := c.led.SetCategory([]int64{xferID(t, c, "SAMPLE ONE"), xferID(t, c, "SAMPLE TWO")}, "Food", nil); err != nil {
		t.Fatal(err)
	}
	if got := walletByID(t, c, "a").MaybeTransfers; got != "" {
		t.Errorf("categorized rows count: %q", got)
	}
}

func TestCoreExportMaybeTransfers(t *testing.T) {
	c, _ := newTestCore(t)
	walletsReady(t, c) // account "a", every row in Food
	id := xferID(t, c, "Received money from Sample Payer with reference TEST")
	if err := c.led.AddCategories("Food", "Transfer"); err != nil {
		t.Fatal(err)
	}
	if err := c.led.SetCategory([]int64{id}, "Transfer", nil); err != nil {
		t.Fatal(err)
	}
	v, err := c.BuildExport("a")
	if err != nil {
		t.Fatal(err)
	}
	if want := "1 row could still be a transfer to a wallet you haven't imported yet."; v.MaybeTransfers != want {
		t.Errorf("MaybeTransfers = %q, want %q", v.MaybeTransfers, want)
	}
}

func TestCoreMirrorToWithoutRemembering(t *testing.T) {
	for _, pattern := range []string{"", "SAMPLE GIC", "SAMPLE NOPE"} {
		c, id := xferGICPurchase(t)
		err := c.MirrorTo(MirrorRequest{TxnID: id, AccountID: "gic", Remember: false, Pattern: pattern})
		xferWrote(t, err)
		v := xferTransfers(t, c)
		if len(v.Pairs) != 1 || v.Pairs[0].How != "mirror" || len(v.Rules) != 0 {
			t.Errorf("pattern %q: view = %+v, want a mirror pair and no rule", pattern, v)
		}
	}
}

func TestCoreTransferSideOut(t *testing.T) {
	c := xferCore(t)
	_, _, in := xferAmbiguous(t, c)
	q := xferTransfers(t, c).Questions[0]
	if q.Row.TxnID != in || q.Row.Out {
		t.Errorf("in Row = %+v, want Out false", q.Row)
	}
	for _, cand := range q.Candidates {
		if !cand.Out {
			t.Errorf("out Candidate = %+v, want Out true", cand)
		}
	}
	c = xferSentToGIC(t)
	ps := xferTransfers(t, c).Pairs
	if len(ps) != 1 || !ps[0].Out.Out || ps[0].In.Out {
		t.Errorf("Pairs = %+v, want Out true on the out side only", ps)
	}
}

// TestCorePairRefusal checks PairView.Refusal against what Unpair does.
func TestCorePairRefusal(t *testing.T) {
	c := xferSentToGIC(t)
	ps := xferTransfers(t, c).Pairs
	if len(ps) != 1 || ps[0].Refusal != "" {
		t.Fatalf("Pairs = %+v, want one with no Refusal", ps)
	}
	// Export the mirrored row, and drop the rule so that no other part of the
	// view names the wallet.
	txns, err := c.led.Txns("gic")
	if err != nil || len(txns) != 1 {
		t.Fatalf("Txns(gic) = %+v, %v", txns, err)
	}
	gic := txns[0].ID
	if _, err := c.led.ConfirmBatch("gic", []int64{gic}, nil, time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2024, 12, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	err = c.RemovePairRule(xferTransfers(t, c).Rules[0].ID)
	xferWrote(t, err)
	v := xferTransfers(t, c)
	if len(v.Rules) != 0 || len(v.Offers) != 0 || len(v.Pairs) != 1 {
		t.Fatalf("view = %+v", v)
	}
	want := `The mirrored row in wallet "Sample GIC" is already in Spendee, so this transfer can't be unpaired.`
	if v.Pairs[0].Refusal != want {
		t.Fatalf("Refusal = %q, want %q", v.Pairs[0].Refusal, want)
	}
	if err := c.Unpair(v.Pairs[0].ID); err == nil || err.Error() != want {
		t.Errorf("Unpair error = %v, want %q", err, want)
	}
}

// TestCoreTransferWritesRollBackWhenPairingFails: when pairing fails after a
// Transfers answer, the answer is rolled back with it.
func TestCoreTransferWritesRollBackWhenPairingFails(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T) (*Core, func() error) // returns the core and the write
	}{
		{"ConfirmPair", func(t *testing.T) (*Core, func() error) {
			c := xferCore(t)
			out1, _, in := xferAmbiguous(t, c)
			return c, func() error {
				return c.ConfirmPair(PairRequest{OutID: out1, InID: in, RuleTxnID: out1, Pattern: "SAMPLE ONE"})
			}
		}},
		{"MirrorTo", func(t *testing.T) (*Core, func() error) {
			c, id := xferGICPurchase(t)
			return c, func() error { return c.MirrorTo(MirrorRequest{TxnID: id, AccountID: "gic"}) }
		}},
		{"NoneOfThese", func(t *testing.T) (*Core, func() error) {
			c := xferCore(t)
			_, _, in := xferAmbiguous(t, c)
			return c, func() error { return c.NoneOfThese(in) }
		}},
		{"Unpair", func(t *testing.T) (*Core, func() error) {
			c := xferCore(t)
			xferAdd(t, c, xrow{"a", "2024-05-01", -30000, "SAMPLE OUT"}, xrow{"b", "2024-05-02", 30000, "SAMPLE IN"})
			xferAuto(t, c)
			id := xferTransfers(t, c).Pairs[0].ID
			return c, func() error { return c.Unpair(id) }
		}},
		{"RemovePairRule", func(t *testing.T) (*Core, func() error) {
			c := xferSentToGIC(t)
			id := xferTransfers(t, c).Rules[0].ID
			return c, func() error { return c.RemovePairRule(id) }
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, write := tc.setup(t)
			wantRolledBack(t, c, func() any { return xferTransfers(t, c) }, write)
		})
	}
}

// TestCoreWiseConversionPairsByID: the two sides of a Wise conversion, in two
// balances and currencies, pair by their shared id through the real registry.
func TestCoreWiseConversionPairsByID(t *testing.T) {
	c := xferCore(t)
	u := walletsAccount("u", "77777777")
	u.Currency = "USD"
	addTestAccount(t, c, u)
	header := strings.SplitN(xferOutCSV, "\n", 2)[0]
	files := map[string]string{
		"statement_33333333_CAD_2024-01-01_2024-01-31.csv": "BALANCE-9,02-01-2024,02-01-2024 09:00:00.000,-100.00,CAD,Converted 100.00 CAD to 73.50 USD,,0.00,,,,,,,,,,,,0.00,,,",
		"statement_77777777_USD_2024-01-01_2024-01-31.csv": "BALANCE-9,02-01-2024,02-01-2024 09:00:00.000,73.50,USD,Converted 100.00 CAD to 73.50 USD,,73.50,,,,,,,,,,,,0.00,,,",
	}
	dir := t.TempDir()
	for name, row := range files {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(header+"\n"+row+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		v := c.AddFiles([]string{path})[0]
		if _, err := c.CommitFile(v.SHA); err != nil {
			t.Fatalf("%s (%s): %v", name, v.Message, err)
		}
	}
	if ps := xferTransfers(t, c).Pairs; len(ps) != 1 || ps[0].How != "id" || ps[0].Out.Wallet != "Wise b" || ps[0].In.Wallet != "Wise u" {
		t.Errorf("Pairs = %+v, want the conversion paired by id", ps)
	}
}

// TestCoreSavedExportHoldsItsRows: after SaveExport and before ConfirmExport,
// a rival row doesn't change a paired row of the saved file.
func TestCoreSavedExportHoldsItsRows(t *testing.T) {
	c := xferCore(t)
	ingestFixture(t, c, walletsFixture(walletsJan)) // account a; "Sent money to Sample Person" is -50.00
	xferAdd(t, c, xrow{"b", "2024-01-11", 5000, "SAMPLE IN"})
	xferAuto(t, c)
	if err := c.led.AddCategories("Food", "Transfer"); err != nil {
		t.Fatal(err)
	}
	out := xferID(t, c, "Sent money to Sample Person")
	for _, x := range ledgertest.Txns(t, c.led, "a") {
		if x.Category == "" {
			ledgertest.SetCategory(t, c.led, x.ID, "Food")
		}
	}
	if _, err := c.BuildExport("a"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "a.csv")
	if _, err := c.SaveExport("a", true, func(string) string { return path }); err != nil {
		t.Fatal(err)
	}
	xferAdd(t, c, xrow{"c", "2024-01-12", 5000, "SAMPLE RIVAL"})
	xferAuto(t, c)
	if got := ledgertest.Txns(t, c.led, "a"); !slices.ContainsFunc(got, func(x ledger.Txn) bool { return x.ID == out && x.Category == "Transfer" }) {
		t.Errorf("saved row lost its Transfer category: %+v", got)
	}
	if err := c.ConfirmExport("a"); err != nil {
		t.Fatal(err)
	}
	if ps := ledgertest.Pairs(t, c.led); len(ps) != 1 || ps[0].OutID != out {
		t.Errorf("Pairs = %+v, want the saved row's pair kept", ps)
	}
}

// TestCoreAccountWritesRunPairing: removing an account, or changing one's
// currency, can leave a row with one candidate, so pairing runs after it.
func TestCoreAccountWritesRunPairing(t *testing.T) {
	c := xferCore(t)
	xferAdd(t, c,
		xrow{"a", "2024-04-01", -50000, "SAMPLE OUT"},
		xrow{"b", "2024-04-02", 50000, "SAMPLE IN B"},
		xrow{"c", "2024-04-02", 50000, "SAMPLE IN C"})
	xferAuto(t, c)
	if v := xferTransfers(t, c); len(v.Pairs) != 0 || len(v.Questions) == 0 {
		t.Fatalf("view = %+v, want a question and no pair", v)
	}
	err := c.RemoveAccount("c")
	xferWrote(t, err)
	if ps := xferTransfers(t, c).Pairs; len(ps) != 1 || ps[0].In.Wallet != "Wise b" {
		t.Errorf("Pairs after removing c = %+v, want a paired with b", ps)
	}

	// b in USD has no candidate; back in CAD it pairs.
	c = xferCore(t)
	accts, err := c.Accounts()
	if err != nil {
		t.Fatal(err)
	}
	b := accts[1].AccountForm
	b.Currency = "USD"
	if v, err := c.SaveAccount(b); err != nil {
		t.Fatalf("SaveAccount(b USD) = %+v, %v", v, err)
	}
	xferAdd(t, c, xrow{"a", "2024-04-01", -50000, "SAMPLE OUT"}, xrow{"b", "2024-04-02", 50000, "SAMPLE IN"})
	xferAuto(t, c)
	b.Currency = "CAD"
	if v, err := c.SaveAccount(b); err != nil || v.ID != "b" {
		t.Fatalf("SaveAccount(b CAD) = %+v, %v", v, err)
	}
	if ps := xferTransfers(t, c).Pairs; len(ps) != 1 {
		t.Errorf("Pairs after the currency change = %+v, want one", ps)
	}
}

// TestCoreAccountWritesRollBackWhenPairingFails: an account edit that runs
// pairing, and a removal, are rolled back when pairing fails; an edit that
// changes neither currency nor kind doesn't run pairing.
func TestCoreAccountWritesRollBackWhenPairingFails(t *testing.T) {
	c := xferCore(t)
	c.auto = failingAuto
	accounts := func() any {
		accts, err := c.Accounts()
		if err != nil {
			t.Fatal(err)
		}
		return accts
	}
	b := accounts().([]AccountView)[1].AccountForm
	b.Match = "99999999"
	if _, err := c.SaveAccount(b); err != nil {
		t.Errorf("SaveAccount(Match) = %v; want no pairing run", err)
	}
	b.Currency = "USD"
	wantRolledBack(t, c, accounts, func() error { _, err := c.SaveAccount(b); return err })
	wantRolledBack(t, c, accounts, func() error { return c.RemoveAccount("c") })
}

// TestCoreHeldPairs: a pair held in a saved export stays listed, tagged held,
// and its refusal names the saved export.
func TestCoreHeldPairs(t *testing.T) {
	c := xferCore(t)
	xferAdd(t, c, xrow{"a", "2024-04-01", -50000, "SAMPLE OUT"}, xrow{"b", "2024-04-02", 50000, "SAMPLE IN"})
	xferAuto(t, c)
	if err := c.led.Hold([]int64{xferID(t, c, "SAMPLE OUT"), xferID(t, c, "SAMPLE IN")}); err != nil {
		t.Fatal(err)
	}
	ps := xferTransfers(t, c).Pairs
	if len(ps) != 1 {
		t.Fatalf("Pairs = %+v, want the held pair", ps)
	}
	p := ps[0]
	if !p.Out.Held || !p.In.Held || p.Out.Exported || !strings.Contains(p.Refusal, "in a saved export") {
		t.Errorf("pair = %+v, want both sides held, not exported, and the saved-export refusal", p)
	}
}

// TestCorePairAllCountsDistinctRows: a row the rules change before pairing
// and again after it counts once.
func TestCorePairAllCountsDistinctRows(t *testing.T) {
	c := xferCore(t)
	xferRule(t, c, "SAMPLE OUT", "Bills")
	xferAdd(t, c, xrow{"a", "2024-04-01", -50000, "SAMPLE OUT"})
	id := xferID(t, c, "SAMPLE OUT")
	// Pairing that lets the row go, as a dropped pair does.
	c.auto = func(led *ledger.Ledger, _ time.Time) (pairing.Result, error) {
		return pairing.Result{}, led.SetCategoryEach([]ledger.CategoryChange{{ID: id}})
	}
	c.mu.Lock()
	_, ruled, err := c.pairAll()
	c.mu.Unlock()
	if err != nil || ruled != 1 {
		t.Errorf("pairAll ruled %d, %v; want 1", ruled, err)
	}
}

// TestCorePairingDropsRerunRules: a pair dropped for a rival row, and one
// whose other side's account is removed, give their rows the rules back.
func TestCorePairingDropsRerunRules(t *testing.T) {
	t.Run("rival", func(t *testing.T) {
		c := xferCore(t)
		income := xferRule(t, c, "SAMPLE IN", "Income")
		xferAdd(t, c, xrow{"a", "2024-04-01", -50000, "SAMPLE OUT"}, xrow{"b", "2024-04-02", 50000, "SAMPLE IN B"})
		if n := xferAuto(t, c); n != 1 {
			t.Fatalf("pairAll = %d, want 1", n)
		}
		xferAdd(t, c, xrow{"c", "2024-04-02", 50000, "SAMPLE IN C"})
		xferAuto(t, c)
		if x := xferRow(t, c, "b", "SAMPLE IN B"); x.Category != "Income" || x.RuleID != income {
			t.Errorf("dropped side = %q rule %d, want Income rule %d", x.Category, x.RuleID, income)
		}
	})
	t.Run("account removed", func(t *testing.T) {
		c := xferCore(t)
		bills := xferRule(t, c, "SAMPLE OUT", "Bills")
		xferAdd(t, c, xrow{"a", "2024-04-01", -50000, "SAMPLE OUT"}, xrow{"b", "2024-04-02", 50000, "SAMPLE IN"})
		if n := xferAuto(t, c); n != 1 {
			t.Fatalf("pairAll = %d, want 1", n)
		}
		xferWrote(t, c.RemoveAccount("b"))
		if x := xferRow(t, c, "a", "SAMPLE OUT"); x.Category != "Bills" || x.RuleID != bills {
			t.Errorf("left side = %q rule %d, want Bills rule %d", x.Category, x.RuleID, bills)
		}
	})
}
