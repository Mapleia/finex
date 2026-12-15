//go:build windows

package main

import (
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"finex/internal/appcore"
)

// BackupDir is the folder that holds the database backups.
func (a *App) BackupDir() string { return a.core.BackupDir() }

// StartOver backs the ledger up, empties it, and returns the backup's path.
func (a *App) StartOver() (appcore.StartOverResult, error) { return a.core.StartOver() }

// ExportSettings returns the chosen export format and every format.
func (a *App) ExportSettings() (appcore.ExportSettingsView, error) { return a.core.ExportSettings() }

// SetExportFormat stores the chosen export format.
func (a *App) SetExportFormat(id string) error { return a.core.SetExportFormat(id) }

// ResetExports forgets every export after backing the ledger up, and returns
// the backup's path.
func (a *App) ResetExports() (string, error) { return a.core.ResetExports() }

// DismissedTips returns the IDs of the tips the user has dismissed.
func (a *App) DismissedTips() ([]string, error) { return a.core.DismissedTips() }

// DismissTip records that the user dismissed the tip with the given ID.
func (a *App) DismissTip(id string) error { return a.core.DismissTip(id) }

// ResetTips makes every tip show again.
func (a *App) ResetTips() error { return a.core.ResetTips() }

// StatementFolder returns the folder finex picks statements up from.
func (a *App) StatementFolder() (appcore.FolderView, error) { return a.core.StatementFolder() }

// ChooseStatementFolder asks for that folder. Cancelling changes nothing.
func (a *App) ChooseStatementFolder() (appcore.FolderView, error) {
	path, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: "Choose the statement folder"})
	if err != nil {
		return appcore.FolderView{}, err
	}
	if path == "" { // cancelled
		return a.core.StatementFolder()
	}
	return a.core.SetStatementFolder(path)
}

// StopStatementFolder stops picking statements up from a folder.
func (a *App) StopStatementFolder() (appcore.FolderView, error) { return a.core.SetStatementFolder("") }

// SetFolderCommit sets whether statements that pass every check are committed
// without a click.
func (a *App) SetFolderCommit(on bool) error { return a.core.SetFolderCommit(on) }
