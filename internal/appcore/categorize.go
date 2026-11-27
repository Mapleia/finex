package appcore

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"finex/internal/categorize"
	"finex/internal/ledger"
)

// MatchView is one transaction in the review queue or a search.
type MatchView struct {
	ID                                          int64
	Date, Wallet, Description, Amount, Category string
	Labels                                      []string
	Exported                                    bool // already in a Spendee export
}

// ApplyRequest is what the page sends: the search it ran, the rows ticked
// from it, and the change. Go re-runs the search and re-checks every ID.
type ApplyRequest struct {
	Text, Mode string
	IDs        []int64
	Category   string // "" keeps each row's category
	Labels     []string
	Remember   bool
}

// ApplyView is the outcome of Apply.
type ApplyView struct {
	Changed, Exported int
	RuleSaved         bool
	Message           string
}

// RuleView is a saved rule.
type RuleView struct {
	ID                      int64
	Mode, Pattern, Category string
	Labels                  []string
}

// views converts rows for the page; the slice is never nil. Errors are
// logged under step.
func (c *Core) views(step string, ms []categorize.Match) ([]MatchView, error) {
	out := make([]MatchView, 0, len(ms))
	for _, m := range ms {
		amount, err := amountText(m.Txn.Amount, m.Currency)
		if err != nil {
			return nil, c.fail(step, err)
		}
		out = append(out, MatchView{
			ID:          m.Txn.ID,
			Date:        m.Txn.Date.Format("2006-01-02"),
			Wallet:      m.Wallet,
			Description: m.Txn.Description,
			Amount:      amount,
			Category:    m.Txn.Category,
			Labels:      append([]string{}, m.Txn.Labels...),
			Exported:    m.Txn.BatchID != 0,
		})
	}
	return out, nil
}

// Queue lists the rows with no category that are not yet exported, newest first.
func (c *Core) Queue() ([]MatchView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ready(); err != nil {
		return nil, err
	}
	ms, err := categorize.Queue(c.led)
	if err != nil {
		return nil, c.fail("queue", err)
	}
	return c.views("queue", ms)
}

// Search lists every row whose description matches text, newest first,
// whatever its category. Mode is "contains" or "exact".
func (c *Core) Search(text, mode string) ([]MatchView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ready(); err != nil {
		return nil, err
	}
	ms, err := categorize.Search(c.led, categorize.Query{Text: text, Mode: ledger.MatchMode(mode)})
	if err != nil {
		return nil, c.fail("search", err)
	}
	return c.views("search", ms)
}

// Apply adds the category and labels to the ticked rows. A category must
// already be in the list; labels are only added.
func (c *Core) Apply(r ApplyRequest) (ApplyView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ready(); err != nil {
		return ApplyView{}, err
	}
	res, err := categorize.Apply(c.led, categorize.Query{Text: r.Text, Mode: ledger.MatchMode(r.Mode)},
		r.IDs, categorize.Change{Category: r.Category, Labels: r.Labels}, r.Remember)
	if err != nil {
		return ApplyView{}, c.fail("apply", err)
	}
	v := ApplyView{Changed: res.Changed, Exported: res.Exported, RuleSaved: res.RuleID != 0,
		Message: fmt.Sprintf("Rows changed: %d.", res.Changed)}
	if res.Exported > 0 {
		v.Message += fmt.Sprintf(" %d of them are already in Spendee; change them there too.", res.Exported)
	}
	return v, nil
}

// Rules lists the saved rules, oldest first.
func (c *Core) Rules() ([]RuleView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ready(); err != nil {
		return nil, err
	}
	rules, err := c.led.Rules()
	if err != nil {
		return nil, c.fail("rules", err)
	}
	out := make([]RuleView, 0, len(rules))
	for _, r := range rules {
		out = append(out, RuleView{ID: r.ID, Mode: string(r.Mode), Pattern: r.Pattern, Category: r.Category,
			Labels: append([]string{}, r.Labels...)})
	}
	return out, nil
}

// RemoveRule deletes a saved rule. Rows it already categorized keep their category.
func (c *Core) RemoveRule(id int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ready(); err != nil {
		return err
	}
	if err := c.led.RemoveRule(id); err != nil {
		return c.fail("remove rule", err)
	}
	return nil
}

// AddCategory appends name to the category list. A blank or repeated name is refused.
func (c *Core) AddCategory(name string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ready(); err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("A category needs a name.")
	}
	list, err := c.led.Categories()
	if err != nil {
		return c.fail("add category", err)
	}
	if slices.Contains(list, name) {
		return fmt.Errorf("%q is already in the list.", name)
	}
	if err := c.appendCategories(name); err != nil {
		return c.fail("add category", err)
	}
	return nil
}
