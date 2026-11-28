package ledger

import (
	"path/filepath"
	"reflect"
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

func TestCategoriesRoundTrip(t *testing.T) {
	l := openTemp(t)
	if err := l.SetCategories([]string{" Groceries", "Groceries", "", "Salary"}); err != nil {
		t.Fatal(err)
	}
	got, err := l.Categories()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Groceries", "Salary"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Categories = %q, want %q", got, want)
	}
	// Setting again replaces the list.
	if err := l.SetCategories([]string{"Rent"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := l.Categories(); !reflect.DeepEqual(got, []string{"Rent"}) {
		t.Fatalf("Categories after replace = %q", got)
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
