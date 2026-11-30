package ledger

import (
	"reflect"
	"strconv"
	"strings"
	"testing"

	"finex/internal/statement"
)

func TestMirroredAccountValidation(t *testing.T) {
	reg := sampleRegistry()
	valid := Account{ID: "gic2", Institution: "Sample Bank", Kind: statement.Mirrored, Currency: "CAD", Wallet: "Sample GIC"}
	l := pairLedger(t)
	for name, change := range map[string]func(*Account){
		"formats":           func(a *Account) { a.Formats = []string{"x"} },
		"match":             func(a *Account) { a.Match = "1234" },
		"blank institution": func(a *Account) { a.Institution = "  " },
	} {
		a := valid
		change(&a)
		if err := l.AddAccount(reg, a); err == nil {
			t.Errorf("%s: AddAccount succeeded", name)
		}
	}
	if err := l.AddAccount(reg, valid); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := l.Account("gic2"); !reflect.DeepEqual(got, valid) {
		t.Errorf("stored %+v, want %+v", got, valid)
	}

	addRow(t, l, "chq", day(2024, 6, 3), -100, "SAMPLE", "")
	chq, _, _ := l.Account("chq")
	m := chq
	m.Kind, m.Formats, m.Match = statement.Mirrored, nil, ""
	if err := l.UpdateAccount(reg, m); err == nil {
		t.Error("chq with rows changed to Mirrored")
	}
	addRow(t, l, "gic2", day(2024, 6, 3), 100, "SAMPLE", "")
	back := valid
	back.Kind, back.Formats, back.Match = statement.Chequing, []string{"sample-csv"}, "9999"
	if err := l.UpdateAccount(reg, back); err == nil {
		t.Error("gic2 with rows changed from Mirrored")
	}
	// Without rows the kind may change.
	if err := l.UpdateAccount(reg, Account{ID: "visa", Institution: "Sample Bank", Kind: statement.Mirrored, Currency: "CAD", Wallet: "Wallet visa"}); err != nil {
		t.Errorf("visa without rows to Mirrored: %v", err)
	}
}

// gicPurchase stores chq 2024-06-03 -50000 "SAMPLE GIC PURCHASE" and mirrors it into gic.
func gicPurchase(t *testing.T, l *Ledger) (chqRow int64) {
	t.Helper()
	chqRow = addRow(t, l, "chq", day(2024, 6, 3), -50000, "SAMPLE GIC PURCHASE", "")
	n, err := l.AddMirrorRows("gic", []int64{chqRow}, &PairRule{AccountID: "chq", Mode: Contains, Pattern: "SAMPLE GIC", OtherAccountID: "gic"}, at)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("AddMirrorRows added %d rows, want 1", n)
	}
	return chqRow
}

func TestAddMirrorRows(t *testing.T) {
	l := pairLedger(t)
	c := gicPurchase(t, l)
	g := mustTxns(t, l, "gic")
	if len(g) != 1 {
		t.Fatalf("gic has %d rows, want 1", len(g))
	}
	x := g[0]
	if x.Amount != 50000 || !x.Date.Equal(day(2024, 6, 3)) || x.Description != "SAMPLE GIC PURCHASE" ||
		x.Category != TransferCategory || x.SourceID != "mirror/"+itoa(c) || x.BatchID != 0 {
		t.Errorf("gic row = %+v", x)
	}
	sts, err := l.Statements("gic")
	if err != nil || len(sts) != 1 {
		t.Fatalf("gic statements = %+v, %v", sts, err)
	}
	if s := sts[0]; !s.From.Equal(day(2024, 6, 3)) || !s.To.Equal(day(2024, 6, 3)) || s.Opening != nil || s.Closing != nil || s.Problems != nil {
		t.Errorf("gic statement = %+v", s)
	}
	if !strings.HasPrefix(sts[0].FileSHA, "mirror:") {
		t.Errorf("gic file sha = %q", sts[0].FileSHA)
	}
	ps := mustPairs(t, l)
	if len(ps) != 1 || ps[0].How != ByMirror || ps[0].OutID != c || ps[0].InID != x.ID {
		t.Errorf("Pairs = %+v", ps)
	}
	if got := row(t, l, c).Category; got != TransferCategory {
		t.Errorf("chq Category = %q", got)
	}
	if cats := mustCategories(t, l); !reflect.DeepEqual(cats, []string{TransferCategory}) {
		t.Errorf("Categories = %v", cats)
	}
	rules, err := l.PairRules()
	if err != nil || len(rules) != 1 || rules[0].Pattern != "SAMPLE GIC" || rules[0].OtherAccountID != "gic" || rules[0].AccountID != "chq" {
		t.Errorf("PairRules = %+v, %v", rules, err)
	}
}

