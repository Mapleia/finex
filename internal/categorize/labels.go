package categorize

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"finex/internal/ledger"
)

// Spellings maps each label in use, lower-cased, to its canonical spelling:
// the one used most on rows and rules, and on a tie the one that sorts first.
func Spellings(led *ledger.Ledger) (map[string]string, error) {
	uses, err := led.Labels()
	if err != nil {
		return nil, err
	}
	best := map[string]string{}
	for name, n := range uses {
		k := strings.ToLower(name)
		if cur, ok := best[k]; !ok || n > uses[cur] || (n == uses[cur] && name < cur) {
			best[k] = name
		}
	}
	return best, nil
}

// canonical returns labels with each one that is in spell replaced by its
// canonical spelling.
func canonical(labels []string, spell map[string]string) []string {
	out := make([]string, len(labels))
	for i, l := range labels {
		out[i] = cmp.Or(spell[strings.ToLower(l)], l)
	}
	return out
}

// LabelUse is how much one label is used, counting every spelling as one.
type LabelUse struct {
	Name                  string // canonical spelling
	Rows, Rules, Exported int    // Exported: rows counted in Rows that are in an export batch
}

// Usage lists every label in use, sorted ignoring case. It is never nil.
func Usage(led *ledger.Ledger) ([]LabelUse, error) {
	spell, err := Spellings(led)
	if err != nil {
		return nil, err
	}
	all, err := rows(led, func(ledger.Txn) bool { return true })
	if err != nil {
		return nil, err
	}
	rules, err := led.Rules()
	if err != nil {
		return nil, err
	}
	uses := map[string]*LabelUse{}
	use := func(labels []string) []*LabelUse {
		var out []*LabelUse
		for _, l := range addLabels(nil, labels) { // a row's case-duplicates count once
			k := strings.ToLower(l)
			if uses[k] == nil {
				uses[k] = &LabelUse{Name: cmp.Or(spell[k], l)}
			}
			out = append(out, uses[k])
		}
		return out
	}
	for _, m := range all {
		for _, u := range use(m.Txn.Labels) {
			u.Rows++
			if m.Txn.BatchID != 0 {
				u.Exported++
			}
		}
	}
	for _, r := range rules {
		for _, u := range use(r.Labels) {
			u.Rules++
		}
	}
	out := make([]LabelUse, 0, len(uses))
	for _, u := range uses {
		out = append(out, *u)
	}
	slices.SortFunc(out, func(a, b LabelUse) int { return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out, nil
}

// LabelChange counts what RemoveLabel did.
type LabelChange struct {
	Rows         int // rows changed, exported or not
	InSpendee    int // rows counted in Rows that are already exported
	Rules        int // rules that keep a category or other labels
	RulesDeleted int // rules left with no category and no labels, deleted
}

// without returns labels minus every spelling of name, and whether any was dropped.
func without(labels []string, name string) ([]string, bool) {
	out := slices.DeleteFunc(slices.Clone(labels), func(l string) bool { return strings.EqualFold(l, name) })
	return out, len(out) != len(labels)
}

// RemoveLabel takes every spelling of name off every row, exported or not,
// and every rule, in one SQL transaction. A rule left with no category and no
// labels is deleted. A blank name, one containing ',', or one nothing holds
// is an error.
func RemoveLabel(led *ledger.Ledger, name string) (LabelChange, error) {
	var res LabelChange
	name = strings.TrimSpace(name)
	if name == "" {
		return res, errors.New("label name is empty")
	}
	if strings.Contains(name, ",") {
		return res, fmt.Errorf("label %q contains ','", name)
	}
	all, err := rows(led, func(ledger.Txn) bool { return true })
	if err != nil {
		return res, err
	}
	rules, err := led.Rules()
	if err != nil {
		return res, err
	}
	var txnEdits, ruleEdits []ledger.LabelEdit
	var drop []int64
	for _, m := range all {
		if kept, held := without(m.Txn.Labels, name); held {
			txnEdits = append(txnEdits, ledger.LabelEdit{ID: m.Txn.ID, Labels: kept})
			if m.Txn.BatchID != 0 {
				res.InSpendee++
			}
		}
	}
	for _, r := range rules {
		kept, held := without(r.Labels, name)
		switch {
		case !held:
		case len(kept) == 0 && r.Category == "":
			drop = append(drop, r.ID)
		default:
			ruleEdits = append(ruleEdits, ledger.LabelEdit{ID: r.ID, Labels: kept})
		}
	}
	if len(txnEdits)+len(ruleEdits)+len(drop) == 0 {
		return LabelChange{}, fmt.Errorf("label %q is not in use", name)
	}
	if err := led.SetLabelsEach(txnEdits, ruleEdits, drop); err != nil {
		return LabelChange{}, err
	}
	res.Rows, res.Rules, res.RulesDeleted = len(txnEdits), len(ruleEdits), len(drop)
	return res, nil
}
