package appcore

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"finex/internal/ledger"
	"finex/internal/money"
	"finex/internal/statement"
)

// FormatChoice is one statement format the setup form offers.
type FormatChoice struct{ ParserID, Format string }

// KindChoice is an account kind an institution has formats for.
type KindChoice struct {
	Kind    statement.Kind
	Formats []FormatChoice
}

// InstitutionChoice is an institution with the kinds it supports.
type InstitutionChoice struct {
	Name  string
	Kinds []KindChoice
}

// SetupOptions is what the account form offers.
type SetupOptions struct {
	Institutions []InstitutionChoice // registration order, each institution and kind once
	Currencies   []string
}

// AccountForm is an account as the page edits it.
type AccountForm struct {
	ID                      string // "" = new
	Institution             string
	Kind                    statement.Kind
	Formats                 []string
	Currency, Wallet, Match string
	Start                   string // "YYYY-MM-DD" or "": backfill hint, not an export cutoff
}

// AccountView is a stored account plus its export and statement state.
type AccountView struct {
	AccountForm
	Exported     bool   // Remove is refused; Start can still change
	CurrencyLock string // "" or the sentence saying why Currency can't change
	Statements   int
}

// SetupOptions lists the institutions, kinds and formats the parsers read.
func (c *Core) SetupOptions() SetupOptions {
	o := SetupOptions{Institutions: []InstitutionChoice{}, Currencies: money.Currencies()}
	for _, p := range c.reg.All() {
		i := slices.IndexFunc(o.Institutions, func(x InstitutionChoice) bool { return x.Name == p.Institution })
		if i < 0 {
			o.Institutions = append(o.Institutions, InstitutionChoice{Name: p.Institution, Kinds: []KindChoice{}})
			i = len(o.Institutions) - 1
		}
		in := &o.Institutions[i]
		for _, k := range p.Kinds {
			j := slices.IndexFunc(in.Kinds, func(x KindChoice) bool { return x.Kind == k })
			if j < 0 {
				in.Kinds = append(in.Kinds, KindChoice{Kind: k})
				j = len(in.Kinds) - 1
			}
			in.Kinds[j].Formats = append(in.Kinds[j].Formats, FormatChoice{ParserID: p.ID, Format: p.Format})
		}
	}
	return o
}

// Accounts lists every account.
func (c *Core) Accounts() ([]AccountView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ready(); err != nil {
		return nil, err
	}
	list, err := c.led.Accounts()
	if err != nil {
		return nil, c.fail("accounts", err)
	}
	out := make([]AccountView, 0, len(list))
	for _, a := range list {
		v, err := c.view(a)
		if err != nil {
			return nil, c.fail("accounts view", err)
		}
		out = append(out, v)
	}
	return out, nil
}

// view builds a's AccountView. The caller holds c.mu.
func (c *Core) view(a ledger.Account) (AccountView, error) {
	exported, err := c.led.HasBatch(a.ID)
	if err != nil {
		return AccountView{}, err
	}
	sts, err := c.led.Statements(a.ID)
	if err != nil {
		return AccountView{}, err
	}
	lock, err := c.led.CurrencyLock(a)
	if err != nil {
		return AccountView{}, err
	}
	if lock != "" {
		lock = sentence(errors.New(lock)).Error()
	}
	return AccountView{
		AccountForm: AccountForm{ID: a.ID, Institution: a.Institution, Kind: a.Kind, Formats: slices.Clone(a.Formats),
			Currency: a.Currency, Wallet: a.Wallet, Match: a.Match, Start: day(a.Start)},
		Exported: exported, CurrencyLock: lock, Statements: len(sts),
	}, nil
}

