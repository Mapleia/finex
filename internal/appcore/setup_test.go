package appcore

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"finex/internal/statement"
)

var wiseFile = filepath.Join("..", "parsers", "wise", "testdata", "statement_11111111_CAD_2024-01-01_2024-01-31.csv")

func wiseForm() AccountForm {
	return AccountForm{Institution: "Wise", Kind: statement.Multicurrency, Formats: []string{"wise-balance-csv"},
		Currency: "CAD", Wallet: "Wise CAD", Match: "11111111"}
}

// exportOne marks the account's first stored row as exported.
func exportOne(t *testing.T, c *Core, id string) {
	t.Helper()
	txns, err := c.led.Txns(id)
	if err != nil || len(txns) == 0 {
		t.Fatalf("Txns(%q) = %d rows, %v", id, len(txns), err)
	}
	if _, err := c.led.ConfirmBatch(id, []int64{txns[0].ID}, nil, time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), c.cfg.Now()); err != nil {
		t.Fatal(err)
	}
}

func TestSetupOptionsFromRegistry(t *testing.T) {
	c, _ := newTestCore(t)
	o := c.SetupOptions()
	seen := map[string]bool{}
	for _, in := range o.Institutions {
		if seen[in.Name] {
			t.Errorf("institution %q listed twice", in.Name)
		}
		seen[in.Name] = true
	}
	if !seen["Wise"] || !seen["RBC"] {
		t.Fatalf("institutions = %v, want Wise and RBC", seen)
	}
	var found bool
	for _, in := range o.Institutions {
		for _, k := range in.Kinds {
			if in.Name == "Wise" && k.Kind == statement.Multicurrency {
				found = slices.Contains(k.Formats, FormatChoice{ParserID: "wise-balance-csv", Format: "CSV"})
			}
		}
	}
	if !found {
		t.Error("Wise has no multicurrency kind with wise-balance-csv")
	}
	if !slices.Contains(o.Currencies, "CAD") {
		t.Errorf("Currencies = %v, want CAD in it", o.Currencies)
	}
}

func TestSaveAccountSlug(t *testing.T) {
	c, _ := newTestCore(t)
	f := wiseForm()
	f.Wallet = "RBC Visa"
	a, err := c.SaveAccount(f)
	if err != nil || a.ID != "rbc-visa" {
		t.Fatalf("SaveAccount = %q, %v; want rbc-visa", a.ID, err)
	}
	f.Wallet, f.Match = "RBC  Visa!", "22222222"
	if a, err = c.SaveAccount(f); err != nil || a.ID != "rbc-visa-2" {
		t.Fatalf("second SaveAccount = %q, %v; want rbc-visa-2", a.ID, err)
	}
	f.Wallet = "!!!"
	if _, err = c.SaveAccount(f); err == nil {
		t.Error("a wallet with no letters or digits was accepted")
	}
	if got, _ := c.Accounts(); len(got) != 2 {
		t.Errorf("Accounts() has %d, want 2", len(got))
	}
}

func TestSaveAccountEdit(t *testing.T) {
	c, _ := newTestCore(t)
	a, err := c.SaveAccount(wiseForm())
	if err != nil {
		t.Fatal(err)
	}
	f := a.AccountForm
	f.Match = "22222222"
	got, err := c.SaveAccount(f)
	if err != nil || got.ID != a.ID || got.Match != "22222222" {
		t.Fatalf("edit = %+v, %v; want same ID, new Match", got, err)
	}
	if all, _ := c.Accounts(); len(all) != 1 || all[0].Match != "22222222" {
		t.Errorf("Accounts() = %+v, want one account with the new Match", all)
	}
	f.ID = "no-such-account"
	if _, err := c.SaveAccount(f); err == nil {
		t.Error("editing an unknown ID was accepted")
	}
}

func TestSaveAccountEditExported(t *testing.T) {
	c, _ := newTestCore(t)
	a, err := c.SaveAccount(wiseForm())
	if err != nil {
		t.Fatal(err)
	}
	ingestFixture(t, c, wiseFile)
	exportOne(t, c, a.ID)

	f := a.AccountForm
	f.Currency = "USD"
	if _, err := c.SaveAccount(f); err == nil || !strings.Contains(err.Error(), "Currency can't change") || !strings.HasSuffix(err.Error(), ".") {
		t.Errorf("Currency edit on an exported account = %v, want the ledger's sentence", err)
	}
	f = a.AccountForm
	f.Start = "2023-06-01"
	got, err := c.SaveAccount(f)
	if err != nil || got.Start != "2023-06-01" || !got.Exported {
		t.Errorf("Start edit on an exported account = %+v, %v", got, err)
	}
}