func TestAddMirrorRowsWithdrawal(t *testing.T) {
	l := pairLedger(t)
	c := addRow(t, l, "chq", day(2024, 9, 3), 51000, "SAMPLE GIC REDEMPTION", "")
	setCat(t, l, c, TransferCategory)
	if _, err := l.AddMirrorRows("gic", []int64{c}, nil, at); err != nil {
		t.Fatal(err)
	}
	g := mustTxns(t, l, "gic")
	if len(g) != 1 || g[0].Amount != -51000 {
		t.Fatalf("gic rows = %+v", g)
	}
	if ps := mustPairs(t, l); len(ps) != 1 || ps[0].OutID != g[0].ID || ps[0].InID != c {
		t.Errorf("Pairs = %+v, want out = the gic row", ps)
	}
}

func TestAddMirrorRowsRefuses(t *testing.T) {
	type rows struct{ chq, visa, usd, gicRow int64 }
	rule := func(pattern string) *PairRule {
		return &PairRule{AccountID: "chq", Mode: Contains, Pattern: pattern, OtherAccountID: "gic"}
	}
	tests := []struct {
		name    string
		account string
		setup   func(*testing.T, *Ledger, rows)
		ids     func(rows) []int64
		rule    *PairRule
	}{
		{"zero id", "gic", nil, func(r rows) []int64 { return []int64{0} }, nil},
		{"no ids", "gic", nil, func(r rows) []int64 { return nil }, nil},
		{"unknown id", "gic", nil, func(r rows) []int64 { return []int64{9999} }, nil},
		{"repeated id", "gic", nil, func(r rows) []int64 { return []int64{r.chq, r.chq} }, nil},
		{"source in a pair", "gic", func(t *testing.T, l *Ledger, r rows) {
			if err := l.AddPairs([]NewPair{{r.chq, r.visa, ByAmount}}, nil, at); err != nil {
				t.Fatal(err)
			}
		}, func(r rows) []int64 { return []int64{r.chq} }, nil},
		{"source exported", "gic", func(t *testing.T, l *Ledger, r rows) { export(t, l, r.chq) },
			func(r rows) []int64 { return []int64{r.chq} }, nil},
		{"source categorized", "gic", func(t *testing.T, l *Ledger, r rows) { setCat(t, l, r.chq, "Rent") },
			func(r rows) []int64 { return []int64{r.chq} }, nil},
		{"USD source", "gic", nil, func(r rows) []int64 { return []int64{r.usd} }, nil},
		{"target not mirrored", "visa", nil, func(r rows) []int64 { return []int64{r.chq} }, nil},
		{"unknown target", "nope", nil, func(r rows) []int64 { return []int64{r.chq} }, nil},
		{"empty target", "", nil, func(r rows) []int64 { return []int64{r.chq} }, nil},
		{"source in a mirrored account", "gic", nil, func(r rows) []int64 { return []int64{r.gicRow} }, nil},
		{"refused in mirror_refusals", "gic", func(t *testing.T, l *Ledger, r rows) {
			if _, err := l.db.Exec(`INSERT INTO mirror_refusals (txn_id, account_id) VALUES (?, 'gic')`, r.chq); err != nil {
				t.Fatal(err)
			}
		}, func(r rows) []int64 { return []int64{r.chq} }, nil},
		{"rule with two sources", "gic", nil, func(r rows) []int64 { return []int64{r.chq, r.visa} }, rule("SAMPLE")},
		{"rule pattern not matching", "gic", nil, func(r rows) []int64 { return []int64{r.chq} }, rule("SAMPLE TFSA")},
	}
	// Each case's refusal names its reason.
	phrase := map[string]string{
		"zero id":                      "is zero",
		"no ids":                       "no rows given",
		"unknown id":                   "does not exist",
		"repeated id":                  "listed more than once",
		"source in a pair":             "already paired",
		"source exported":              "already in Spendee",
		"source categorized":           `is categorized "Rent"`,
		"USD source":                   "holds CAD",
		"target not mirrored":          "is not a mirrored wallet",
		"unknown target":               `"nope" does not exist`,
		"empty target":                 "account ID is empty",
		"source in a mirrored account": "is in a mirrored wallet",
		"refused in mirror_refusals":   "unmirrored from wallet",
		"rule with two sources":        "exactly one mirrored row",
		"rule pattern not matching":    "doesn't match",
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := pairLedger(t)
			var r rows
			r.chq = addRow(t, l, "chq", day(2024, 6, 3), -50000, "SAMPLE GIC PURCHASE", "")
			r.visa = addRow(t, l, "visa", day(2024, 6, 3), 50000, "SAMPLE GIC PURCHASE", "")
			r.usd = addRow(t, l, "wise-usd", day(2024, 6, 3), -50000, "SAMPLE GIC PURCHASE", "")
			r.gicRow = addRow(t, l, "gic", day(2024, 6, 3), 50000, "SAMPLE", "")
			if tt.setup != nil {
				tt.setup(t, l, r)
			}
			pairsBefore, gicBefore, chqBefore := mustPairs(t, l), mustTxns(t, l, "gic"), row(t, l, r.chq)
			if n, err := l.AddMirrorRows(tt.account, tt.ids(r), tt.rule, at); err == nil || n != 0 || phrase[tt.name] == "" || !strings.Contains(err.Error(), phrase[tt.name]) {
				t.Fatalf("AddMirrorRows = %d, %v; want a refusal containing %q", n, err, phrase[tt.name])
			}
			if got := mustPairs(t, l); !reflect.DeepEqual(got, pairsBefore) {
				t.Errorf("Pairs = %+v", got)
			}
			if got := mustTxns(t, l, "gic"); !reflect.DeepEqual(got, gicBefore) {
				t.Errorf("gic rows = %+v", got)
			}
			if got := row(t, l, r.chq); !reflect.DeepEqual(got, chqBefore) {
				t.Errorf("chq row = %+v", got)
			}
			if rules, _ := l.PairRules(); len(rules) != 0 {
				t.Errorf("PairRules = %+v", rules)
			}
		})
	}
}

