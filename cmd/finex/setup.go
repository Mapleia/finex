//go:build windows

package main

import "finex/internal/appcore"

// SetupOptions lists the institutions, kinds, formats and currencies.
func (a *App) SetupOptions() appcore.SetupOptions { return a.core.SetupOptions() }

// Accounts lists the set-up accounts.
func (a *App) Accounts() ([]appcore.AccountView, error) { return a.core.Accounts() }

// SaveAccount adds or edits an account.
func (a *App) SaveAccount(f appcore.AccountForm) (appcore.AccountView, error) {
	return a.core.SaveAccount(f)
}

// AccountDraft fills the account form from a waiting statement.
func (a *App) AccountDraft(fileID string, index int) (appcore.AccountForm, error) {
	return a.core.AccountDraft(fileID, index)
}

// RemoveAccount deletes an unexported account and its statements.
func (a *App) RemoveAccount(id string) error { return a.core.RemoveAccount(id) }

// Categories returns the user's category list.
func (a *App) Categories() ([]string, error) { return a.core.Categories() }

// SaveCategories stores the category list, renaming and removing categories
// on rows and rules, and returns the status line.
func (a *App) SaveCategories(edits []appcore.CategoryEdit) (string, error) {
	return a.core.SaveCategories(edits)
}
