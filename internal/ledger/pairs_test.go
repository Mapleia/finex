package ledger

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"finex/internal/money"
	"finex/internal/statement"
)

// sampleRegistry has one parser, "sample-csv", for every kind the pair tests use.
func sampleRegistry() *statement.Registry {
	reg := &statement.Registry{}
	reg.Add(statement.Parser{ID: "sample-csv", Institution: "Sample Bank", Format: "CSV",
		Kinds: []statement.Kind{statement.Chequing, statement.Credit, statement.Multicurrency}})
	return reg
}

// pairLedger holds chq (CAD chequing), visa (CAD credit), wise-cad (CAD) and
// wise-usd (USD multicurrency), and gic (CAD mirrored).
func pairLedger(t *testing.T) *Ledger {
	t.Helper()
	l := openTemp(t)
	reg := sampleRegistry()
	for _, a := range []Account{
		{ID: "chq", Kind: statement.Chequing, Currency: "CAD", Match: "1111"},
		{ID: "visa", Kind: statement.Credit, Currency: "CAD", Match: "2222"},
		{ID: "wise-cad", Kind: statement.Multicurrency, Currency: "CAD", Match: "3333"},
		{ID: "wise-usd", Kind: statement.Multicurrency, Currency: "USD", Match: "4444"},
	} {
		a.Institution, a.Formats, a.Wallet = "Sample Bank", []string{"sample-csv"}, "Wallet "+a.ID
		if err := l.AddAccount(reg, a); err != nil {
			t.Fatal(err)
		}
	}
	gic := Account{ID: "gic", Institution: "Sample Bank", Kind: statement.Mirrored, Currency: "CAD", Wallet: "Wallet gic"}
	if err := l.AddAccount(reg, gic); err != nil {
		t.Fatal(err)
	}
	return l
}

var rowSeq int