// SaveAccount adds the account when f.ID is empty, with an ID that is a slug
// of Wallet, and otherwise edits the account f.ID, whose ID never changes.
// An edit of Currency or Kind changes which rows can pair, so pairing runs
// in the same transaction; if it fails, the edit isn't saved.
func (c *Core) SaveAccount(f AccountForm) (AccountView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ready(); err != nil {
		return AccountView{}, err
	}
	a := ledger.Account{ID: f.ID, Institution: f.Institution, Kind: f.Kind, Formats: f.Formats,
		Currency: f.Currency, Wallet: f.Wallet, Match: f.Match}
	if s := strings.TrimSpace(f.Start); s != "" {
		t, err := time.Parse(time.DateOnly, s)
		if err != nil {
			return AccountView{}, c.fail("save account start", fmt.Errorf("start %q is not a date like 2024-01-31", s))
		}
		a.Start = t
	}
	err := c.atomic(func() error {
		if strings.TrimSpace(a.ID) == "" {
			id, err := c.newAccountID(a.Wallet)
			if err != nil {
				return err
			}
			a.ID = id
			return c.led.AddAccount(c.reg, a)
		}
		old, _, err := c.led.Account(strings.TrimSpace(a.ID))
		if err != nil {
			return err
		}
		if err := c.led.UpdateAccount(c.reg, a); err != nil {
			return err
		}
		if old.ID != "" && (a.Currency != old.Currency || a.Kind != old.Kind) {
			_, _, err = c.pairAll()
		}
		return err
	})
	if err != nil {
		return AccountView{}, c.fail("save account", err)
	}
	stored, ok, err := c.led.Account(strings.TrimSpace(a.ID))
	if err == nil && !ok {
		err = errors.New("account missing after save")
	}
	if err != nil {
		return AccountView{}, c.fail("save account reload", err)
	}
	v, err := c.view(stored)
	if err != nil {
		return AccountView{}, c.fail("save account view", err)
	}
	return v, nil
}

// AccountDraft fills the Wallets screen's account form from statement index of the pending
// file fileID. It refuses an unknown file or index, a file that isn't waiting
// for an account, and a statement that doesn't need a new account (it has an
// account, or candidates to pick from).
// The draft is only values: SaveAccount does the saving and its checks.
func (c *Core) AccountDraft(fileID string, index int) (AccountForm, error) {
	return call(c, "account draft", func() (AccountForm, error) {
		_, e := c.entryByID(fileID)
		if e == nil {
			return AccountForm{}, errors.New("This file isn't in the list.")
		}
		if e.view.Status == "reading" {
			return AccountForm{}, errReading
		}
		if e.view.Status != "needs-account" {
			return AccountForm{}, errors.New("Only a file waiting for an account can start a new wallet.")
		}
		if index < 0 || index >= len(e.view.Statements) {
			return AccountForm{}, fmt.Errorf("This file has no statement %d.", index+1)
		}
		pl := e.preview.Statements[index]
		if pl.AccountID != "" || len(e.view.Statements[index].Candidates) > 0 {
			return AccountForm{}, errors.New("This statement already has an account, or accounts to pick from.")
		}
		parser, ok := c.reg.ByID(e.preview.ParserID)
		if !ok || len(parser.Kinds) == 0 {
			return AccountForm{}, fmt.Errorf("unknown parser %q", e.preview.ParserID)
		}
		kind := pl.St.Kind
		if !slices.Contains(parser.Kinds, kind) {
			kind = parser.Kinds[0]
		}
		return AccountForm{Institution: parser.Institution, Kind: kind, Formats: []string{parser.ID},
			Currency: pl.St.Currency, Wallet: fmt.Sprintf("%s %s", parser.Institution, kind), Match: pl.St.Account}, nil
	})
}

// newAccountID is the slug of wallet, with "-2", "-3"... when taken.
func (c *Core) newAccountID(wallet string) (string, error) {
	slug := slugify(wallet)
	if slug == "" {
		return "", errors.New("the wallet name needs at least one letter or digit")
	}
	for n := 1; ; n++ {
		id := slug
		if n > 1 {
			id = fmt.Sprintf("%s-%d", slug, n)
		}
		if _, exists, err := c.led.Account(id); err != nil {
			return "", err
		} else if !exists {
			return id, nil
		}
	}
}

// slugify lower-cases s and turns each run of non-alphanumerics into one "-".
func slugify(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
		} else {
			dash = true
		}
	}
	return b.String()
}

