//go:build windows

package main

import "finex/internal/appcore"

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