func TestUnpairMirror(t *testing.T) {
	l := pairLedger(t)
	c := gicPurchase(t, l)
	if err := l.Unpair(mustPairs(t, l)[0].ID); err != nil {
		t.Fatal(err)
	}
	if n := len(mustTxns(t, l, "gic")); n != 0 {
		t.Errorf("gic has %d rows", n)
	}
	if sts, _ := l.Statements("gic"); len(sts) != 0 {
		t.Errorf("gic statements = %+v", sts)
	}
	var files int
	if err := l.db.QueryRow(`SELECT COUNT(*) FROM files WHERE sha LIKE 'mirror:%'`).Scan(&files); err != nil || files != 0 {
		t.Errorf("%d mirror files left, %v", files, err)
	}
	if got := row(t, l, c).Category; got != "" {
		t.Errorf("chq Category = %q", got)
	}
	if ps := mustPairs(t, l); len(ps) != 0 {
		t.Errorf("Pairs = %+v", ps)
	}
	refs, err := l.MirrorRefusals()
	if err != nil || !reflect.DeepEqual(refs, []MirrorRefusal{{TxnID: c, AccountID: "gic"}}) {
		t.Errorf("MirrorRefusals = %+v, %v", refs, err)
	}
	if _, err := l.AddMirrorRows("gic", []int64{c}, nil, at); err == nil {
		t.Error("a refused mirror was made again")
	}

	// With the gic row exported, unpairing is refused and nothing changes.
	l = pairLedger(t)
	c = gicPurchase(t, l)
	export(t, l, mustTxns(t, l, "gic")[0].ID)
	ps, gic := mustPairs(t, l), mustTxns(t, l, "gic")
	if err := l.Unpair(ps[0].ID); err == nil || !strings.Contains(err.Error(), "already in Spendee") {
		t.Fatalf("Unpair of an exported mirror error = %v", err)
	}
	if !reflect.DeepEqual(mustPairs(t, l), ps) || !reflect.DeepEqual(mustTxns(t, l, "gic"), gic) || row(t, l, c).Category != TransferCategory {
		t.Error("a refused Unpair changed the ledger")
	}
}

