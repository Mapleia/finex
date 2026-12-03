package ledger

import (
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"finex/internal/statement"
)

// stubRegistry has one parser, "stub-pdf", that handles credit accounts.
func stubRegistry() *statement.Registry {
	reg := &statement.Registry{}
	reg.Add(statement.Parser{ID: "stub-pdf", Institution: "Stub", Format: "PDF", Kinds: []statement.Kind{statement.Credit}})
	return reg
}

func validAccount() Account {
	return Account{
		ID:          "stub-visa",
		Institution: "Stub",
		Kind:        statement.Credit,
		Formats:     []string{"stub-pdf"},
		Currency:    "CAD",
		Wallet:      "Stub Visa",
		Match:       "4321",
		Start:       time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC),
	}
}

func openTemp(t *testing.T) *Ledger {
	t.Helper()
	l, err := Open(filepath.Join(t.TempDir(), "finex.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}

func TestAddAccountValidation(t *testing.T) {
	reg := stubRegistry()
	tests := []struct {
		name    string
		change  func(*Account)
		wantErr string // substring naming the field; "" means the account is valid
	}{
		{"valid", func(a *Account) {}, ""},
		{"empty ID", func(a *Account) { a.ID = "" }, "ID"},
		{"empty wallet", func(a *Account) { a.Wallet = "" }, "Wallet"},
		{"unknown currency", func(a *Account) { a.Currency = "XXX" }, "Currency"},
		{"no formats", func(a *Account) { a.Formats = nil }, "Formats"},
		{"unknown format", func(a *Account) { a.Formats = []string{"nope"} }, "unknown parser"},
		{"format lacks kind", func(a *Account) { a.Kind = statement.Chequing }, "does not handle"},
		{"no start date", func(a *Account) { a.Start = time.Time{} }, ""},
		// Regression: the parser Kinds check already refuses an unknown kind.
		{"unknown kind (regression)", func(a *Account) { a.Kind = "cheque" }, "Kind"},
		{"format listed twice", func(a *Account) { a.Formats = []string{"stub-pdf", "stub-pdf"} }, "Formats"},
		{"format of another institution", func(a *Account) { a.Institution = "Other" }, "Institution"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := openTemp(t)
			a := validAccount()
			tt.change(&a)
			err := l.AddAccount(reg, a)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("AddAccount error = %v, want one naming %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got, ok, err := l.Account(a.ID)
			if err != nil || !ok {
				t.Fatalf("Account(%q) = %v, %v", a.ID, ok, err)
			}
			if !reflect.DeepEqual(got, a) {
				t.Errorf("round trip:\n got  %+v\n want %+v", got, a)
			}
		})
	}
}

func TestAddAccountDuplicateID(t *testing.T) {
	l := openTemp(t)
	reg := stubRegistry()
	if err := l.AddAccount(reg, validAccount()); err != nil {
		t.Fatal(err)
	}
	err := l.AddAccount(reg, validAccount())
	if err == nil || !strings.Contains(err.Error(), "ID") {
		t.Fatalf("duplicate AddAccount error = %v, want one naming ID", err)
	}
}

func TestAccountTextIsTrimmed(t *testing.T) {
	l := openTemp(t)
	reg := stubRegistry()
	a := validAccount()
	a.ID, a.Wallet, a.Institution, a.Match = " stub-visa ", "Stub Visa ", " Stub", "4321 "
	if err := l.AddAccount(reg, a); err != nil {
		t.Fatal(err)
	}
	got, ok, _ := l.Account("stub-visa")
	if !ok || got.Wallet != "Stub Visa" || got.Institution != "Stub" || got.Match != "4321" {
		t.Fatalf("stored account = %+v, found=%v", got, ok)
	}
	if err := l.AddAccount(reg, validAccount()); err == nil || !strings.Contains(err.Error(), "ID") {
		t.Errorf("AddAccount of the trimmed duplicate error = %v, want one naming ID", err)
	}
	a.Wallet = "Renamed "
	if err := l.UpdateAccount(reg, a); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := l.Account("stub-visa"); got.Wallet != "Renamed" {
		t.Errorf("wallet after update = %q", got.Wallet)
	}
}

func TestUpdateAccount(t *testing.T) {
	l := openTemp(t)
	reg := stubRegistry()
	a := validAccount()
	if err := l.UpdateAccount(reg, a); err == nil {
		t.Fatal("UpdateAccount of a missing account succeeded")
	}
	if err := l.AddAccount(reg, a); err != nil {
		t.Fatal(err)
	}
	a.Wallet = "Renamed"
	a.Start = time.Time{}
	if err := l.UpdateAccount(reg, a); err != nil {
		t.Fatal(err)
	}
	got, _, _ := l.Account(a.ID)
	if !reflect.DeepEqual(got, a) {
		t.Errorf("after update:\n got  %+v\n want %+v", got, a)
	}
	a.Wallet = ""
	if err := l.UpdateAccount(reg, a); err == nil || !strings.Contains(err.Error(), "Wallet") {
		t.Errorf("update with empty wallet error = %v", err)
	}
}

func TestAccountsOrderedByID(t *testing.T) {
	l := openTemp(t)
	reg := stubRegistry()
	for _, id := range []string{"b", "a", "c"} {
		a := validAccount()
		a.ID, a.Match = id, ""
		if err := l.AddAccount(reg, a); err != nil {
			t.Fatal(err)
		}
	}
	got, err := l.Accounts()
	if err != nil || len(got) != 3 || got[0].ID != "a" || got[2].ID != "c" {
		t.Fatalf("Accounts = %v, %v", got, err)
	}
	if _, ok, _ := l.Account("missing"); ok {
		t.Error("Account found a missing ID")
	}
}

func TestAddCategories(t *testing.T) {
	l := openTemp(t)
	if err := l.AddCategories(" Groceries", "Groceries", "", "Salary"); err != nil {
		t.Fatal(err)
	}
	if err := l.AddCategories("Rent", "Salary"); err != nil {
		t.Fatal(err)
	}
	if got, want := mustCategories(t, l), []string{"Groceries", "Salary", "Rent"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Categories = %q, want %q", got, want)
	}
}

// catRows are the rows catLedger stores, by what they test.
type catRows struct{ food, exported, held, rent int64 }

// catLedger lists Food, Rent and Transfer. Food has a labelled unexported
// row, an exported row, a held row and a rule; Rent has a row and a rule.
func catLedger(t *testing.T) (*Ledger, catRows) {
	t.Helper()
	l := pairLedger(t)
	if err := l.AddCategories("Food", "Rent", TransferCategory); err != nil {
		t.Fatal(err)
	}
	r := catRows{
		food:     addRow(t, l, "chq", day(2024, 6, 2), -1000, "SAMPLE CAFE", ""),
		exported: addRow(t, l, "visa", day(2024, 6, 1), -2000, "SAMPLE DINER", ""),
		held:     addRow(t, l, "chq", day(2024, 6, 3), -3000, "SAMPLE BAKERY", ""),
		rent:     addRow(t, l, "chq", day(2024, 6, 4), -4000, "SAMPLE LANDLORD", ""),
	}
	if err := l.SetCategory([]int64{r.food, r.exported, r.held}, "Food", []string{"Trip"}); err != nil {
		t.Fatal(err)
	}
	setCat(t, l, r.rent, "Rent")
	export(t, l, r.exported)
	if err := l.Hold([]int64{r.held}); err != nil {
		t.Fatal(err)
	}
	for _, rule := range []Rule{{Mode: Contains, Pattern: "CAFE", Category: "Food"}, {Mode: Contains, Pattern: "LANDLORD", Category: "Rent"}} {
		if _, err := l.AddRule(rule); err != nil {
			t.Fatal(err)
		}
	}
	return l, r
}

// ruleCategories lists each rule's category in priority order: LANDLORD before CAFE.
func ruleCategories(t *testing.T, l *Ledger) []string {
	t.Helper()
	rules, err := l.Rules()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range rules {
		out = append(out, r.Category)
	}
	return out
}

// rowCategories lists the category of each id, in order.
func rowCategories(t *testing.T, l *Ledger, ids ...int64) []string {
	t.Helper()
	var out []string
	for _, id := range ids {
		out = append(out, row(t, l, id).Category)
	}
	return out
}

func TestEditCategoriesRenameKeepsExportedRows(t *testing.T) {
	l, r := catLedger(t)
	removed, err := l.EditCategories([]CategoryEdit{{"Food", " Dining "}, {"Rent", "Rent"}, {TransferCategory, TransferCategory}, {"", "Gifts"}})
	if err != nil || len(removed) != 0 {
		t.Fatalf("EditCategories = %v, %v", removed, err)
	}
	if got, want := mustCategories(t, l), []string{"Dining", "Rent", TransferCategory, "Gifts"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Categories = %q, want %q", got, want)
	}
	if got, want := rowCategories(t, l, r.food, r.exported, r.held, r.rent), []string{"Dining", "Food", "Food", "Rent"}; !reflect.DeepEqual(got, want) {
		t.Errorf("row categories = %q, want %q", got, want)
	}
	if got, want := ruleCategories(t, l), []string{"Rent", "Dining"}; !reflect.DeepEqual(got, want) {
		t.Errorf("rule categories = %q, want %q", got, want)
	}
}

func TestEditCategoriesSwap(t *testing.T) {
	l, r := catLedger(t)
	if _, err := l.EditCategories([]CategoryEdit{{"Rent", "Food"}, {"Food", "Rent"}, {TransferCategory, TransferCategory}}); err != nil {
		t.Fatal(err)
	}
	if got, want := mustCategories(t, l), []string{"Food", "Rent", TransferCategory}; !reflect.DeepEqual(got, want) {
		t.Errorf("Categories = %q, want %q", got, want)
	}
	if got, want := rowCategories(t, l, r.food, r.rent), []string{"Rent", "Food"}; !reflect.DeepEqual(got, want) {
		t.Errorf("row categories = %q, want %q", got, want)
	}
	if got, want := ruleCategories(t, l), []string{"Food", "Rent"}; !reflect.DeepEqual(got, want) {
		t.Errorf("rule categories = %q, want %q", got, want)
	}
}

func TestEditCategoriesRemove(t *testing.T) {
	l, r := catLedger(t)
	if err := l.AddCategories("Unused"); err != nil {
		t.Fatal(err)
	}
	// The food row as the CAFE rule (id 1) would set it.
	if err := l.SetCategoryEach([]CategoryChange{{ID: r.food, Category: "Food", Labels: []string{"Trip"}, RuleID: 1}}); err != nil {
		t.Fatal(err)
	}
	removed, err := l.EditCategories([]CategoryEdit{{"Rent", "Rent"}, {TransferCategory, TransferCategory}})
	if err != nil {
		t.Fatal(err)
	}
	if want := []RemovedCategory{{Name: "Food", IDs: []int64{r.food}, Rules: 1}, {Name: "Unused"}}; !reflect.DeepEqual(removed, want) {
		t.Errorf("removed = %+v, want %+v", removed, want)
	}
	if got, want := rowCategories(t, l, r.food, r.exported, r.held), []string{"", "Food", "Food"}; !reflect.DeepEqual(got, want) {
		t.Errorf("row categories = %q, want %q", got, want)
	}
	if got := row(t, l, r.food); !reflect.DeepEqual(got.Labels, []string{"Trip"}) || got.RuleID != 0 {
		t.Errorf("labels = %q, rule %d; want [Trip] and no rule", got.Labels, got.RuleID)
	}
	if got, want := ruleCategories(t, l), []string{"Rent"}; !reflect.DeepEqual(got, want) {
		t.Errorf("rule categories = %q, want %q", got, want)
	}
}

func TestEditCategoriesRefuses(t *testing.T) {
	keep := []CategoryEdit{{"Food", "Food"}, {"Rent", "Rent"}, {TransferCategory, TransferCategory}}
	with := func(es ...CategoryEdit) []CategoryEdit { return append(slices.Clone(keep), es...) }
	tests := map[string]struct {
		edits []CategoryEdit
		want  string
	}{
		"unknown Was":           {with(CategoryEdit{"Gifts", "Presents"}), `"Gifts" is not a category`},
		"Was listed twice":      {with(CategoryEdit{"Food", "Dining"}), `"Food" is listed twice`},
		"blank Name":            {[]CategoryEdit{{"Food", " "}, {"Rent", "Rent"}, {TransferCategory, TransferCategory}}, "can't be blank"},
		"two entries, one Name": {with(CategoryEdit{"", "Food"}), `two categories are named "Food"`},
		"rename onto a kept name": {[]CategoryEdit{{"Food", "Rent"}, {TransferCategory, TransferCategory}},
			`"Rent" is already a category`},
		"rename Transfer":      {[]CategoryEdit{{"Food", "Food"}, {"Rent", "Rent"}, {TransferCategory, "Transfers"}}, "Transfer is built in"},
		"remove Transfer":      {[]CategoryEdit{{"Food", "Food"}, {"Rent", "Rent"}}, "Transfer is built in"},
		"rename onto Transfer": {[]CategoryEdit{{"Food", TransferCategory}, {"Rent", "Rent"}}, "Transfer is built in"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			l, r := catLedger(t)
			_, err := l.EditCategories(tt.edits)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
			if got, want := mustCategories(t, l), []string{"Food", "Rent", TransferCategory}; !reflect.DeepEqual(got, want) {
				t.Errorf("Categories = %q, want %q", got, want)
			}
			if got := row(t, l, r.food).Category; got != "Food" {
				t.Errorf("row category = %q", got)
			}
		})
	}
}

func TestUpdateAccountAfterExport(t *testing.T) {
	l := ledgerWithAccounts(t)
	reg := stubRegistry()
	mustIngest(t, l, file("f1"), record("stub-visa", threeTxns()))
	if _, err := l.ConfirmBatch("stub-visa", []int64{mustTxns(t, l, "stub-visa")[0].ID}, nil, day(2026, 2, 1), day(2026, 3, 1)); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		field  string
		change func(*Account)
	}{
		{"Currency", func(a *Account) { a.Currency = "USD" }},
	}
	for _, tt := range tests {
		a := validAccount()
		tt.change(&a)
		if err := l.UpdateAccount(reg, a); err == nil || !strings.Contains(err.Error(), tt.field) || !strings.Contains(err.Error(), "exported") {
			t.Errorf("changing %s after an export: err = %v, want a refusal naming it", tt.field, err)
		}
	}
	a := validAccount()
	a.Wallet = "Renamed"
	if err := l.UpdateAccount(reg, a); err != nil {
		t.Errorf("renaming the wallet after an export: %v", err)
	}
}

func TestUpdateAccountStartAfterExport(t *testing.T) {
	l := ledgerWithAccounts(t)
	reg := stubRegistry()
	mustIngest(t, l, file("f1"), record("stub-visa", threeTxns()))
	if _, err := l.ConfirmBatch("stub-visa", []int64{mustTxns(t, l, "stub-visa")[0].ID}, nil, day(2026, 2, 1), day(2026, 3, 1)); err != nil {
		t.Fatal(err)
	}
	for _, start := range []time.Time{day(2026, 1, 1), {}} {
		a := validAccount()
		a.Start = start
		if err := l.UpdateAccount(reg, a); err != nil {
			t.Fatalf("setting Start to %v after an export: %v", start, err)
		}
		if got, _, _ := l.Account(a.ID); !got.Start.Equal(start) {
			t.Errorf("Start = %v, want %v", got.Start, start)
		}
	}
	a := validAccount()
	a.Currency = "USD"
	if err := l.UpdateAccount(reg, a); err == nil || !strings.Contains(err.Error(), "Currency") || !strings.Contains(err.Error(), "exported") {
		t.Errorf("changing Currency after an export: err = %v, want a refusal naming it", err)
	}
}

func TestSettings(t *testing.T) {
	l := openTemp(t)
	if v, err := l.Setting("debug_log"); err != nil || v != "" {
		t.Fatalf("unset Setting = %q, %v", v, err)
	}
	for _, want := range []string{"on", "off"} {
		if err := l.SetSetting("debug_log", want); err != nil {
			t.Fatal(err)
		}
		if v, err := l.Setting("debug_log"); err != nil || v != want {
			t.Errorf("Setting = %q, %v; want %q", v, err, want)
		}
	}
}

func TestMatchIsNormalised(t *testing.T) {
	l := openTemp(t)
	a := validAccount()
	a.Match = " 1234 ,, 5678, 1234 , ab, AB"
	if err := l.AddAccount(stubRegistry(), a); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := l.Account(a.ID); got.Match != "1234, 5678, ab" {
		t.Errorf("stored Match = %q, want %q", got.Match, "1234, 5678, ab")
	}
	if got := MatchItems(" 1234 ,, 5678, 1234 "); !reflect.DeepEqual(got, []string{"1234", "5678"}) {
		t.Errorf("MatchItems = %q", got)
	}
	if got := MatchItems(" , "); got != nil {
		t.Errorf("MatchItems of blanks = %q, want none", got)
	}
}

func TestMatchConflictsAcrossAccounts(t *testing.T) {
	reg := stubRegistry()
	reg.Add(statement.Parser{ID: "other-pdf", Institution: "Stub", Format: "PDF", Kinds: []statement.Kind{statement.Credit}})
	tests := []struct {
		name    string
		change  func(*Account)
		wantErr string // "" means no refusal
	}{
		{"same item", func(a *Account) { a.Match = "9999, 4321" }, `"4321" is already listed by wallet "Stub Visa"`},
		{"item is a suffix", func(a *Account) { a.Match = "321" }, `"321" and "4321" of wallet "Stub Visa"`},
		{"item ends with one", func(a *Account) { a.Match = "54321" }, `"54321" and "4321" of wallet "Stub Visa"`},
		{"other currency", func(a *Account) { a.Match = "4321"; a.Currency = "USD" }, ""},
		{"other format", func(a *Account) { a.Match = "4321"; a.Formats = []string{"other-pdf"} }, ""},
		{"unrelated item", func(a *Account) { a.Match = "8765" }, ""},
		{"empty match", func(a *Account) { a.Match = "" }, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := openTemp(t)
			if err := l.AddAccount(reg, validAccount()); err != nil {
				t.Fatal(err)
			}
			b := validAccount()
			b.ID, b.Wallet = "second", "Second"
			tt.change(&b)
			err := l.AddAccount(reg, b)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("AddAccount error = %v, want none", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("AddAccount error = %v, want one containing %q", err, tt.wantErr)
			}
			// Updating an existing account into the conflict is refused too.
			b.Match = "8765"
			if err := l.AddAccount(reg, b); err != nil {
				t.Fatal(err)
			}
			tt.change(&b)
			if err := l.UpdateAccount(reg, b); err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("UpdateAccount error = %v, want one containing %q", err, tt.wantErr)
			}
		})
	}
	// Case-insensitive: "ab12" against an account listing "AB12".
	l := openTemp(t)
	a := validAccount()
	a.Match = "AB12"
	if err := l.AddAccount(reg, a); err != nil {
		t.Fatal(err)
	}
	b := validAccount()
	b.ID, b.Wallet, b.Match = "second", "Second", "ab12"
	if err := l.AddAccount(reg, b); err == nil || !strings.Contains(err.Error(), `"ab12" is already listed by wallet "Stub Visa"`) {
		t.Fatalf("AddAccount error = %v, want a case-insensitive duplicate refusal", err)
	}
	// An account's own items never conflict with themselves on update.
	a.Match = "AB12, 7777"
	if err := l.UpdateAccount(reg, a); err != nil {
		t.Fatal(err)
	}
}