// RemoveAccount deletes an unexported account with its statements and rows,
// and forgets its built export. Pairing runs in the same transaction, since
// the other side of a removed row may now have one candidate.
func (c *Core) RemoveAccount(id string) error {
	return callErr(c, "remove account", func() error {
		err := c.atomic(func() error {
			if err := c.led.RemoveAccount(id); err != nil {
				return err
			}
			_, _, err := c.pairAll()
			return err
		})
		if err == nil {
			delete(c.exports, id)
		}
		return err
	})
}

// Categories returns the user's category list; it starts empty.
func (c *Core) Categories() ([]string, error) {
	return call(c, "categories", func() ([]string, error) {
		list, err := c.led.Categories()
		if list == nil {
			list = []string{}
		}
		return list, err
	})
}

// CategoryEdit is one row of Settings' category list: Was is the name it was
// loaded with, or "" for a new row; Name is what it says now. A loaded row
// left out is removed.
type CategoryEdit struct{ Was, Name string }

// SaveCategories stores the list and carries renames and removals to rows and
// rules (see ledger.EditCategories), then runs the rules and pairing, since a
// removal can leave rows uncategorized. It is one transaction: an error means
// nothing was saved. It returns the sentence for the status line, which
// counts where a removed category's rows ended up after all of that.
func (c *Core) SaveCategories(edits []CategoryEdit) (string, error) {
	return call(c, "save categories", func() (string, error) {
		es := make([]ledger.CategoryEdit, len(edits))
		for i, e := range edits {
			es[i] = ledger.CategoryEdit(e)
		}
		var removed []removedCategory
		err := c.atomic(func() error {
			edited, err := c.led.EditCategories(es)
			if err != nil {
				return err
			}
			if _, _, err = c.pairAll(); err != nil {
				return err
			}
			removed, err = c.removedWhere(edited)
			return err
		})
		if err != nil {
			return "", err
		}
		return categoriesSavedText(len(edits), removed), nil
	})
}

// removedCategory is where a removed category's rows ended up once the whole
// save, rules and pairing included, is done, and how many rules it took.
type removedCategory struct {
	name                                string
	uncategorized, ruled, paired, rules int
}

// removedWhere reads where each removed category's rows are now: paired as
// Transfer, set by another rule, or uncategorized.
func (c *Core) removedWhere(removed []ledger.RemovedCategory) ([]removedCategory, error) {
	accts, err := c.led.Accounts()
	if err != nil {
		return nil, err
	}
	rows := map[int64]ledger.Txn{}
	for _, a := range accts {
		txns, err := c.led.Txns(a.ID)
		if err != nil {
			return nil, err
		}
		for _, x := range txns {
			rows[x.ID] = x
		}
	}
	out := make([]removedCategory, len(removed))
	for i, r := range removed {
		out[i] = removedCategory{name: r.Name, rules: r.Rules}
		for _, id := range r.IDs {
			switch x := rows[id]; {
			case x.Category == ledger.TransferCategory:
				out[i].paired++
			case x.RuleID != 0:
				out[i].ruled++
			default:
				out[i].uncategorized++
			}
		}
	}
	return out, nil
}

// categoriesSavedText says how many categories were saved and, for each
// removed one still in use, what its removal changed.
func categoriesSavedText(n int, removed []removedCategory) string {
	plural := func(n int, one, many string) string {
		if n == 1 {
			return "1 " + one
		}
		return fmt.Sprintf("%d %s", n, many)
	}
	msg := "Saved " + plural(n, "category", "categories") + "."
	for _, r := range removed {
		var parts []string
		for _, p := range []struct {
			n         int
			one, many string
		}{
			{r.uncategorized, "row uncategorized", "rows uncategorized"},
			{r.ruled, "row moved to another rule", "rows moved to another rule"},
			{r.paired, "row paired as a transfer", "rows paired as transfers"},
			{r.rules, "rule deleted", "rules deleted"},
		} {
			if p.n > 0 {
				parts = append(parts, plural(p.n, p.one, p.many))
			}
		}
		if len(parts) > 0 {
			msg += fmt.Sprintf(" %s removed: %s.", r.name, strings.Join(parts, ", "))
		}
	}
	return msg
}