func TestSaveAccountBadStart(t *testing.T) {
	c, _ := newTestCore(t)
	f := wiseForm()
	f.Start = "2021-13-01"
	if _, err := c.SaveAccount(f); err == nil {
		t.Fatal("a bad Start was accepted")
	}
	if got, _ := c.Accounts(); len(got) != 0 {
		t.Errorf("Accounts() = %d, want none stored", len(got))
	}
}

func TestSaveAccountWrongInstitution(t *testing.T) {
	c, _ := newTestCore(t)
	f := wiseForm()
	f.Institution = "RBC"
	if _, err := c.SaveAccount(f); err == nil {
		t.Error("RBC with a Wise format was accepted")
	}
}

func TestRemoveAccountExported(t *testing.T) {
	c, _ := newTestCore(t)
	a, _ := c.SaveAccount(wiseForm())
	ingestFixture(t, c, wiseFile)
	exportOne(t, c, a.ID)
	if _, err := c.RemoveAccount(a.ID); err == nil {
		t.Fatal("an exported account was removed")
	}
	if got, _ := c.Accounts(); len(got) != 1 || !got[0].Exported || got[0].Statements == 0 {
		t.Errorf("Accounts() = %+v, want the exported account still listed", got)
	}
	if _, err := c.RemoveAccount(""); err == nil {
		t.Error("an empty ID was accepted")
	}
}

func TestRemoveAccountUnexportedDeletesRows(t *testing.T) {
	c, _ := newTestCore(t)
	a, _ := c.SaveAccount(wiseForm())
	ingestFixture(t, c, wiseFile)
	if got, _ := c.Accounts(); got[0].Statements != 1 {
		t.Fatalf("Statements = %d, want 1", got[0].Statements)
	}
	if _, err := c.RemoveAccount(a.ID); err != nil {
		t.Fatal(err)
	}
	got, err := c.Accounts()
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("Accounts() = %v, %v; want an empty, non-nil list", got, err)
	}
	if _, err = c.SaveAccount(wiseForm()); err != nil {
		t.Fatal(err)
	}
	if got, _ := c.Accounts(); got[0].Statements != 0 {
		t.Errorf("re-added account has %d statements, want 0", got[0].Statements)
	}
}

func TestCategoriesStartEmpty(t *testing.T) {
	c, _ := newTestCore(t)
	got, err := c.Categories()
	if err != nil || got == nil || len(got) != 0 {
		t.Errorf("Categories() = %v, %v; want an empty, non-nil list", got, err)
	}
}

func TestSaveCategoriesTrimsAndDedupes(t *testing.T) {
	c, _ := newTestCore(t)
	if err := c.SaveCategories([]string{" Food ", "", "Food", "Salary"}); err != nil {
		t.Fatal(err)
	}
	got, _ := c.Categories()
	if want := []string{"Food", "Salary"}; !slices.Equal(got, want) {
		t.Errorf("Categories() = %q, want %q", got, want)
	}
	if err := c.SaveCategories([]string{}); err != nil {
		t.Fatal(err)
	}
	if got, _ := c.Categories(); len(got) != 0 {
		t.Errorf("Categories() = %q after saving none", got)
	}
}

// TestSetupOptionsKindsNotNil checks that an institution whose parser lists
// no kinds still sends Kinds as [], not null.
func TestSetupOptionsKindsNotNil(t *testing.T) {
	c, _ := newTestCore(t)
	c.reg.Add(statement.Parser{ID: "bare-csv", Institution: "Bare", Format: "CSV"})
	for _, in := range c.SetupOptions().Institutions {
		if in.Name == "Bare" {
			if len(in.Kinds) != 0 || in.Kinds == nil {
				t.Errorf("Kinds = %#v, want empty and non-nil", in.Kinds)
			}
			return
		}
	}
	t.Fatal("Bare institution missing from SetupOptions")
}

// TestAccountViewCurrencyLock: the view carries the ledger's reason the
// currency can't change, "" when it can.
func TestAccountViewCurrencyLock(t *testing.T) {
	c, _ := newTestCore(t)
	a, err := c.SaveAccount(wiseForm())
	if err != nil || a.CurrencyLock != "" {
		t.Fatalf("new account = %+v, %v; want no lock", a, err)
	}
	ingestFixture(t, c, wiseFile)
	exportOne(t, c, a.ID)
	got, _ := c.Accounts()
	f := a.AccountForm
	f.Currency = "USD"
	_, err = c.SaveAccount(f)
	if err == nil || got[0].CurrencyLock != err.Error() {
		t.Errorf("CurrencyLock = %q, want SaveAccount's refusal %v", got[0].CurrencyLock, err)
	}
}
