package categorize

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"finex/internal/ledger"
	"finex/internal/parsers/wise"
	"finex/internal/statement"
)

var now = time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)

const (
	janCSV = "statement_11111111_CAD_2024-01-01_2024-01-31.csv"
	febCSV = "statement_33333333_CAD_2024-02-01_2024-02-29.csv"
)

// setup opens a temp ledger with two Wise CAD accounts, each holding its
// fixture statement. The first account starts on start.
func setup(t *testing.T, start time.Time) *ledger.Ledger {
	t.Helper()
	led, err := ledger.Open(filepath.Join(t.TempDir(), "finex.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { led.Close() })
	reg := &statement.Registry{}
	reg.Add(wise.Parser())
	for _, a := range []ledger.Account{
		{ID: "wise-jan", Institution: "Wise", Kind: statement.Multicurrency, Formats: []string{"wise-balance-csv"},
			Currency: "CAD", Wallet: "Wise Jan", Match: "11111111", Start: start},
		{ID: "wise-feb", Institution: "Wise", Kind: statement.Multicurrency, Formats: []string{"wise-balance-csv"},
			Currency: "CAD", Wallet: "Wise Feb", Match: "33333333"},
	} {
		if err := led.AddAccount(reg, a); err != nil {
			t.Fatal(err)
		}
	}
	ingest(t, led, "wise-jan", janCSV)
	ingest(t, led, "wise-feb", febCSV)
	return led
}

// ingest stores the fixture file name for the account.
func ingest(t *testing.T, led *ledger.Ledger, accountID, name string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "parsers", "wise", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	sts, err := wise.Parser().Parse(statement.NewFile(name, data, nil))
	if err != nil {
		t.Fatal(err)
	}
	var recs []ledger.StatementRecord
	for _, st := range sts {
		recs = append(recs, ledger.StatementRecord{AccountID: accountID, IDMethod: "content", St: st})
	}
	sum := sha256.Sum256(data)
	if _, err := led.Ingest(ledger.FileRecord{SHA: hex.EncodeToString(sum[:]), Name: name, ParserID: "wise-balance-csv", IngestedAt: now}, recs); err != nil {
		t.Fatal(err)
	}
}

func setCategories(t *testing.T, led *ledger.Ledger, names ...string) {
	t.Helper()
	if err := led.SetCategories(names); err != nil {
		t.Fatal(err)
	}
}

// find returns the one stored row whose description contains text.
func find(t *testing.T, led *ledger.Ledger, text string) ledger.Txn {
	t.Helper()
	ms, err := Search(led, Query{Text: text, Mode: ledger.Contains})
	if err != nil || len(ms) != 1 {
		t.Fatalf("Search(%q) = %d rows, err %v; want exactly one", text, len(ms), err)
	}
	return ms[0].Txn
}

func ids(ms []Match) []int64 {
	var out []int64
	for _, m := range ms {
		out = append(out, m.Txn.ID)
	}
	return out
}

func descriptions(ms []Match) []string {
	var out []string
	for _, m := range ms {
		out = append(out, m.Txn.Description)
	}
	return out
}

func mustApply(t *testing.T, led *ledger.Ledger, q Query, rowIDs []int64, c Change, remember bool) Result {
	t.Helper()
	res, err := Apply(led, q, rowIDs, c, remember)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

var cafe = Query{Text: "sample cafe", Mode: ledger.Contains}

func TestSearchContainsAndExact(t *testing.T) {
	led := setup(t, time.Time{})
	ms, err := Search(led, cafe)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 3 {
		t.Fatalf("contains found %d rows, want 3: %v", len(ms), descriptions(ms))
	}
	want := []time.Time{
		time.Date(2024, 2, 20, 0, 0, 0, 0, time.UTC),
		time.Date(2024, 2, 10, 0, 0, 0, 0, time.UTC),
		time.Date(2024, 1, 5, 0, 0, 0, 0, time.UTC),
	}
	for i, m := range ms {
		if !m.Txn.Date.Equal(want[i]) {
			t.Errorf("row %d dated %v, want %v (newest first)", i, m.Txn.Date, want[i])
		}
	}
	if ms[0].Wallet != "Wise Feb" || ms[2].Wallet != "Wise Jan" || ms[0].Currency != "CAD" {
		t.Errorf("wallets %q %q, currency %q; want the account's", ms[0].Wallet, ms[2].Wallet, ms[0].Currency)
	}

	ms, err = Search(led, Query{Text: "  Refund from Sample Cafe ", Mode: ledger.Exact})
	if err != nil || len(ms) != 1 {
		t.Fatalf("exact refund: %d rows, err %v; want 1", len(ms), err)
	}
	ms, err = Search(led, Query{Text: "Sample Cafe", Mode: ledger.Exact})
	if err != nil || len(ms) != 0 {
		t.Fatalf("exact partial: %d rows, err %v; want none and no error", len(ms), err)
	}
}

func TestSearchBlankText(t *testing.T) {
	led := setup(t, time.Time{})
	for _, q := range []Query{
		{Text: "", Mode: ledger.Contains},
		{Text: "  ", Mode: ledger.Contains},
		{Text: "", Mode: ledger.Exact},
		{Text: "cafe", Mode: "regex"},
		{Text: "cafe"},
	} {
		if ms, err := Search(led, q); err == nil || ms != nil {
			t.Errorf("Search(%+v) = %d rows, err %v; want an error and no rows", q, len(ms), err)
		}
	}
}

func TestSearchListsCategorized(t *testing.T) {
	led := setup(t, time.Time{})
	x := find(t, led, "Refund from")
	if err := led.SetCategory([]int64{x.ID}, "Food", nil); err != nil {
		t.Fatal(err)
	}
	ms, err := Search(led, cafe)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 3 || ms[0].Txn.Category != "Food" {
		t.Errorf("got %d rows, first category %q; want 3 with the refund still listed as Food", len(ms), ms[0].Txn.Category)
	}
}

func TestQueueSkipsCategorizedAndExported(t *testing.T) {
	led := setup(t, time.Time{})
	all, err := Queue(led)
	if err != nil || len(all) != 7 {
		t.Fatalf("Queue = %d rows, err %v; want all 7", len(all), err)
	}
	if err := led.SetCategory([]int64{find(t, led, "Refund from").ID}, "Food", nil); err != nil {
		t.Fatal(err)
	}
	card2 := find(t, led, "12.34 CAD")
	if _, err := led.ConfirmBatch("wise-jan", []int64{card2.ID}, nil, time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), now); err != nil {
		t.Fatal(err)
	}
	q, err := Queue(led)
	if err != nil {
		t.Fatal(err)
	}
	if len(q) != 5 {
		t.Fatalf("Queue = %d rows, want 5: %v", len(q), descriptions(q))
	}
	for _, m := range q {
		if m.Txn.Category != "" || m.Txn.BatchID != 0 {
			t.Errorf("queue holds %q with category %q batch %d", m.Txn.Description, m.Txn.Category, m.Txn.BatchID)
		}
	}
}

func TestQueueIncludesRowsBeforeStart(t *testing.T) {
	led := setup(t, time.Date(2024, 1, 8, 0, 0, 0, 0, time.UTC))
	card2 := find(t, led, "12.34 CAD") // dated 2024-01-05, before Start
	q, err := Queue(led)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(ids(q), card2.ID) {
		t.Error("Queue omits a row dated before the account's Start")
	}
	ms, err := Search(led, Query{Text: "12.34 CAD", Mode: ledger.Contains})
	if err != nil || len(ms) != 1 {
		t.Errorf("Search found %d rows, err %v; want the row before Start", len(ms), err)
	}
}

func TestApplyRejectsIDsOutsideSearch(t *testing.T) {
	led := setup(t, time.Time{})
	setCategories(t, led, "Food")
	ms, _ := Search(led, cafe)
	other := find(t, led, "Sent money")
	_, err := Apply(led, cafe, append(ids(ms), other.ID), Change{Category: "Food"}, false)
	if err == nil {
		t.Fatal("Apply accepted an id outside the search")
	}
	after, _ := Search(led, cafe)
	for _, m := range after {
		if m.Txn.Category != "" {
			t.Errorf("%q changed to %q despite the refusal", m.Txn.Description, m.Txn.Category)
		}
	}
}

func TestApplyEmptySelection(t *testing.T) {
	led := setup(t, time.Time{})
	setCategories(t, led, "Groceries")
	ms, _ := Search(led, cafe)
	one := ids(ms)[:1]
	food := Change{Category: "Groceries"}
	for name, run := range map[string]func() error{
		"nil ids":          func() error { _, err := Apply(led, cafe, nil, food, false); return err },
		"repeated id":      func() error { _, err := Apply(led, cafe, []int64{one[0], one[0]}, food, false); return err },
		"empty change":     func() error { _, err := Apply(led, cafe, one, Change{Labels: []string{" ", ""}}, false); return err },
		"unknown category": func() error { _, err := Apply(led, cafe, one, Change{Category: "Grocieries"}, false); return err },
		"comma label":      func() error { _, err := Apply(led, cafe, one, Change{Labels: []string{"a,b"}}, false); return err },
		"blank query":      func() error { _, err := Apply(led, Query{Mode: ledger.Contains}, one, food, false); return err },
	} {
		if run() == nil {
			t.Errorf("%s: Apply returned no error", name)
		}
	}
	if x := find(t, led, "Refund from"); x.Category != "" {
		t.Errorf("a refused Apply changed a row to %q", x.Category)
	}
}

func TestApplyAddsLabelsKeepsOthers(t *testing.T) {
	led := setup(t, time.Time{})
	x := find(t, led, "Refund from")
	if err := led.SetCategory([]int64{x.ID}, "", []string{"Corner Roasters"}); err != nil {
		t.Fatal(err)
	}
	q := Query{Text: "Refund from", Mode: ledger.Contains}
	mustApply(t, led, q, []int64{x.ID}, Change{Labels: []string{"Acme", " ", "Acme"}}, false)
	got := find(t, led, "Refund from").Labels
	if want := []string{"Corner Roasters", "Acme"}; !reflect.DeepEqual(got, want) {
		t.Errorf("labels = %q, want %q", got, want)
	}
}

func TestApplyCountsExported(t *testing.T) {
	led := setup(t, time.Time{})
	setCategories(t, led, "Food")
	x := find(t, led, "12.34 CAD")
	if _, err := led.ConfirmBatch("wise-jan", []int64{x.ID}, nil, time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), now); err != nil {
		t.Fatal(err)
	}
	res := mustApply(t, led, cafe, []int64{x.ID}, Change{Category: "Food"}, false)
	if res.Changed != 1 || res.Exported != 1 {
		t.Errorf("Result = %+v, want Changed 1 and Exported 1", res)
	}
	if got := find(t, led, "12.34 CAD").Category; got != "Food" {
		t.Errorf("category = %q, want Food", got)
	}
}

func TestApplyRemember(t *testing.T) {
	led := setup(t, time.Time{})
	setCategories(t, led, "Food")
	ms, _ := Search(led, cafe)
	res := mustApply(t, led, cafe, ids(ms), Change{Category: "Food", Labels: []string{"Cafe"}}, true)
	if res.RuleID == 0 || res.Changed != 3 {
		t.Fatalf("Result = %+v, want a rule id and 3 changed", res)
	}
	rules, err := led.Rules()
	if err != nil || len(rules) != 1 {
		t.Fatalf("rules = %v, err %v", rules, err)
	}
	r := rules[0]
	if r.ID != res.RuleID || r.Mode != ledger.Contains || r.Pattern != "sample cafe" || r.Category != "Food" || !reflect.DeepEqual(r.Labels, []string{"Cafe"}) {
		t.Errorf("rule = %+v", r)
	}
	if res := mustApply(t, led, cafe, ids(ms)[:1], Change{Labels: []string{"x"}}, false); res.RuleID != 0 {
		t.Errorf("RuleID = %d without remember", res.RuleID)
	}
}

func TestApplyLabelsOnlyKeepsCategories(t *testing.T) {
	led := setup(t, time.Time{})
	setCategories(t, led, "Food")
	refund := find(t, led, "Refund from")
	if err := led.SetCategory([]int64{refund.ID}, "Food", nil); err != nil {
		t.Fatal(err)
	}
	ms, _ := Search(led, cafe)
	res := mustApply(t, led, cafe, ids(ms), Change{Labels: []string{"Cafe"}}, false)
	if res.Changed != 3 {
		t.Errorf("Changed = %d, want 3", res.Changed)
	}
	if got := find(t, led, "Refund from"); got.Category != "Food" || !slices.Equal(got.Labels, []string{"Cafe"}) {
		t.Errorf("categorized row = %q %q, want Food [Cafe]", got.Category, got.Labels)
	}
	if got := find(t, led, "12.34 CAD"); got.Category != "" || !slices.Equal(got.Labels, []string{"Cafe"}) {
		t.Errorf("uncategorized row = %q %q, want none [Cafe]", got.Category, got.Labels)
	}
}

func TestApplyRulesFirstMatchWins(t *testing.T) {
	led := setup(t, time.Time{})
	setCategories(t, led, "Food", "Eating out")
	for _, c := range []string{"Food", "Eating out"} {
		if _, err := led.AddRule(ledger.Rule{Mode: ledger.Contains, Pattern: "sample cafe", Category: c}); err != nil {
			t.Fatal(err)
		}
	}
	n, err := ApplyRules(led)
	if err != nil || n != 3 {
		t.Fatalf("ApplyRules = %d, %v; want 3", n, err)
	}
	if got := find(t, led, "12.34 CAD").Category; got != "Food" {
		t.Errorf("category = %q, want the older rule's Food", got)
	}
	if n, err := ApplyRules(led); err != nil || n != 0 {
		t.Errorf("second run = %d, %v; want 0", n, err)
	}
}

func TestApplyRulesLabelsRuleFirst(t *testing.T) {
	led := setup(t, time.Time{})
	setCategories(t, led, "Salary")
	for _, r := range []ledger.Rule{
		{Mode: ledger.Contains, Pattern: "received money", Labels: []string{"Acme"}},
		{Mode: ledger.Contains, Pattern: "received money", Category: "Salary"},
	} {
		if _, err := led.AddRule(r); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := ApplyRules(led); err != nil || n != 2 {
		t.Fatalf("ApplyRules = %d, %v; want 2", n, err)
	}
	ms, _ := Search(led, Query{Text: "Received money", Mode: ledger.Contains})
	if len(ms) != 2 {
		t.Fatalf("found %d received-money rows, want 2", len(ms))
	}
	for _, m := range ms {
		if m.Txn.Category != "Salary" || !slices.Equal(m.Txn.Labels, []string{"Acme"}) {
			t.Errorf("%q = %q %q, want Salary [Acme]", m.Txn.Description, m.Txn.Category, m.Txn.Labels)
		}
	}
}

func TestApplyRulesStaleCategory(t *testing.T) {
	led := setup(t, time.Time{})
	setCategories(t, led, "Food")
	if _, err := led.AddRule(ledger.Rule{Mode: ledger.Contains, Pattern: "sample cafe", Category: "Food", Labels: []string{"Cafe"}}); err != nil {
		t.Fatal(err)
	}
	setCategories(t, led, "Other")
	n, err := ApplyRules(led)
	if err != nil || n != 3 {
		t.Fatalf("ApplyRules = %d, %v; want 3", n, err)
	}
	got := find(t, led, "12.34 CAD")
	if got.Category != "" || !slices.Equal(got.Labels, []string{"Cafe"}) {
		t.Errorf("row = %q %q, want uncategorized [Cafe]", got.Category, got.Labels)
	}
	if n, _ := ApplyRules(led); n != 0 {
		t.Errorf("second run = %d, want 0: the labels are already there", n)
	}
}

func TestMatches(t *testing.T) {
	for _, c := range []struct {
		mode          ledger.MatchMode
		pattern, desc string
		want          bool
	}{
		{ledger.Contains, "CAFE", "Sample cafe visit", true},
		{ledger.Exact, "sample cafe", " Sample Cafe ", true},
		{ledger.Exact, "cafe", "Sample Cafe", false},
		{ledger.Contains, "", "anything", false},
		{ledger.Exact, " ", "", false},
		{"regex", "a", "a", false},
	} {
		if got := matches(c.mode, c.pattern, c.desc); got != c.want {
			t.Errorf("matches(%q, %q, %q) = %v, want %v", c.mode, c.pattern, c.desc, got, c.want)
		}
	}
}