func TestRemoveAccountWithPairs(t *testing.T) {
	// Removing visa, paired with chq, frees the chq row.
	l := pairLedger(t)
	c, v := visaPayment(t, l)
	if err := l.AddPairs([]NewPair{{OutID: c, InID: v, How: ByAmount}}, &PairRule{AccountID: "chq", Mode: Contains, Pattern: "PAYMENT", OtherAccountID: "visa"}, at); err != nil {
		t.Fatal(err)
	}
	if err := l.RemoveAccount("visa"); err != nil {
		t.Fatal(err)
	}
	if got := row(t, l, c).Category; got != "" {
		t.Errorf("chq Category = %q", got)
	}
	if ps := mustPairs(t, l); len(ps) != 0 {
		t.Errorf("Pairs = %+v", ps)
	}
	if rules, _ := l.PairRules(); len(rules) != 0 {
		t.Errorf("PairRules = %+v", rules)
	}

	// Removing chq deletes its generated gic row, rules and refusals.
	l = pairLedger(t)
	gicPurchase(t, l)
	c2 := addRow(t, l, "chq", day(2024, 6, 10), -100, "SAMPLE", "")
	if _, err := l.db.Exec(`INSERT INTO mirror_refusals (txn_id, account_id) VALUES (?, 'gic')`, c2); err != nil {
		t.Fatal(err)
	}
	if err := l.RemoveAccount("chq"); err != nil {
		t.Fatal(err)
	}
	if n := len(mustTxns(t, l, "gic")); n != 0 {
		t.Errorf("gic has %d rows", n)
	}
	if sts, _ := l.Statements("gic"); len(sts) != 0 {
		t.Errorf("gic statements = %+v", sts)
	}
	if rules, _ := l.PairRules(); len(rules) != 0 {
		t.Errorf("PairRules = %+v", rules)
	}
	if refs, _ := l.MirrorRefusals(); len(refs) != 0 {
		t.Errorf("MirrorRefusals = %+v", refs)
	}
	if ps := mustPairs(t, l); len(ps) != 0 {
		t.Errorf("Pairs = %+v", ps)
	}

	// Removing chq whose gic row is exported is refused; removing gic frees chq.
	l = pairLedger(t)
	c = gicPurchase(t, l)
	export(t, l, mustTxns(t, l, "gic")[0].ID)
	if err := l.RemoveAccount("chq"); err == nil || !strings.Contains(err.Error(), `"Wallet gic"`) {
		t.Errorf("RemoveAccount(chq) error = %v, want one naming the gic wallet", err)
	}
	if _, ok, _ := l.Account("chq"); !ok {
		t.Error("chq removed")
	}
	// The same when the gic row is held in a saved export.
	l = pairLedger(t)
	gicPurchase(t, l)
	if err := l.Hold([]int64{mustTxns(t, l, "gic")[0].ID}); err != nil {
		t.Fatal(err)
	}
	if err := l.RemoveAccount("chq"); err == nil || !strings.Contains(err.Error(), "saved export") {
		t.Errorf("RemoveAccount(chq) with a held gic row error = %v, want a refusal naming the saved export", err)
	}
	if n := len(mustTxns(t, l, "gic")); n != 1 {
		t.Errorf("gic has %d rows, want its held row kept", n)
	}
	l = pairLedger(t)
	c = gicPurchase(t, l)
	if err := l.RemoveAccount("gic"); err != nil {
		t.Fatal(err)
	}
	if got := row(t, l, c).Category; got != "" {
		t.Errorf("chq Category = %q", got)
	}
	if ps := mustPairs(t, l); len(ps) != 0 {
		t.Errorf("Pairs = %+v", ps)
	}
}

