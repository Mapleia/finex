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

// RemoveAccount deletes an unexported account and its statements.
func (a *App) RemoveAccount(id string) (appcore.WriteResult, error) {
	return a.core.RemoveAccount(id)
}

// Categories returns the user's category list.
func (a *App) Categories() ([]string, error) { return a.core.Categories() }

// SaveCategories replaces the category list.
func (a *App) SaveCategories(names []string) error { return a.core.SaveCategories(names) }
