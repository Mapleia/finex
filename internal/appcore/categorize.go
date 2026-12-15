package appcore

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"finex/internal/categorize"
	"finex/internal/ledger"
	"finex/internal/money"
)

// MatchView is one transaction in the review queue or a search.
type MatchView struct {
	ID                                          int64
	Date, Wallet, Description, Amount, Category string
	Labels                                      []string
	Exported                                    bool // already exported
	Paired                                      bool // a side of a transfer pair; the page won't tick it and Apply refuses it
	// Before, Hit and After split Description around the part a search
	// matched (Before+Hit+After == Description). Only Search sets them. Display only.
	Before, Hit, After string
}

// ApplyRequest is what the page sends: the search it ran, the rows ticked
// from it, and the change. Go re-runs the search and re-checks every ID.
type ApplyRequest struct {
	Text, Mode string
	Op         string // amount condition; see Search
	Amount, To string
	IDs        []int64
	Category   string // "" keeps each row's category
	Labels     []string
	Remember   bool
}

// ApplyView is the outcome of Apply. RuleID is the rule Remember saved (0 if
// none) and Redundant the older rules it now covers (see
// categorize.Redundant); the page may offer RemoveRedundant for them. Never nil.
type ApplyView struct {
	RuleSaved bool
	Message   string
	RuleID    int64
	Redundant []RuleView
}

// RuleView is a saved rule.
type RuleView struct {
	ID                      int64
	Mode, Pattern, Category string
	Labels                  []string
	Amount                  string // its amount bounds in words, e.g. "≤ 49.99" or "any"
}

// amountRange turns the page's amount condition into inclusive bounds in
// hundredths, the unit ledger.AmountIn takes ("50" is 5000). op is "" (any
// amount; a and b are ignored), "=", "<", "<=", ">", ">=" or "between" (a to
// b). Every supported currency has 0 or 2 decimals, so "< 50" is exactly
// "<= 49.99".
func amountRange(op, a, b string) (min, max *int64, err error) {
	if op == "" {
		return nil, nil, nil
	}
	parse := func(s string) (int64, error) {
		if strings.TrimSpace(s) == "" {
			return 0, errors.New("type an amount")
		}
		v, err := money.Parse(s, 2)
		if err != nil {
			return 0, fmt.Errorf("amount %q: %w", strings.TrimSpace(s), err)
		}
		return int64(v), nil
	}
	x, err := parse(a)
	if err != nil {
		return nil, nil, err
	}
	switch op {
	case "=":
		return &x, &x, nil
	case "<=":
		return nil, &x, nil
	case ">=":
		return &x, nil, nil
	case "<":
		if x <= 0 {
			return nil, nil, errors.New("no amount is less than 0")
		}
		x--
		return nil, &x, nil
	case ">":
		x++
		return &x, nil, nil
	case "between":
		y, err := parse(b)
		if err != nil {
			return nil, nil, err
		}
		return &x, &y, nil
	}
	return nil, nil, fmt.Errorf("amount condition %q is not supported", op)
}

// ruleAmount words a rule's inclusive bounds for the rules list.
func ruleAmount(min, max *int64) string {
	text := func(b *int64) string { return money.Format(money.Minor(*b), 2) }
	switch {
	case min == nil && max == nil:
		return "any"
	case min == nil:
		return "≤ " + text(max)
	case max == nil:
		return "≥ " + text(min)
	case *min == *max:
		return "= " + text(min)
	}
	return text(min) + " to " + text(max)
}

// query builds the search from the page's text, mode and amount condition
// (see amountRange).
func query(text, mode, op, a, b string) (categorize.Query, error) {
	q := categorize.Query{Text: text, Mode: ledger.MatchMode(mode)}
	var err error
	q.Min, q.Max, err = amountRange(op, a, b)
	return q, err
}

