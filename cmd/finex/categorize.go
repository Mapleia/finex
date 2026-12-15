//go:build windows

package main

import "finex/internal/appcore"

// Queue lists the uncategorized, unexported rows, newest first.
func (a *App) Queue() ([]appcore.MatchView, error) { return a.core.Queue() }

// Search lists every row matching text; mode is "contains" or "exact".
func (a *App) Search(text, mode, op, amount, to string) ([]appcore.MatchView, error) {
	return a.core.Search(text, mode, op, amount, to)
}

// Apply adds a category and labels to the ticked rows.
func (a *App) Apply(r appcore.ApplyRequest) (appcore.ApplyView, error) { return a.core.Apply(r) }

// Rules lists the saved rules.
func (a *App) Rules() ([]appcore.RuleView, error) { return a.core.Rules() }

// RemoveRule deletes a saved rule.
func (a *App) RemoveRule(id int64) error { return a.core.RemoveRule(id) }

// AddCategory appends a name to the category list.
func (a *App) AddCategory(name string) error { return a.core.AddCategory(name) }

// LabelUsage lists every label in use with its row and rule counts.
func (a *App) LabelUsage() ([]appcore.UsageView, error) { return a.core.LabelUsage() }

// RemoveLabel takes a label off every row and every rule.
func (a *App) RemoveLabel(name string) (appcore.LabelChange, error) { return a.core.RemoveLabel(name) }

// Suggestions lists the rules the user's categorizing backs.
func (a *App) Suggestions() ([]appcore.SuggestionView, error) { return a.core.Suggestions() }

// Dismissed lists the hidden suggestions.
func (a *App) Dismissed() ([]appcore.DismissalView, error) { return a.core.Dismissed() }

// DismissSuggestion hides a suggestion.
func (a *App) DismissSuggestion(pattern, category string) error {
	return a.core.DismissSuggestion(pattern, category)
}

// RestoreSuggestion shows a dismissed suggestion again.
func (a *App) RestoreSuggestion(pattern, category string) error {
	return a.core.RestoreSuggestion(pattern, category)
}

// RemoveRedundant deletes older rules a new rule covers.
func (a *App) RemoveRedundant(ruleID int64, ids []int64) error {
	return a.core.RemoveRedundant(ruleID, ids)
}

// CategoryUsage lists every category with its row, rule and exported counts.
func (a *App) CategoryUsage() ([]appcore.UsageView, error) { return a.core.CategoryUsage() }

// RowsWith lists the rows of a category or label ("category" or "label").
func (a *App) RowsWith(kind, name string) ([]appcore.UsageRow, error) {
	return a.core.RowsWith(kind, name)
}
