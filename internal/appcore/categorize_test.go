package appcore

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"finex/internal/ledger"
	"finex/internal/statement"
)

// categorizeCore returns a core holding the January Wise CAD fixture.
func categorizeCore(t *testing.T) *Core {
	t.Helper()
	c, _ := newTestCore(t)
	addTestAccount(t, c, ledger.Account{ID: "wise-jan", Institution: "Wise", Kind: statement.Multicurrency,
		Formats: []string{"wise-balance-csv"}, Currency: "CAD", Wallet: "Wise Jan", Match: "11111111"})
	ingestFixture(t, c, filepath.Join("..", "parsers", "wise", "testdata", "statement_11111111_CAD_2024-01-01_2024-01-31.csv"))
	return c
}

// onlyMatch returns the one row whose description contains text.
func onlyMatch(t *testing.T, c *Core, text string) MatchView {
	t.Helper()
	ms, err := c.Search(text, "contains")
	if err != nil || len(ms) != 1 {
		t.Fatalf("Search(%q) = %d rows, err %v; want one", text, len(ms), err)
	}
	return ms[0]
}

func TestCoreSearchFormatsAmounts(t *testing.T) {
	c := categorizeCore(t)
	if m := onlyMatch(t, c, "Sample Cafe"); m.Amount != "-12.34" || m.Date != "2024-01-05" || m.Wallet != "Wise Jan" {
		t.Errorf("card row = %+v, want amount -12.34, date 2024-01-05, wallet Wise Jan", m)
	}
	if m := onlyMatch(t, c, "Sample Payer"); m.Amount != "100.00" {
		t.Errorf("transfer amount = %q, want 100.00", m.Amount)
	}
}

func TestCoreListsAreNeverNil(t *testing.T) {
	c, _ := newTestCore(t)
	if got, err := c.Queue(); err != nil || got == nil {
		t.Errorf("Queue() on an empty ledger = %v, %v; want an empty slice", got, err)
	}
	if got, err := c.Rules(); err != nil || got == nil {
		t.Errorf("Rules() on an empty ledger = %v, %v; want an empty slice", got, err)
	}
	if got, err := c.Search("nothing like this", "contains"); err != nil || got == nil {
		t.Errorf("Search with no match = %v, %v; want an empty slice", got, err)
	}
}

func TestCoreApplyMessageWarnsExported(t *testing.T) {
	c := categorizeCore(t)
	for _, name := range []string{"Food", "Treats"} {
		if err := c.AddCategory(name); err != nil {
			t.Fatal(err)
		}
	}
	m := onlyMatch(t, c, "Sample Cafe")
	req := ApplyRequest{Text: "Sample Cafe", Mode: "contains", IDs: []int64{m.ID}, Category: "Food"}

	got, err := c.Apply(req)
	if err != nil {
		t.Fatal(err)
	}
	if got.Changed != 1 || got.Exported != 0 || strings.Contains(got.Message, "already in Spendee") {
		t.Errorf("unexported Apply = %+v, want one change and no warning", got)
	}

	if _, err := c.led.ConfirmBatch("wise-jan", []int64{m.ID}, nil, time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), c.cfg.Now()); err != nil {
		t.Fatal(err)
	}
	req.Category = "Treats"
	got, err = c.Apply(req)
	if err != nil {
		t.Fatal(err)
	}
	if got.Exported != 1 || !strings.Contains(got.Message, "already in Spendee") {
		t.Errorf("exported Apply = %+v, want Exported 1 and the Spendee warning", got)
	}
}

func TestCoreApplyKeepsChangeWhenPairingFails(t *testing.T) {
	c := categorizeCore(t)
	if err := c.AddCategory("Food"); err != nil {
		t.Fatal(err)
	}
	c.auto = failingAuto
	m := onlyMatch(t, c, "Sample Cafe")
	got, err := c.Apply(ApplyRequest{Text: "Sample Cafe", Mode: "contains", IDs: []int64{m.ID}, Category: "Food"})
	if err != nil {
		t.Fatalf("Apply returned %v; Wails would drop the view", err)
	}
	if got.Changed != 1 || !strings.HasPrefix(got.Warning, "The change is saved, but pairing couldn't finish: ") {
		t.Errorf("view = %+v, want one change and the pairing warning", got)
	}
	if onlyMatch(t, c, "Sample Cafe").Category != "Food" {
		t.Error("the category was not stored")
	}
}

func TestCoreApplyUnknownMode(t *testing.T) {
	c := categorizeCore(t)
	if err := c.AddCategory("Food"); err != nil {
		t.Fatal(err)
	}
	m := onlyMatch(t, c, "Sample Cafe")
	// categorize.Query.check covers each bad mode; one proves the error surfaces.
	if _, err := c.Apply(ApplyRequest{Text: "Sample Cafe", Mode: "regex", IDs: []int64{m.ID}, Category: "Food"}); err == nil {
		t.Error("Apply with an unknown mode: no error")
	}
	if _, err := c.Search("Sample Cafe", "regex"); err == nil {
		t.Error("Search with an unknown mode: no error")
	}
	if got := onlyMatch(t, c, "Sample Cafe"); got.Category != "" {
		t.Errorf("a refused Apply left category %q", got.Category)
	}
}

func TestCoreApplyRefusesCategoryNotInList(t *testing.T) {
	c := categorizeCore(t)
	m := onlyMatch(t, c, "Sample Cafe")
	if _, err := c.Apply(ApplyRequest{Text: "Sample Cafe", Mode: "contains", IDs: []int64{m.ID}, Category: "Invented"}); err == nil {
		t.Error("Apply with a category outside the list: no error")
	}
}

func TestCoreApplyRemembersRule(t *testing.T) {
	c := categorizeCore(t)
	if err := c.AddCategory("Food"); err != nil {
		t.Fatal(err)
	}
	m := onlyMatch(t, c, "Sample Cafe")
	got, err := c.Apply(ApplyRequest{Text: "Sample Cafe", Mode: "contains", IDs: []int64{m.ID}, Category: "Food", Labels: []string{"Cafe"}, Remember: true})
	if err != nil || !got.RuleSaved {
		t.Fatalf("Apply = %+v, %v; want RuleSaved", got, err)
	}
	rules, err := c.Rules()
	if err != nil || len(rules) != 1 || rules[0].Pattern != "Sample Cafe" || rules[0].Mode != "contains" ||
		rules[0].Category != "Food" || !slices.Equal(rules[0].Labels, []string{"Cafe"}) {
		t.Fatalf("Rules() = %+v, %v", rules, err)
	}
	if err := c.RemoveRule(rules[0].ID); err != nil {
		t.Fatal(err)
	}
	if rules, _ = c.Rules(); len(rules) != 0 {
		t.Errorf("Rules() after RemoveRule = %+v, want none", rules)
	}
	if err := c.RemoveRule(999); err == nil {
		t.Error("RemoveRule of a missing rule: no error")
	}
}

func TestAddCategory(t *testing.T) {
	c, _ := newTestCore(t)
	if err := c.AddCategory("  Severance "); err != nil {
		t.Fatal(err)
	}
	if got, _ := c.led.Categories(); !slices.Equal(got, []string{"Severance"}) {
		t.Errorf("Categories() = %q, want [Severance]", got)
	}
	for _, name := range []string{"Severance", " Severance ", "", "   "} {
		if err := c.AddCategory(name); err == nil {
			t.Errorf("AddCategory(%q): no error", name)
		}
	}
	if got, _ := c.led.Categories(); !slices.Equal(got, []string{"Severance"}) {
		t.Errorf("Categories() after refusals = %q, want [Severance]", got)
	}
}
