//go:build windows

package main

import (
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"finex/internal/appcore"
)

// Wallets lists every wallet for the overview.
func (a *App) Wallets() ([]appcore.WalletView, error) { return a.core.Wallets() }

// WalletDetail returns the wallet's statements, newest first, with their rows.
func (a *App) WalletDetail(accountID string) (appcore.WalletDetailView, error) {
	return a.core.WalletDetail(accountID)
}

// RemoveFile deletes one imported file with its statements and rows, after a
// backup, and returns what it removed.
func (a *App) RemoveFile(sha string) (appcore.RemovedFile, error) { return a.core.RemoveFile(sha) }

// EditRow sets one row's category and labels from the wallet screen.
func (a *App) EditRow(r appcore.EditRowRequest) error { return a.core.EditRow(r) }

// StatementDetail returns one of the account's statements with its rows.
func (a *App) StatementDetail(accountID string, id int64) (appcore.StatementDetail, error) {
	return a.core.StatementDetail(accountID, id)
}

// AcceptStatement accepts one of the account's statements with a note.
func (a *App) AcceptStatement(accountID string, id int64, note string) error {
	return a.core.AcceptStatement(accountID, id, note)
}

// BuildExport builds the account's file in the chosen format.
func (a *App) BuildExport(accountID string) (appcore.ExportView, error) {
	return a.core.BuildExport(accountID)
}

// SaveExport asks where to save the built file and writes it there. It returns
// false when the user cancelled; a dialog failure counts as a cancel.
func (a *App) SaveExport(accountID string, newCategoriesOK bool) (bool, error) {
	return a.core.SaveExport(accountID, newCategoriesOK, a.saveCSVDialog)
}

// SaveSheet asks where to save the spreadsheet of every wallet and writes it
// there. It returns false when the user cancelled.
func (a *App) SaveSheet() (bool, error) { return a.core.SaveSheet(a.saveCSVDialog) }

// saveCSVDialog asks for a CSV path, starting at name. It returns "" when the
// user cancels or the dialog fails.
func (a *App) saveCSVDialog(name string) string {
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		DefaultFilename: name,
		Filters:         []runtime.FileFilter{{DisplayName: "CSV file (*.csv)", Pattern: "*.csv"}},
	})
	if err != nil {
		return ""
	}
	return path
}

// ConfirmExport records the saved file as imported into the budgeting app.
func (a *App) ConfirmExport(accountID string) error { return a.core.ConfirmExport(accountID) }

// MarkFirstStatement records that the wallet's earliest statement is its first.
func (a *App) MarkFirstStatement(accountID string, statementID int64) error {
	return a.core.MarkFirstStatement(accountID, statementID)
}

// MarkNothingOlder records that the bank has nothing older than the earliest statement.
func (a *App) MarkNothingOlder(accountID string, statementID int64) error {
	return a.core.MarkNothingOlder(accountID, statementID)
}

// ResumeBackfill removes the mark that stopped the backfill guide.
func (a *App) ResumeBackfill(accountID string) error { return a.core.ResumeBackfill(accountID) }

// MarkUnavailable records that a missing period can't be had from the bank.
func (a *App) MarkUnavailable(accountID, from, to string) error {
	return a.core.MarkUnavailable(accountID, from, to)
}

// UnmarkUnavailable removes that mark from a missing period.
func (a *App) UnmarkUnavailable(accountID, from, to string) error {
	return a.core.UnmarkUnavailable(accountID, from, to)
}
