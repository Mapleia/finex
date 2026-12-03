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

// Labels lists every label used so far, sorted ignoring case.
func (a *App) Labels() ([]string, error) { return a.core.Labels() }

// LabelUsage lists every label in use with its row and rule counts.
func (a *App) LabelUsage() ([]appcore.LabelView, error) { return a.core.LabelUsage() }

// RemoveLabel takes a label off every row and every rule.
func (a *App) RemoveLabel(name string) (appcore.LabelChange, error) { return a.core.RemoveLabel(name) }
