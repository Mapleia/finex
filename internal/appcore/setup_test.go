package appcore

import (
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"finex/internal/ledger"
	"finex/internal/ledger/ledgertest"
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
	if err := c.RemoveAccount(a.ID); err == nil {
		t.Fatal("an exported account was removed")
	}
	if got, _ := c.Accounts(); len(got) != 1 || !got[0].Exported || got[0].Statements == 0 {
		t.Errorf("Accounts() = %+v, want the exported account still listed", got)
	}
	if err := c.RemoveAccount(""); err == nil {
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
	if err := c.RemoveAccount(a.ID); err != nil {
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

// catPair returns a core listing Food and Transfer with an out in "a" and its
// opposite in "b", both Food, so neither can pair yet.
func catPair(t *testing.T) *Core {
	t.Helper()
	c := xferCore(t)
	if err := c.led.AddCategories("Food", ledger.TransferCategory); err != nil {
		t.Fatal(err)
	}
	xferAdd(t, c, xrow{"a", "2024-05-01", -30000, "SAMPLE OUT"}, xrow{"b", "2024-05-02", 30000, "SAMPLE IN"})
	ledgertest.SetCategory(t, c.led, xferID(t, c, "SAMPLE OUT"), "Food")
	ledgertest.SetCategory(t, c.led, xferID(t, c, "SAMPLE IN"), "Food")
	if n := xferAuto(t, c); n != 0 {
		t.Fatalf("categorized rows paired: %d", n)
	}
	return c
}

// TestSaveCategoriesRemovePairs: removing Food frees the pair's rows, so the
// same save pairs them, and a rule takes the shop row; the message counts
// where the rows ended up.
func TestSaveCategoriesRemovePairs(t *testing.T) {
	c := catPair(t)
	xferRule(t, c, "SAMPLE SHOP", "Rent")
	xferAdd(t, c, xrow{"c", "2024-06-01", -1234, "SAMPLE SHOP"})
	ledgertest.SetCategory(t, c.led, xferID(t, c, "SAMPLE SHOP"), "Food")
	msg, err := c.SaveCategories([]CategoryEdit{{Was: ledger.TransferCategory, Name: ledger.TransferCategory}, {Was: "Rent", Name: "Rent"}})
	if want := "Saved 2 categories. Food removed: 1 row moved to another rule, 2 rows paired as transfers."; err != nil || msg != want {
		t.Fatalf("SaveCategories = %q, %v; want %q", msg, err, want)
	}
	if ps := xferTransfers(t, c).Pairs; len(ps) != 1 {
		t.Errorf("Pairs = %+v, want the two rows paired", ps)
	}
}

func TestSaveCategoriesRollsBackWhenPairingFails(t *testing.T) {
	c := catPair(t)
	state := func() any {
		cats, err := c.led.Categories()
		if err != nil {
			t.Fatal(err)
		}
		return []any{cats, ledgertest.Txns(t, c.led, "a")}
	}
	wantRolledBack(t, c, state, func() error {
		_, err := c.SaveCategories([]CategoryEdit{{Was: ledger.TransferCategory, Name: ledger.TransferCategory}})
		return err
	})
}

func TestCategoriesSavedText(t *testing.T) {
	tests := []struct {
		removed []removedCategory
		want    string
	}{
		{nil, "Saved 0 categories."},
		{[]removedCategory{{name: "Unused"}}, "Saved 0 categories."},
		{[]removedCategory{{name: "Dining", uncategorized: 1, rules: 1}}, "Saved 0 categories. Dining removed: 1 row uncategorized, 1 rule deleted."},
		{[]removedCategory{{name: "Dining", uncategorized: 40, ruled: 2, rules: 3}, {name: "Gifts", rules: 3}},
			"Saved 0 categories. Dining removed: 40 rows uncategorized, 2 rows moved to another rule, 3 rules deleted. Gifts removed: 3 rules deleted."},
	}
	for _, tt := range tests {
		if got := categoriesSavedText(0, tt.removed); got != tt.want {
			t.Errorf("categoriesSavedText(%+v) = %q, want %q", tt.removed, got, tt.want)
		}
	}
	if got := categoriesSavedText(1, nil); got != "Saved 1 category." {
		t.Errorf("one category: %q", got)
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

// TestAccountDraftThenSaveMatches drafts a wallet from a waiting statement,
// saves it, and checks the file now has that account without a second drop.
func TestAccountDraftThenSaveMatches(t *testing.T) {
	c, _ := newTestCore(t)
	v := c.AddFiles(writePDFs(t, 1))[0]
	if v.Status != "needs-account" {
		t.Fatalf("status %q, want needs-account", v.Status)
	}
	got, err := c.AccountDraft(v.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := AccountForm{Institution: "RBC", Kind: statement.Credit, Formats: []string{"rbc-visa-pdf"},
		Currency: "CAD", Wallet: "RBC credit", Match: v.Statements[0].Account}
	if !reflect.DeepEqual(got, want) || want.Match == "" {
		t.Fatalf("draft = %+v, want %+v", got, want)
	}
	saved, err := c.SaveAccount(got)
	if err != nil {
		t.Fatal(err)
	}
	files := pendingBySHA(c, v.SHA)
	if len(files) != 1 {
		t.Fatalf("PendingFiles has %d entries for the file, want 1", len(files))
	}
	s := files[0].Statements[0]
	if s.AccountID != saved.ID || files[0].Status == "needs-account" || len(s.Candidates) != 1 {
		t.Errorf("after save: status %s, statement %+v; want %q matched", files[0].Status, s, saved.ID)
	}
}

func TestAccountDraftRefuses(t *testing.T) {
	c, _ := newTestCore(t)
	paths := writePDFs(t, 2)
	waiting := c.AddFiles(paths[:1])[0]
	addTestAccount(t, c, rbcAccount)
	matched := c.AddFiles(paths[1:])[0]
	if s := matched.Statements[0]; s.AccountID != "rbc-visa" {
		t.Fatalf("setup: statement %+v, want matched to rbc-visa", s)
	}
	// A file whose view stopped at an error has fewer statements than its preview.
	c.mu.Lock()
	_, e := c.entryByID(waiting.ID)
	c.files = append(c.files, &fileEntry{view: FileView{ID: "errored", Status: "error"}, preview: e.preview})
	c.mu.Unlock()
	for _, tc := range []struct {
		name  string
		id    string
		index int
	}{
		{"unknown file", "f99", 0},
		{"blank ID", "", 0},
		{"index below range", waiting.ID, -1},
		{"index above range", waiting.ID, 1},
		{"already matched", matched.ID, 0},
		{"error status, no statements in the view", "errored", 0},
	} {
		if _, err := c.AccountDraft(tc.id, tc.index); err == nil {
			t.Errorf("%s: no error", tc.name)
		}
	}
	// A statement with candidates to pick from needs no new wallet.
	other := rbcAccount
	other.ID, other.Wallet, other.Match = "rbc-visa-2", "RBC Visa 2", ""
	if err := c.led.RemoveAccount("rbc-visa"); err != nil {
		t.Fatal(err)
	}
	addTestAccount(t, c, other)
	if s := c.PendingFiles()[0].Statements[0]; len(s.Candidates) != 1 || s.AccountID != "" {
		t.Fatalf("setup: statement %+v, want one candidate and no account", s)
	}
	if _, err := c.AccountDraft(waiting.ID, 0); err == nil {
		t.Error("statement with candidates: no error")
	}
}

// TestClearedPickSurvivesRematch: an account the user cleared stays cleared
// when the list is revised, also after a restart.
func TestClearedPickSurvivesRematch(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, rbcAccount)
	v := c.AddFiles(writePDFs(t, 1))[0]
	if v.Statements[0].AccountID != rbcAccount.ID {
		t.Fatalf("setup: statement %+v, want matched to %s", v.Statements[0], rbcAccount.ID)
	}
	if _, err := c.EditFile(v.SHA, []StatementEdit{{Index: 0}}); err != nil {
		t.Fatal(err)
	}
	if s := pendingBySHA(c, v.SHA)[0].Statements[0]; s.AccountID != "" {
		t.Errorf("after revise: AccountID %q, want the cleared pick kept", s.AccountID)
	}
	c = restart(t, c)
	if s := pendingBySHA(c, v.SHA)[0].Statements[0]; s.AccountID != "" {
		t.Errorf("after restart: AccountID %q, want the cleared pick kept", s.AccountID)
	}
}