// views converts rows for the page (never nil). With q it also sets each
// row's matched span.
func views(ms []categorize.Match, q *categorize.Query) ([]MatchView, error) {
	out := make([]MatchView, 0, len(ms))
	for _, m := range ms {
		amount, err := amountText(m.Txn.Amount, m.Currency)
		if err != nil {
			return nil, err
		}
		v := MatchView{
			ID:          m.Txn.ID,
			Date:        m.Txn.Date.Format("2006-01-02"),
			Wallet:      m.Wallet,
			Description: m.Txn.Description,
			Amount:      amount,
			Category:    m.Txn.Category,
			Labels:      append([]string{}, m.Txn.Labels...),
			Exported:    m.Txn.BatchID != 0,
			Paired:      m.Paired,
		}
		if q != nil {
			v.Before, v.Hit, v.After, _ = categorize.Span(q.Mode, q.Text, m.Txn.Description)
		}
		out = append(out, v)
	}
	return out, nil
}

// Queue lists the rows with no category that are not yet exported, newest first.
func (c *Core) Queue() ([]MatchView, error) {
	return call(c, "queue", func() ([]MatchView, error) {
		ms, err := categorize.Queue(c.led)
		if err != nil {
			return nil, err
		}
		return views(ms, nil)
	})
}

// Search lists every row whose description matches text, newest first,
// whatever its category. Mode is "contains" or "exact". op, amount and to
// compare the amount's size, ignoring its sign: op "" is any amount, else
// "=", "<", "<=", ">", ">=" with amount, or "between" amount and to.
func (c *Core) Search(text, mode, op, amount, to string) ([]MatchView, error) {
	return call(c, "search", func() ([]MatchView, error) {
		q, err := query(text, mode, op, amount, to)
		if err != nil {
			return nil, err
		}
		ms, err := categorize.Search(c.led, q)
		if err != nil {
			return nil, err
		}
		return views(ms, &q)
	})
}

// Apply adds the category and labels to the ticked rows, then runs pairing
// in the same transaction, since a new Transfer category can make a row a
// candidate. With Remember it also lists, in the same transaction, the older
// rules the new rule makes redundant (see categorize.Redundant). A category
// must already be in the list; labels are only added. An error means nothing
// was saved.
func (c *Core) Apply(r ApplyRequest) (ApplyView, error) {
	return call(c, "apply", func() (ApplyView, error) {
		var res categorize.Result
		var red []ledger.Rule
		q, err := query(r.Text, r.Mode, r.Op, r.Amount, r.To)
		if err != nil {
			return ApplyView{}, err
		}
		err = c.atomic(func() error {
			res, err = categorize.Apply(c.led, q,
				r.IDs, categorize.Change{Category: r.Category, Labels: r.Labels}, r.Remember)
			if err != nil {
				return err
			}
			if _, _, err = c.pairAll(); err != nil || res.RuleID == 0 {
				return err
			}
			red, err = categorize.Redundant(c.led, res.RuleID)
			return err
		})
		if err != nil {
			return ApplyView{}, err
		}
		v := ApplyView{RuleSaved: res.RuleID != 0, RuleID: res.RuleID, Redundant: ruleViews(red),
			Message: fmt.Sprintf("Rows changed: %d.", res.Changed)}
		if res.Exported > 0 {
			v.Message += fmt.Sprintf(" %d of them are already exported; change them in your budgeting app too.", res.Exported)
		}
		return v, nil
	})
}

// EditRowRequest is one row's edit from the wallet screen: its category ("" =
// uncategorized) and its full label list.
type EditRowRequest struct {
	ID       int64
	Category string
	Labels   []string
}

// EditRow sets one unexported, unheld row's category and labels (see
// categorize.Edit), then runs pairing in the same transaction, since the
// change can undo or allow a pair. A blank category that a rule or a pairing
// sets again is refused. An error means nothing was saved.
func (c *Core) EditRow(r EditRowRequest) error {
	return callErr(c, "edit row", func() error {
		return c.atomic(func() error {
			if err := categorize.Edit(c.led, r.ID, r.Category, r.Labels); err != nil {
				return err
			}
			if _, _, err := c.pairAll(); err != nil {
				return err
			}
			if r.Category != "" {
				return nil
			}
			return c.refuseReset(r.ID)
		})
	})
}