// A refused pair's other side may have been recategorized since; removing
// the account leaves it alone.
func TestRemoveAccountKeepsRefusedPairSide(t *testing.T) {
	l := pairLedger(t)
	c, v := visaPayment(t, l)
	if err := l.AddPairs([]NewPair{{OutID: c, InID: v, How: ByAmount}}, nil, at); err != nil {
		t.Fatal(err)
	}
	if err := l.Unpair(mustPairs(t, l)[0].ID); err != nil {
		t.Fatal(err)
	}
	setCat(t, l, v, TransferCategory)
	if err := l.RemoveAccount("chq"); err != nil {
		t.Fatal(err)
	}
	if got := row(t, l, v).Category; got != TransferCategory {
		t.Errorf("visa Category = %q, want it kept", got)
	}
	if ps := mustPairs(t, l); len(ps) != 0 {
		t.Errorf("Pairs = %+v", ps)
	}
}

// Currency is locked once an account has a live pair, and once a mirrored
// account has rows; each refusal says which.
func TestCurrencyLockedByPairsAndMirrors(t *testing.T) {
	reg := sampleRegistry()
	l := pairLedger(t)
	c, v := visaPayment(t, l)
	if err := l.AddPairs([]NewPair{{OutID: c, InID: v, How: ByAmount}}, nil, at); err != nil {
		t.Fatal(err)
	}
	chq, _, _ := l.Account("chq")
	lock, lerr := l.CurrencyLock(chq)
	chq.Currency = "USD"
	err := l.UpdateAccount(reg, chq)
	if err == nil || !strings.Contains(err.Error(), "paired") {
		t.Errorf("chq currency change error = %v, want one naming its pairs", err)
	}
	if lerr != nil || err == nil || lock != err.Error() {
		t.Errorf("CurrencyLock(chq) = %q, %v; want UpdateAccount's refusal %v", lock, lerr, err)
	}
	gicPurchase(t, l)
	if err := l.Unpair(mustPairs(t, l)[1].ID); err != nil {
		t.Fatal(err)
	}
	// The mirror is undone, so gic has no rows and its currency is free.
	gic, _, _ := l.Account("gic")
	if lock, err := l.CurrencyLock(gic); lock != "" || err != nil {
		t.Errorf("CurrencyLock(gic) without rows = %q, %v; want none", lock, err)
	}
	gic.Currency = "USD"
	if err := l.UpdateAccount(reg, gic); err != nil {
		t.Fatalf("gic without rows: %v", err)
	}
	gic.Currency = "CAD"
	if err := l.UpdateAccount(reg, gic); err != nil {
		t.Fatal(err)
	}
	// A mirrored account with rows keeps its currency, paired or not.
	addRow(t, l, "gic", day(2024, 6, 3), 100, "SAMPLE", "")
	gic.Currency = "USD"
	if err := l.UpdateAccount(reg, gic); err == nil || !strings.Contains(err.Error(), "has rows") {
		t.Errorf("gic currency change error = %v, want one naming its rows", err)
	}
	if lock, _ := l.CurrencyLock(gic); !strings.Contains(lock, "has rows") {
		t.Errorf("CurrencyLock(gic) with rows = %q, want one naming its rows", lock)
	}
	// Unpaired, chq's currency is free again.
	if err := l.Unpair(mustPairs(t, l)[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := l.UpdateAccount(reg, chq); err != nil {
		t.Errorf("chq without live pairs: %v", err)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// addTFSA adds tfsa, a CAD investment account, to a pairLedger.
func addTFSA(t *testing.T, l *Ledger) {
	t.Helper()
	reg := &statement.Registry{}
	reg.Add(statement.Parser{ID: "sample-invest", Institution: "Sample Invest", Format: "CSV", Kinds: []statement.Kind{statement.Investment}})
	if err := l.AddAccount(reg, Account{ID: "tfsa", Institution: "Sample Invest", Kind: statement.Investment,
		Formats: []string{"sample-invest"}, Currency: "CAD", Wallet: "Wallet tfsa", Match: "5555"}); err != nil {
		t.Fatal(err)
	}
}

func TestReplaceMirror(t *testing.T) {
	l := pairLedger(t)
	addTFSA(t, l)
	c := gicPurchase(t, l)
	tf := addRow(t, l, "tfsa", day(2024, 6, 5), 50000, "SAMPLE DEPOSIT", "")
	mp := mustPairs(t, l)[0].ID
	rule := &PairRule{AccountID: "chq", Mode: Contains, Pattern: "SAMPLE GIC", OtherAccountID: "tfsa"}
	if err := l.ReplaceMirror(mp, NewPair{OutID: c, InID: tf, How: ByUser}, rule, at); err != nil {
		t.Fatal(err)
	}
	if rules, _ := l.PairRules(); len(rules) != 2 || rules[1].OtherAccountID != "tfsa" || rules[1].Pattern != "SAMPLE GIC" {
		t.Errorf("PairRules = %+v", rules)
	}
	if n := len(mustTxns(t, l, "gic")); n != 0 {
		t.Errorf("gic has %d rows", n)
	}
	if sts, _ := l.Statements("gic"); len(sts) != 0 {
		t.Errorf("gic statements = %+v", sts)
	}
	var files int
	if err := l.db.QueryRow(`SELECT COUNT(*) FROM files WHERE sha LIKE 'mirror:%'`).Scan(&files); err != nil || files != 0 {
		t.Errorf("%d mirror files left, %v", files, err)
	}
	refs, err := l.MirrorRefusals()
	if err != nil || !reflect.DeepEqual(refs, []MirrorRefusal{{TxnID: c, AccountID: "gic"}}) {
		t.Errorf("MirrorRefusals = %+v, %v", refs, err)
	}
	ps := mustPairs(t, l)
	if len(ps) != 1 || ps[0].How != ByUser || ps[0].OutID != c || ps[0].InID != tf || ps[0].Refused {
		t.Errorf("Pairs = %+v", ps)
	}
	for _, id := range []int64{c, tf} {
		if got := row(t, l, id).Category; got != TransferCategory {
			t.Errorf("txn %d Category = %q", id, got)
		}
	}
}

func TestReplaceMirrorRefuses(t *testing.T) {
	type rows struct{ chq, tfsa, visa, mirror, amount int64 }
	tests := []struct {
		name   string
		setup  func(*testing.T, *Ledger, rows)
		pairID func(rows) int64
		pair   func(rows) NewPair
		phrase string
	}{
		{"generated row exported", func(t *testing.T, l *Ledger, r rows) { export(t, l, mustTxns(t, l, "gic")[0].ID) },
			func(r rows) int64 { return r.mirror }, func(r rows) NewPair { return NewPair{r.chq, r.tfsa, ByUser} }, "already in Spendee"},
		{"pair is ByAmount", nil, func(r rows) int64 { return r.amount },
			func(r rows) NewPair { return NewPair{r.chq, r.tfsa, ByUser} }, "is not a mirror"},
		{"p doesn't include the source row", nil, func(r rows) int64 { return r.mirror },
			func(r rows) NewPair { return NewPair{r.visa, r.tfsa, ByUser} }, "doesn't include"},
		{"tfsa row categorized Rent", func(t *testing.T, l *Ledger, r rows) { setCat(t, l, r.tfsa, "Rent") },
			func(r rows) int64 { return r.mirror }, func(r rows) NewPair { return NewPair{r.chq, r.tfsa, ByUser} }, `is categorized "Rent"`},
		{"amounts differ", func(t *testing.T, l *Ledger, r rows) {
			if _, err := l.db.Exec(`UPDATE txns SET amount=50100 WHERE id=?`, r.tfsa); err != nil {
				t.Fatal(err)
			}
		}, func(r rows) int64 { return r.mirror }, func(r rows) NewPair { return NewPair{r.chq, r.tfsa, ByUser} }, "not equal and opposite"},
		{"zero pair id", nil, func(r rows) int64 { return 0 },
			func(r rows) NewPair { return NewPair{r.chq, r.tfsa, ByUser} }, "pair id is zero"},
		{"not by user", nil, func(r rows) int64 { return r.mirror },
			func(r rows) NewPair { return NewPair{r.chq, r.tfsa, ByAmount} }, "made by the user"},
		{"unknown pair", nil, func(r rows) int64 { return 9999 },
			func(r rows) NewPair { return NewPair{r.chq, r.tfsa, ByUser} }, "does not exist"},
		{"refused mirror", func(t *testing.T, l *Ledger, r rows) {
			if _, err := l.db.Exec(`UPDATE pairs SET refused=1 WHERE id=?`, r.mirror); err != nil {
				t.Fatal(err)
			}
		}, func(r rows) int64 { return r.mirror }, func(r rows) NewPair { return NewPair{r.chq, r.tfsa, ByUser} }, "is not a mirror"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := pairLedger(t)
			addTFSA(t, l)
			var r rows
			r.chq = gicPurchase(t, l)
			r.mirror = mustPairs(t, l)[0].ID
			r.tfsa = addRow(t, l, "tfsa", day(2024, 6, 5), 50000, "SAMPLE DEPOSIT", "")
			o := addRow(t, l, "wise-cad", day(2024, 6, 3), -35000, "SAMPLE", "")
			r.visa = addRow(t, l, "visa", day(2024, 6, 4), 35000, "SAMPLE", "")
			if err := l.AddPairs([]NewPair{{OutID: o, InID: r.visa, How: ByAmount}}, nil, at); err != nil {
				t.Fatal(err)
			}
			r.amount = mustPairs(t, l)[1].ID
			if tt.setup != nil {
				tt.setup(t, l, r)
			}
			pairs, gic, refs := mustPairs(t, l), mustTxns(t, l, "gic"), len(mustRefusals(t, l))
			if err := l.ReplaceMirror(tt.pairID(r), tt.pair(r), nil, at); err == nil || !strings.Contains(err.Error(), tt.phrase) {
				t.Fatalf("ReplaceMirror error = %v, want one containing %q", err, tt.phrase)
			}
			if !reflect.DeepEqual(mustPairs(t, l), pairs) || !reflect.DeepEqual(mustTxns(t, l, "gic"), gic) || len(mustRefusals(t, l)) != refs {
				t.Error("a refused ReplaceMirror changed the ledger")
			}
		})
	}
}

func mustRefusals(t *testing.T, l *Ledger) []MirrorRefusal {
	t.Helper()
	r, err := l.MirrorRefusals()
	if err != nil {
		t.Fatal(err)
	}
	return r
}