// addRow stores one transaction in account, in its own file, and returns its id.
func addRow(t *testing.T, l *Ledger, account string, date time.Time, amount money.Minor, desc, sourceID string) int64 {
	t.Helper()
	a, ok, err := l.Account(account)
	if err != nil || !ok {
		t.Fatalf("Account(%q) = %v, %v", account, ok, err)
	}
	rowSeq++
	sha := fmt.Sprintf("row-%d", rowSeq)
	rec := StatementRecord{AccountID: account, IDMethod: "content", St: statement.Statement{
		Currency: a.Currency, Kind: a.Kind, From: date, To: date,
		Txns: []statement.Txn{{Date: date, Amount: amount, Description: desc, SourceID: sourceID}},
	}}
	mustIngest(t, l, FileRecord{SHA: sha, Name: sha, ParserID: "sample-csv", IngestedAt: date}, rec)
	var id int64
	if err := l.db.QueryRow(`SELECT MAX(id) FROM txns`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// row returns the stored transaction with the given id.
func row(t *testing.T, l *Ledger, id int64) Txn {
	t.Helper()
	var account string
	if err := l.db.QueryRow(`SELECT account_id FROM txns WHERE id=?`, id).Scan(&account); err != nil {
		t.Fatalf("txn %d: %v", id, err)
	}
	for _, x := range mustTxns(t, l, account) {
		if x.ID == id {
			return x
		}
	}
	t.Fatalf("txn %d not found", id)
	return Txn{}
}

func export(t *testing.T, l *Ledger, id int64) {
	t.Helper()
	x := row(t, l, id)
	if _, err := l.ConfirmBatch(x.AccountID, []int64{id}, nil, day(2024, 1, 1), day(2024, 12, 1)); err != nil {
		t.Fatal(err)
	}
}

func setCat(t *testing.T, l *Ledger, id int64, cat string) {
	t.Helper()
	if err := l.SetCategory([]int64{id}, cat, nil); err != nil {
		t.Fatal(err)
	}
}

func mustPairs(t *testing.T, l *Ledger) []Pair {
	t.Helper()
	ps, err := l.Pairs()
	if err != nil {
		t.Fatal(err)
	}
	return ps
}

func mustCategories(t *testing.T, l *Ledger) []string {
	t.Helper()
	c, err := l.Categories()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

var at = day(2024, 7, 1)

func TestBareSourceID(t *testing.T) {
	for in, want := range map[string]string{"BALANCE-4/out": "BALANCE-4", "TRANSFER-1": "TRANSFER-1", "": "", "/in": ""} {
		if got := BareSourceID(in); got != want {
			t.Errorf("BareSourceID(%q) = %q, want %q", in, got, want)
		}
	}
}

// visaPayment stores chq -35000 and visa +35000 on nearby dates and pairs them by amount.
func visaPayment(t *testing.T, l *Ledger) (chqRow, visaRow int64) {
	t.Helper()
	chqRow = addRow(t, l, "chq", day(2024, 6, 3), -35000, "PAYMENT SAMPLE VISA", "")
	visaRow = addRow(t, l, "visa", day(2024, 6, 4), 35000, "SAMPLE PAYMENT RECEIVED", "")
	return chqRow, visaRow
}

func TestAddPairsSetsTransfer(t *testing.T) {
	l := pairLedger(t)
	if err := l.SetCategories([]string{"Rent"}); err != nil {
		t.Fatal(err)
	}
	c, v := visaPayment(t, l)
	if err := l.AddPairs([]NewPair{{OutID: c, InID: v, How: ByAmount}}, nil, at); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{c, v} {
		if got := row(t, l, id).Category; got != TransferCategory {
			t.Errorf("txn %d Category = %q, want %q", id, got, TransferCategory)
		}
	}
	if got, want := mustCategories(t, l), []string{"Rent", "Transfer"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Categories = %v, want %v", got, want)
	}
	ps := mustPairs(t, l)
	if len(ps) != 1 || ps[0].How != ByAmount || ps[0].OutID != c || ps[0].InID != v || ps[0].Refused {
		t.Errorf("Pairs = %+v", ps)
	}
}

func TestAddPairsKeepsCategoryAndExported(t *testing.T) {
	l := pairLedger(t)
	c, v := visaPayment(t, l)
	setCat(t, l, c, "Card payment")
	setCat(t, l, v, TransferCategory)
	export(t, l, v)
	before := row(t, l, v)
	if err := l.AddPairs([]NewPair{{OutID: c, InID: v, How: ByUser}}, nil, at); err != nil {
		t.Fatal(err)
	}
	if got := row(t, l, c).Category; got != "Card payment" {
		t.Errorf("chq Category = %q, want it kept", got)
	}
	if got := row(t, l, v); !reflect.DeepEqual(got, before) {
		t.Errorf("exported row changed:\n got  %+v\n want %+v", got, before)
	}
}

func TestAddPairsByID(t *testing.T) {
	l := pairLedger(t)
	o := addRow(t, l, "wise-cad", day(2024, 6, 3), -10000, "SAMPLE CONVERSION", "BALANCE-4/out")
	i := addRow(t, l, "wise-usd", day(2024, 6, 3), 7350, "SAMPLE CONVERSION", "BALANCE-4/in")
	if err := l.AddPairs([]NewPair{{OutID: o, InID: i, How: ByAmount}}, nil, at); err == nil {
		t.Error("ByAmount across currencies succeeded")
	}
	if err := l.AddPairs([]NewPair{{OutID: o, InID: i, How: ByID}}, nil, at); err != nil {
		t.Fatal(err)
	}
	if ps := mustPairs(t, l); len(ps) != 1 || ps[0].How != ByID {
		t.Errorf("Pairs = %+v", ps)
	}
}

// TestAddPairsByIDNeedsFormatAndWindow: a shared id pairs only two rows of
// one format within PairWindow days.
func TestAddPairsByIDNeedsFormatAndWindow(t *testing.T) {
	for name, tc := range map[string]struct {
		inDate time.Time
		format string
		phrase string
	}{
		"6 days apart": {day(2024, 6, 9), "sample-csv", "days apart"},
		"other format": {day(2024, 6, 3), "other-csv", "don't share a transaction id"},
	} {
		t.Run(name, func(t *testing.T) {
			l := pairLedger(t)
			o := addRow(t, l, "wise-cad", day(2024, 6, 3), -10000, "SAMPLE CONVERSION", "BALANCE-4/out")
			i := addRow(t, l, "wise-usd", tc.inDate, 7350, "SAMPLE CONVERSION", "BALANCE-4/in")
			if _, err := l.db.Exec(`UPDATE files SET parser_id=? WHERE sha=(SELECT s.file_sha FROM txns t
				JOIN statements s ON s.id = t.statement_id WHERE t.id=?)`, tc.format, i); err != nil {
				t.Fatal(err)
			}
			err := l.AddPairs([]NewPair{{OutID: o, InID: i, How: ByID}}, nil, at)
			if err == nil || !strings.Contains(err.Error(), tc.phrase) {
				t.Errorf("AddPairs = %v, want an error containing %q", err, tc.phrase)
			}
		})
	}
}

func TestAddPairsRefuses(t *testing.T) {
	type rows struct{ chqOut, chqIn, visaIn, visaIn2, visaOff, usdIn, wiseOut, wiseIn5, gicIn int64 }
	tests := []struct {
		name  string
		setup func(*testing.T, *Ledger, rows)
		pairs func(rows) []NewPair
	}{
		{"same account", nil, func(r rows) []NewPair { return []NewPair{{r.chqOut, r.chqIn, ByUser}} }},
		{"both positive", nil, func(r rows) []NewPair { return []NewPair{{r.chqIn, r.visaIn, ByUser}} }},
		{"amounts differ", nil, func(r rows) []NewPair { return []NewPair{{r.chqOut, r.visaOff, ByAmount}} }},
		{"currencies differ", nil, func(r rows) []NewPair { return []NewPair{{r.chqOut, r.usdIn, ByAmount}} }},
		{"ByID with empty ids", nil, func(r rows) []NewPair { return []NewPair{{r.chqOut, r.visaIn, ByID}} }},
		{"ByID with different ids", nil, func(r rows) []NewPair { return []NewPair{{r.wiseOut, r.wiseIn5, ByID}} }},
		{"out already paired", func(t *testing.T, l *Ledger, r rows) {
			if err := l.AddPairs([]NewPair{{r.chqOut, r.visaIn, ByAmount}}, nil, at); err != nil {
				t.Fatal(err)
			}
		}, func(r rows) []NewPair { return []NewPair{{r.chqOut, r.visaIn2, ByAmount}} }},
		{"refused pair", func(t *testing.T, l *Ledger, r rows) {
			if err := l.AddPairs([]NewPair{{r.chqOut, r.visaIn, ByAmount}}, nil, at); err != nil {
				t.Fatal(err)
			}
			if err := l.Unpair(mustPairs(t, l)[0].ID); err != nil {
				t.Fatal(err)
			}
		}, func(r rows) []NewPair { return []NewPair{{r.chqOut, r.visaIn, ByUser}} }},
		{"both exported", func(t *testing.T, l *Ledger, r rows) {
			export(t, l, r.chqOut)
			export(t, l, r.visaIn)
		}, func(r rows) []NewPair { return []NewPair{{r.chqOut, r.visaIn, ByAmount}} }},
		{"zero ID", nil, func(r rows) []NewPair { return []NewPair{{0, r.visaIn, ByAmount}} }},
		{"unknown ID", nil, func(r rows) []NewPair { return []NewPair{{r.chqOut, 9999, ByAmount}} }},
		{"ByMirror", nil, func(r rows) []NewPair { return []NewPair{{r.chqOut, r.visaIn, ByMirror}} }},
		{"unknown How", nil, func(r rows) []NewPair { return []NewPair{{r.chqOut, r.visaIn, "guess"}} }},
		{"a mirrored account's row", nil, func(r rows) []NewPair { return []NewPair{{r.chqOut, r.gicIn, ByUser}} }},
		{"empty list", nil, func(r rows) []NewPair { return nil }},
		{"one row in two pairs of the call", nil, func(r rows) []NewPair {
			return []NewPair{{r.chqOut, r.visaIn, ByAmount}, {r.chqOut, r.visaIn2, ByAmount}}
		}},
	}
	// Each case's refusal names its reason.
	phrase := map[string]string{
		"same account":                     "both rows are in account",
		"both positive":                    "out side must be negative",
		"amounts differ":                   "not equal and opposite",
		"currencies differ":                "not equal and opposite",
		"ByID with empty ids":              "don't share a transaction id",
		"ByID with different ids":          "don't share a transaction id",
		"out already paired":               "already paired",
		"refused pair":                     "unpaired before",
		"both exported":                    "already in Spendee",
		"zero ID":                          "is zero",
		"unknown ID":                       "does not exist",
		"ByMirror":                         "only by AddMirrorRows",
		"unknown How":                      "is not id, amount or user",
		"a mirrored account's row":         "mirrored wallet's row",
		"empty list":                       "no pairs given",
		"one row in two pairs of the call": "listed more than once",
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := pairLedger(t)
			if err := l.SetCategories([]string{"Rent"}); err != nil {
				t.Fatal(err)
			}
			var r rows
			r.chqOut, r.visaIn = visaPayment(t, l)
			r.chqIn = addRow(t, l, "chq", day(2024, 6, 3), 35000, "SAMPLE DEPOSIT", "")
			r.visaIn2 = addRow(t, l, "visa", day(2024, 6, 5), 35000, "SAMPLE PAYMENT RECEIVED", "")
			r.visaOff = addRow(t, l, "visa", day(2024, 6, 4), 35001, "SAMPLE PAYMENT RECEIVED", "")
			r.usdIn = addRow(t, l, "wise-usd", day(2024, 6, 4), 35000, "SAMPLE TOP UP", "")
			r.wiseOut = addRow(t, l, "wise-cad", day(2024, 6, 3), -10000, "SAMPLE CONVERSION", "BALANCE-4/out")
			r.wiseIn5 = addRow(t, l, "wise-usd", day(2024, 6, 3), 7350, "SAMPLE CONVERSION", "BALANCE-5/in")
			r.gicIn = addRow(t, l, "gic", day(2024, 6, 3), 35000, "SAMPLE", "")
			if tt.setup != nil {
				tt.setup(t, l, r)
			}
			pairsBefore, catsBefore := mustPairs(t, l), mustCategories(t, l)
			chqBefore := row(t, l, r.chqOut)
			if err := l.AddPairs(tt.pairs(r), nil, at); err == nil || phrase[tt.name] == "" || !strings.Contains(err.Error(), phrase[tt.name]) {
				t.Fatalf("AddPairs error = %v, want one containing %q", err, phrase[tt.name])
			}
			if got := mustPairs(t, l); !reflect.DeepEqual(got, pairsBefore) {
				t.Errorf("Pairs = %+v, want %+v", got, pairsBefore)
			}
			if got := mustCategories(t, l); !reflect.DeepEqual(got, catsBefore) {
				t.Errorf("Categories = %v, want %v", got, catsBefore)
			}
			if got := row(t, l, r.chqOut); !reflect.DeepEqual(got, chqBefore) {
				t.Errorf("chq row changed: %+v", got)
			}
		})
	}
}

func TestAddPairsRule(t *testing.T) {
	l := pairLedger(t)
	c, v := visaPayment(t, l)
	p := []NewPair{{OutID: c, InID: v, How: ByUser}}
	phrase := map[string]string{
		"pattern not matching": "doesn't match",
		"other not the side":   "is not the other side",
		"blank pattern":        "Pattern is empty",
		"bad mode":             `Mode "regex"`,
		"account not a side":   "is not the account of transaction",
		"empty account":        "account is empty",
		"same accounts":        "both sides",
	}
	for name, r := range map[string]PairRule{
		"pattern not matching": {AccountID: "chq", Mode: Contains, Pattern: "SAMPLE GIC", OtherAccountID: "visa"},
		"other not the side":   {AccountID: "chq", Mode: Contains, Pattern: "PAYMENT", OtherAccountID: "wise-cad"},
		"blank pattern":        {AccountID: "chq", Mode: Contains, Pattern: "  ", OtherAccountID: "visa"},
		"bad mode":             {AccountID: "chq", Mode: "regex", Pattern: "PAYMENT", OtherAccountID: "visa"},
		"account not a side":   {AccountID: "wise-cad", Mode: Contains, Pattern: "PAYMENT", OtherAccountID: "visa"},
		"empty account":        {AccountID: "", Mode: Contains, Pattern: "PAYMENT", OtherAccountID: "visa"},
		"same accounts":        {AccountID: "chq", Mode: Contains, Pattern: "PAYMENT", OtherAccountID: "chq"},
	} {
		if err := l.AddPairs(p, &r, at); err == nil || phrase[name] == "" || !strings.Contains(err.Error(), phrase[name]) {
			t.Errorf("%s: AddPairs error = %v, want one containing %q", name, err, phrase[name])
		}
		if ps := mustPairs(t, l); len(ps) != 0 {
			t.Fatalf("%s: a pair was stored: %+v", name, ps)
		}
	}
	rule := PairRule{AccountID: "chq", Mode: Contains, Pattern: "  PAYMENT SAMPLE VISA ", OtherAccountID: "visa"}
	if err := l.AddPairs(p, &rule, at); err != nil {
		t.Fatal(err)
	}
	rules, err := l.PairRules()
	if err != nil {
		t.Fatal(err)
	}
	want := PairRule{ID: rules[0].ID, AccountID: "chq", Mode: Contains, Pattern: "PAYMENT SAMPLE VISA", OtherAccountID: "visa"}
	if len(rules) != 1 || rules[0] != want || want.ID == 0 {
		t.Fatalf("PairRules = %+v, want [%+v]", rules, want)
	}
	// The same rule again is refused, with the pair it came with.
	c2 := addRow(t, l, "chq", day(2024, 7, 3), -35000, "PAYMENT SAMPLE VISA", "")
	v2 := addRow(t, l, "visa", day(2024, 7, 4), 35000, "SAMPLE PAYMENT RECEIVED", "")
	if err := l.AddPairs([]NewPair{{OutID: c2, InID: v2, How: ByUser}}, &rule, at); err == nil || !strings.Contains(err.Error(), "already stored") {
		t.Errorf("duplicate rule error = %v, want one saying it is already stored", err)
	}
	if ps := mustPairs(t, l); len(ps) != 1 {
		t.Errorf("Pairs = %+v, want the first one only", ps)
	}
	if _, err := l.db.Exec(`INSERT INTO pair_rules (account_id, mode, pattern, other_account_id) VALUES ('chq', 'contains', 'PAYMENT SAMPLE VISA', 'visa')`); err == nil {
		t.Error("the schema took a duplicate pair rule")
	}
	if err := l.RemovePairRule(0); err == nil || !strings.Contains(err.Error(), "is zero") {
		t.Errorf("RemovePairRule(0) error = %v", err)
	}
	if err := l.RemovePairRule(want.ID); err != nil {
		t.Fatal(err)
	}
	if err := l.RemovePairRule(want.ID); err == nil {
		t.Error("RemovePairRule of a removed rule succeeded")
	}
	if rules, _ := l.PairRules(); len(rules) != 0 {
		t.Errorf("PairRules after remove = %+v", rules)
	}
}

func TestPairPartners(t *testing.T) {
	l := pairLedger(t)
	c, v := visaPayment(t, l)
	if err := l.AddPairs([]NewPair{{OutID: c, InID: v, How: ByAmount}}, nil, at); err != nil {
		t.Fatal(err)
	}
	c2 := addRow(t, l, "chq", day(2024, 6, 10), -2000, "SAMPLE", "")
	v2 := addRow(t, l, "visa", day(2024, 6, 10), 2000, "SAMPLE", "")
	if err := l.AddPairs([]NewPair{{OutID: c2, InID: v2, How: ByAmount}}, nil, at); err != nil {
		t.Fatal(err)
	}
	if err := l.Unpair(mustPairs(t, l)[1].ID); err != nil {
		t.Fatal(err)
	}
	got, err := l.PairPartners("chq")
	if err != nil {
		t.Fatal(err)
	}
	if want := map[int64]string{c: "visa"}; !reflect.DeepEqual(got, want) {
		t.Errorf("PairPartners(chq) = %v, want %v", got, want)
	}
	if got, _ := l.PairPartners("visa"); !reflect.DeepEqual(got, map[int64]string{v: "chq"}) {
		t.Errorf("PairPartners(visa) = %v", got)
	}
	if _, err := l.PairPartners(""); err == nil {
		t.Error("PairPartners(\"\") succeeded")
	}
}

func TestUnpairResetsCategory(t *testing.T) {
	l := pairLedger(t)
	c, v := visaPayment(t, l)
	if err := l.AddPairs([]NewPair{{OutID: c, InID: v, How: ByAmount}}, nil, at); err != nil {
		t.Fatal(err)
	}
	if err := l.Unpair(mustPairs(t, l)[0].ID); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{c, v} {
		if got := row(t, l, id).Category; got != "" {
			t.Errorf("txn %d Category = %q, want empty", id, got)
		}
	}
	if ps := mustPairs(t, l); len(ps) != 1 || !ps[0].Refused {
		t.Errorf("Pairs = %+v, want one refused", ps)
	}
	if err := l.AddPairs([]NewPair{{OutID: c, InID: v, How: ByAmount}}, nil, at); err == nil {
		t.Error("a refused pair was made again")
	}
}

// TestHeldRowsAreTreatedAsExported: a row in a saved, unconfirmed export is
// reported Held, keeps its category on Unpair, and blocks DropAutoPairs.
func TestHeldRowsAreTreatedAsExported(t *testing.T) {
	l := pairLedger(t)
	c, v := visaPayment(t, l)
	if err := l.AddPairs([]NewPair{{OutID: c, InID: v, How: ByAmount}}, nil, at); err != nil {
		t.Fatal(err)
	}
	if err := l.Hold([]int64{c}); err != nil {
		t.Fatal(err)
	}
	if !row(t, l, c).Held || row(t, l, v).Held {
		t.Fatalf("Held = %v, %v; want only the held row", row(t, l, c).Held, row(t, l, v).Held)
	}
	id := mustPairs(t, l)[0].ID
	if err := l.DropAutoPairs([]int64{id}); err == nil {
		t.Error("DropAutoPairs of a held row's pair: no error")
	}
	if err := l.Unpair(id); err != nil {
		t.Fatal(err)
	}
	if got := row(t, l, c).Category; got != TransferCategory {
		t.Errorf("held row Category = %q, want %q", got, TransferCategory)
	}
	if got := row(t, l, v).Category; got != "" {
		t.Errorf("other row Category = %q, want empty", got)
	}
	if err := l.Hold(nil); err != nil {
		t.Fatal(err)
	}
	if row(t, l, c).Held {
		t.Error("Hold(nil) kept the row held")
	}
	for _, ids := range [][]int64{{0}, {c + 1000}} {
		if err := l.Hold(ids); err == nil {
			t.Errorf("Hold(%v): no error", ids)
		}
	}
}

func TestUnpairRefuses(t *testing.T) {
	l := pairLedger(t)
	if err := l.Unpair(0); err == nil {
		t.Error("Unpair(0) succeeded")
	}
	if err := l.Unpair(42); err == nil {
		t.Error("Unpair of an unknown id succeeded")
	}
	c, v := visaPayment(t, l)
	if err := l.AddPairs([]NewPair{{OutID: c, InID: v, How: ByAmount}}, nil, at); err != nil {
		t.Fatal(err)
	}
	id := mustPairs(t, l)[0].ID
	if err := l.Unpair(id); err != nil {
		t.Fatal(err)
	}
	if err := l.Unpair(id); err == nil {
		t.Error("Unpair of a refused pair succeeded")
	}

	c2 := addRow(t, l, "chq", day(2024, 6, 10), -2000, "SAMPLE", "")
	v2 := addRow(t, l, "visa", day(2024, 6, 10), 2000, "SAMPLE", "")
	if err := l.AddPairs([]NewPair{{OutID: c2, InID: v2, How: ByAmount}}, nil, at); err != nil {
		t.Fatal(err)
	}
	export(t, l, c2)
	export(t, l, v2)
	ps := mustPairs(t, l)
	if err := l.Unpair(ps[1].ID); err == nil || !strings.Contains(err.Error(), "already in Spendee") {
		t.Errorf("Unpair of a pair exported on both sides error = %v", err)
	}
	if got := mustPairs(t, l); !slices.Equal(got, ps) {
		t.Errorf("Pairs changed: %+v", got)
	}
}

func TestDropAutoPairs(t *testing.T) {
	l := pairLedger(t)
	c, v := visaPayment(t, l)
	if err := l.AddPairs([]NewPair{{OutID: c, InID: v, How: ByAmount}}, nil, at); err != nil {
		t.Fatal(err)
	}
	if err := l.DropAutoPairs([]int64{mustPairs(t, l)[0].ID}); err != nil {
		t.Fatal(err)
	}
	if ps := mustPairs(t, l); len(ps) != 0 {
		t.Errorf("Pairs = %+v, want none, not even refused", ps)
	}
	for _, id := range []int64{c, v} {
		if got := row(t, l, id).Category; got != "" {
			t.Errorf("txn %d Category = %q", id, got)
		}
	}
}

func TestDropAutoPairsRefuses(t *testing.T) {
	for name, tt := range map[string]struct {
		how    PairHow
		setup  func(*testing.T, *Ledger, int64, int64)
		phrase string
	}{
		"zero id":       {ByAmount, nil, "is zero"},
		"by user":       {ByUser, nil, "not an automatic amount pair"},
		"refused":       {ByAmount, func(t *testing.T, l *Ledger, c, v int64) { l.Unpair(mustPairs(t, l)[0].ID) }, "not an automatic amount pair"},
		"side exported": {ByAmount, func(t *testing.T, l *Ledger, c, v int64) { export(t, l, v) }, "already in Spendee"},
	} {
		t.Run(name, func(t *testing.T) {
			l := pairLedger(t)
			c, v := visaPayment(t, l)
			if err := l.AddPairs([]NewPair{{OutID: c, InID: v, How: tt.how}}, nil, at); err != nil {
				t.Fatal(err)
			}
			if tt.setup != nil {
				tt.setup(t, l, c, v)
			}
			id := mustPairs(t, l)[0].ID
			if name == "zero id" {
				id = 0
			}
			before := mustPairs(t, l)
			if err := l.DropAutoPairs([]int64{id}); err == nil || !strings.Contains(err.Error(), tt.phrase) {
				t.Fatalf("DropAutoPairs error = %v, want one containing %q", err, tt.phrase)
			}
			if got := mustPairs(t, l); !reflect.DeepEqual(got, before) {
				t.Errorf("Pairs = %+v", got)
			}
		})
	}
}

func TestRefuse(t *testing.T) {
	l := pairLedger(t)
	c, v := visaPayment(t, l)
	if err := l.Refuse([]NewPair{{OutID: c, InID: v}}, []MirrorRefusal{{TxnID: c, AccountID: "gic"}}, at); err != nil {
		t.Fatal(err)
	}
	ps := mustPairs(t, l)
	if len(ps) != 1 || !ps[0].Refused || ps[0].OutID != c || ps[0].InID != v {
		t.Errorf("Pairs = %+v", ps)
	}
	if refs, _ := l.MirrorRefusals(); !reflect.DeepEqual(refs, []MirrorRefusal{{TxnID: c, AccountID: "gic"}}) {
		t.Errorf("MirrorRefusals = %+v", refs)
	}
	if err := l.AddPairs([]NewPair{{OutID: c, InID: v, How: ByUser}}, nil, at); err == nil {
		t.Error("a refused pair was made")
	}
	for name, tt := range map[string]struct {
		ps     []NewPair
		ms     []MirrorRefusal
		phrase string
	}{
		"nothing":       {nil, nil, "nothing to refuse"},
		"zero id":       {[]NewPair{{OutID: 0, InID: v}}, nil, "is zero"},
		"empty account": {nil, []MirrorRefusal{{TxnID: c}}, "account ID is empty"},
		"unknown txn":   {[]NewPair{{OutID: 9999, InID: v}}, nil, "does not exist"},
	} {
		l := pairLedger(t)
		if err := l.Refuse(tt.ps, tt.ms, at); err == nil || !strings.Contains(err.Error(), tt.phrase) {
			t.Errorf("%s: Refuse error = %v, want one containing %q", name, err, tt.phrase)
		}
		if ps := mustPairs(t, l); len(ps) != 0 {
			t.Errorf("%s: Pairs = %+v", name, ps)
		}
	}
}

// TestUnpairRefusal checks that UnpairRefusal gives the sentence Unpair fails
// with, and "" exactly when Unpair succeeds.
func TestUnpairRefusal(t *testing.T) {
	type setup func(t *testing.T, l *Ledger) int64 // returns the pair's id
	amountPair := func(t *testing.T, l *Ledger) (c, v, id int64) {
		c, v = visaPayment(t, l)
		if err := l.AddPairs([]NewPair{{OutID: c, InID: v, How: ByAmount}}, nil, at); err != nil {
			t.Fatal(err)
		}
		return c, v, mustPairs(t, l)[0].ID
	}
	for name, c := range map[string]struct {
		setup setup
		want  string // a substring of the refusal; "" when Unpair is allowed
	}{
		"plain pair": {func(t *testing.T, l *Ledger) int64 { _, _, id := amountPair(t, l); return id }, ""},
		"one side exported": {func(t *testing.T, l *Ledger) int64 {
			_, v, id := amountPair(t, l)
			export(t, l, v)
			return id
		}, ""},
		"both sides exported": {func(t *testing.T, l *Ledger) int64 {
			c, v, id := amountPair(t, l)
			export(t, l, c)
			export(t, l, v)
			return id
		}, "already in Spendee"},
		"mirror, source exported": {func(t *testing.T, l *Ledger) int64 {
			c := gicPurchase(t, l)
			export(t, l, c)
			return mustPairs(t, l)[0].ID
		}, ""},
		"mirror, generated row exported": {func(t *testing.T, l *Ledger) int64 {
			gicPurchase(t, l)
			export(t, l, mustTxns(t, l, "gic")[0].ID)
			return mustPairs(t, l)[0].ID
		}, `the mirrored row in wallet "Wallet gic" is already in Spendee`},
		"both sides held": {func(t *testing.T, l *Ledger) int64 {
			c, v, id := amountPair(t, l)
			if err := l.Hold([]int64{c, v}); err != nil {
				t.Fatal(err)
			}
			return id
		}, "both rows of pair 1 are in a saved export"},
		"one side held, one exported": {func(t *testing.T, l *Ledger) int64 {
			c, v, id := amountPair(t, l)
			export(t, l, c)
			if err := l.Hold([]int64{v}); err != nil {
				t.Fatal(err)
			}
			return id
		}, "in Spendee or a saved export"},
		"mirror, generated row held": {func(t *testing.T, l *Ledger) int64 {
			gicPurchase(t, l)
			if err := l.Hold([]int64{mustTxns(t, l, "gic")[0].ID}); err != nil {
				t.Fatal(err)
			}
			return mustPairs(t, l)[0].ID
		}, `the mirrored row in wallet "Wallet gic" is in a saved export`},
		"already unpaired": {func(t *testing.T, l *Ledger) int64 {
			_, _, id := amountPair(t, l)
			if err := l.Unpair(id); err != nil {
				t.Fatal(err)
			}
			return id
		}, "already unpaired"},
	} {
		t.Run(name, func(t *testing.T) {
			l := pairLedger(t)
			id := c.setup(t, l)
			got, err := l.UnpairRefusal(id)
			if err != nil {
				t.Fatal(err)
			}
			if c.want == "" && got != "" || !strings.Contains(got, c.want) {
				t.Fatalf("UnpairRefusal = %q, want it to contain %q", got, c.want)
			}
			uerr := l.Unpair(id)
			if (got == "") != (uerr == nil) || got != "" && uerr.Error() != got {
				t.Errorf("Unpair error = %v, but UnpairRefusal = %q", uerr, got)
			}
		})
	}
	l := pairLedger(t)
	for _, id := range []int64{0, 42} {
		if got, err := l.UnpairRefusal(id); err == nil {
			t.Errorf("UnpairRefusal(%d) = %q, no error", id, got)
		}
	}
	// A zero id is refused before any query.
	if _, err := l.UnpairRefusal(0); err == nil || err.Error() != "pair id is zero" {
		t.Errorf("UnpairRefusal(0) error = %v, want \"pair id is zero\"", err)
	}
}