// refuseReset is the error for a row the user left uncategorized but that the
// rules or pairing categorized again in the same transaction; nil if it stayed
// blank. The refusal rolls the edit back.
func (c *Core) refuseReset(id int64) error {
	x, err := categorize.Row(c.led, id)
	if err != nil || x.Category == "" {
		return err
	}
	if x.RuleID != 0 {
		rules, err := c.led.Rules()
		if err != nil {
			return err
		}
		for _, r := range rules {
			if r.ID == x.RuleID {
				return fmt.Errorf("A rule (%q) sets this row's category; change or remove the rule first.", r.Pattern)
			}
		}
	}
	return errors.New("A transfer pairing sets this row's category; undo the pairing first.")
}

// Rules lists the saved rules in the order they apply (see ledger.Rules).
func (c *Core) Rules() ([]RuleView, error) {
	return call(c, "rules", func() ([]RuleView, error) {
		rules, err := c.led.Rules()
		if err != nil {
			return nil, err
		}
		return ruleViews(rules), nil
	})
}

// ruleViews converts rules for the page (never nil).
func ruleViews(rules []ledger.Rule) []RuleView {
	out := make([]RuleView, 0, len(rules))
	for _, r := range rules {
		out = append(out, RuleView{ID: r.ID, Mode: string(r.Mode), Pattern: r.Pattern, Category: r.Category,
			Labels: append([]string{}, r.Labels...), Amount: ruleAmount(r.Min, r.Max)})
	}
	return out
}

// RemoveRedundant deletes the older rules ids, which must all still be
// covered by rule ruleID (see categorize.Redundant), then re-runs the rules and
// pairing in the same transaction: no row changes category, and the rows those
// rules decided now belong to rule ruleID. An error means nothing was removed.
func (c *Core) RemoveRedundant(ruleID int64, ids []int64) error {
	return c.pairedWrite("remove redundant rules", func() error {
		return categorize.RemoveRedundant(c.led, ruleID, ids)
	})
}

// KeptView is a rule that keeps Rows rows out of a suggestion's category.
type KeptView struct {
	Rule string
	Rows int
}

// SuggestionView is a suggested contains rule and the evidence for it.
type SuggestionView struct {
	Pattern, Category string
	Agree, Catch      int
	Kept              []KeptView
}

// DismissalView is a hidden suggestion: its uppercase pattern and category.
type DismissalView struct {
	Pattern, Category string
}

// Suggestions lists the rules the user's categorizing backs (see
// categorize.Suggest), best first.
func (c *Core) Suggestions() ([]SuggestionView, error) {
	return call(c, "suggestions", func() ([]SuggestionView, error) {
		ss, err := categorize.Suggest(c.led)
		if err != nil {
			return nil, err
		}
		out := make([]SuggestionView, 0, len(ss))
		for _, s := range ss {
			kept := make([]KeptView, 0, len(s.Kept))
			for _, k := range s.Kept {
				kept = append(kept, KeptView(k))
			}
			out = append(out, SuggestionView{Pattern: s.Pattern, Category: s.Category, Agree: s.Agree, Catch: s.Catch, Kept: kept})
		}
		return out, nil
	})
}

// Dismissed lists the hidden suggestions.
func (c *Core) Dismissed() ([]DismissalView, error) {
	return call(c, "dismissed suggestions", func() ([]DismissalView, error) {
		ds, err := c.led.Dismissals()
		if err != nil {
			return nil, err
		}
		out := make([]DismissalView, 0, len(ds))
		for _, d := range ds {
			out = append(out, DismissalView(d))
		}
		return out, nil
	})
}

// DismissSuggestion hides the suggestion (pattern, category); a repeat is a
// no-op and a blank field is refused. It is one SQL statement, so it needs no
// c.atomic; nor does RestoreSuggestion.
func (c *Core) DismissSuggestion(pattern, category string) error {
	return callErr(c, "dismiss suggestion", func() error {
		return c.led.Dismiss(ledger.Dismissal{Pattern: pattern, Category: category})
	})
}

// RestoreSuggestion shows a dismissed suggestion again.
func (c *Core) RestoreSuggestion(pattern, category string) error {
	return callErr(c, "restore suggestion", func() error {
		return c.led.Undismiss(ledger.Dismissal{Pattern: pattern, Category: category})
	})
}

