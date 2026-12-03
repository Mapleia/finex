//go:build windows

package main

import "finex/internal/appcore"

// BackupDir is the folder that holds the database backups.
func (a *App) BackupDir() string { return a.core.BackupDir() }

// StartOver backs the ledger up, empties it, and returns the backup's path.
func (a *App) StartOver() (appcore.StartOverResult, error) { return a.core.StartOver() }
