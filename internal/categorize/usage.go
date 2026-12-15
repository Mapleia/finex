package categorize

import (
	"errors"
	"fmt"
	"strings"

	"finex/internal/ledger"
)

// CategoryUsage lists every category in the list, in list order, with the rows
// and rules that name it. Exported counts rows in an export batch or held for
// one: the rows deleting the category leaves alone. It is never nil.
func CategoryUsage(led *ledger.Ledger) ([]Use, error) {
	list, err := led.Categories()
	if err != nil {
		return nil, err
	}
	all, err := rows(led, func(x ledger.Txn) bool { return x.Category != "" })
	if err != nil {
		return nil, err
	}
	rules, err := led.Rules()
	if err != nil {
		return nil, err
	}
	out := make([]Use, len(list))
	at := map[string]*Use{}
	for i, name := range list {
		out[i].Name = name
		at[name] = &out[i]
	}
	for _, m := range all {
		if u := at[m.Txn.Category]; u != nil {
			u.Rows++
			if m.Txn.BatchID != 0 || m.Txn.Held {
				u.Exported++
			}
		}
	}
	for _, r := range rules {
		if u := at[r.Category]; u != nil {
			u.Rules++
		}
	}
	return out, nil
}

// RowsWith returns the rows whose category is name (kind "category"), or that
// carry the label name in any case (kind "label"), newest first. A blank name
// or another kind is an error. It is never nil on success.
func RowsWith(led *ledger.Ledger, kind, name string) ([]Match, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("a name is needed to list its rows")
	}
	var keep func(ledger.Txn) bool
	switch kind {
	case "category":
		keep = func(x ledger.Txn) bool { return x.Category == name }
	case "label":
		keep = func(x ledger.Txn) bool { return ledger.HasLabel(x.Labels, name) }
	default:
		return nil, fmt.Errorf("rows are listed by category or label, not %q", kind)
	}
	out, err := rows(led, keep)
	if out == nil {
		out = []Match{}
	}
	return out, err
}