// RemoveRule deletes a saved rule, then re-checks the rules and runs pairing
// in the same transaction: rows the rule categorized go to the next matching
// rule, or back to the queue.
func (c *Core) RemoveRule(id int64) error {
	return c.pairedWrite("remove rule", func() error { return c.led.RemoveRule(id) })
}

// AddCategory appends name to the category list, then re-checks the rules
// and runs pairing in the same transaction, since a rule naming a category
// not in the list applies once it is back. A blank or repeated name is refused.
func (c *Core) AddCategory(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("A category needs a name.")
	}
	return c.pairedWrite("add category", func() error {
		list, err := c.led.Categories()
		if err != nil {
			return err
		}
		if slices.Contains(list, name) {
			return fmt.Errorf("%q is already in the list.", name)
		}
		return c.led.AddCategories(name)
	})
}

// UsageView is one label or category in use and how much: for a label, Name is
// its canonical spelling and Exported counts the rows in Rows already exported.
type UsageView struct {
	Name                  string
	Rows, Rules, Exported int
}

// usageViews converts uses for the page (never nil).
func usageViews(uses []categorize.Use) []UsageView {
	out := make([]UsageView, len(uses))
	for i, u := range uses {
		out[i] = UsageView(u)
	}
	return out
}

// LabelUsage lists every label in use, sorted ignoring case.
func (c *Core) LabelUsage() ([]UsageView, error) {
	return call(c, "label usage", func() ([]UsageView, error) {
		uses, err := categorize.Usage(c.led)
		return usageViews(uses), err
	})
}

// LabelChange counts what RemoveLabel did. Exported counts the changed rows
// already exported, whose label must also be changed in the budgeting app. Rules counts
// rules edited; RulesDeleted those left empty and deleted.
type LabelChange struct {
	Rows, Exported, Rules, RulesDeleted int
}

// RemoveLabel takes the label, in any case, off every row and every rule.
func (c *Core) RemoveLabel(name string) (LabelChange, error) {
	return call(c, "remove label", func() (LabelChange, error) {
		res, err := categorize.RemoveLabel(c.led, name)
		return LabelChange(res), err
	})
}

// CategoryUsage lists every category in the list, in list order, with its
// counts; Exported counts the rows deleting the category leaves alone (exported or held).
func (c *Core) CategoryUsage() ([]UsageView, error) {
	return call(c, "category usage", func() ([]UsageView, error) {
		uses, err := categorize.CategoryUsage(c.led)
		return usageViews(uses), err
	})
}

// UsageRow is a row listed under a category or label. Exported is its export
// batch's date, or "" when it is not exported.
type UsageRow struct {
	Date, Wallet, Description, Amount, Category string
	Labels                                      []string
	Exported                                    string
}

// RowsWith lists the rows of a category (kind "category") or a label (kind
// "label", any case), newest first. An unknown kind or a blank name is refused.
func (c *Core) RowsWith(kind, name string) ([]UsageRow, error) {
	return call(c, "rows with "+kind, func() ([]UsageRow, error) {
		ms, err := categorize.RowsWith(c.led, kind, name)
		if err != nil {
			return nil, err
		}
		dates := map[string]map[int64]time.Time{} // batch dates by account
		out := make([]UsageRow, len(ms))
		for i, m := range ms {
			x := m.Txn
			amount, err := amountText(x.Amount, m.Currency)
			if err != nil {
				return nil, err
			}
			out[i] = UsageRow{Date: x.Date.Format(time.DateOnly), Wallet: m.Wallet, Description: x.Description,
				Amount: amount, Category: x.Category, Labels: append([]string{}, x.Labels...)}
			if x.BatchID == 0 {
				continue
			}
			if dates[x.AccountID] == nil {
				if dates[x.AccountID], err = c.led.BatchDates(x.AccountID); err != nil {
					return nil, err
				}
			}
			at, ok := dates[x.AccountID][x.BatchID]
			if !ok {
				return nil, fmt.Errorf("transaction %d is in unknown batch %d", x.ID, x.BatchID)
			}
			out[i].Exported = at.Format(time.DateOnly)
		}
		return out, nil
	})
}
