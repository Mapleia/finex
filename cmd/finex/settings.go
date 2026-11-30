//go:build windows

package main

// BackupDir is the folder that holds the database backups.
func (a *App) BackupDir() string { return a.core.BackupDir() }

// StartOver backs the ledger up, empties it, and returns the backup's path.
func (a *App) StartOver() (string, error) { return a.core.StartOver() }
