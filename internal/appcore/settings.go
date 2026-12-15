package appcore

import (
	"fmt"
	"os"
	"path/filepath"

	"finex/internal/export"
)

// FormatView is one import format the page can offer.
type FormatView struct{ ID, Name string }

// ExportSettingsView is the stored export format and the ones to choose from.
type ExportSettingsView struct {
	Format  string // the stored format's ID; may be one no format has
	Formats []FormatView
}

// storedFormatID returns the stored export format ID, Spendee's when none is
// stored. The caller holds c.mu.
func (c *Core) storedFormatID() (string, error) {
	id, err := c.led.Setting(exportFormatKey)
	if id == "" {
		id = export.Spendee.ID
	}
	return id, err
}

// exportFormat returns the chosen format: Spendee when none is stored, an
// error naming a stored ID that no format has. The caller holds c.mu.
func (c *Core) exportFormat() (export.Format, error) {
	id, err := c.storedFormatID()
	if err != nil {
		return export.Format{}, err
	}
	f, ok := export.FormatByID(id)
	if !ok {
		return f, fmt.Errorf("the export format %q isn't known", id)
	}
	return f, nil
}

// ExportSettings returns the stored export format ID and every format. A
// stored ID no format has is returned as it is, not an error, so the page can
// show it and let the user pick a known one; builds still refuse it.
func (c *Core) ExportSettings() (ExportSettingsView, error) {
	return call(c, "export settings", func() (ExportSettingsView, error) {
		id, err := c.storedFormatID()
		if err != nil {
			return ExportSettingsView{}, err
		}
		v := ExportSettingsView{Format: id, Formats: []FormatView{}}
		for _, x := range export.Formats {
			v.Formats = append(v.Formats, FormatView{x.ID, x.Name})
		}
		return v, nil
	})
}

// SetExportFormat stores the format with the given ID. An ID no format has is
// refused.
func (c *Core) SetExportFormat(id string) error {
	return callErr(c, "set export format", func() error {
		if _, ok := export.FormatByID(id); !ok {
			return fmt.Errorf("the export format %q isn't known", id)
		}
		return c.led.SetSetting(exportFormatKey, id)
	})
}

// BackupDir is the folder that holds the database backups, for the page's
// confirm text.
func (c *Core) BackupDir() string { return filepath.Join(c.cfg.DataDir, "backups") }

// StartOverResult is what Start over did.
type StartOverResult struct {
	Backup string // the reset copy's path
	// Warning is "" or a sentence the page shows as a toast: the ledger is
	// empty, but the debug-log setting couldn't be written back. Start over is
	// the one write with a Warning: it deletes finex.db, which no transaction
	// can roll back, so every other write is all or nothing instead.
	Warning string
}

// StartOver backs the ledger up to backups\finex-reset-<timestamp>.db, checks
// that the copy reads, and then replaces the ledger with an empty one. It
// returns the backup's path. The debug-log setting survives; when writing it
// back fails, the reset still stands and the result carries a Warning. If the
// backup fails nothing is removed.
func (c *Core) StartOver() (StartOverResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ready(); err != nil {
		return StartOverResult{}, err
	}
	backup, err := c.led.BackupReset(c.BackupDir(), c.cfg.Now())
	if err != nil {
		return StartOverResult{}, c.fail("start over backup", err)
	}
	debug, err := c.led.Setting(debugLogKey)
	if err != nil {
		return StartOverResult{}, c.fail("start over setting", err)
	}
	if err := c.led.Close(); err != nil {
		c.reopen()
		return StartOverResult{}, c.fail("start over close", err)
	}
	c.led = nil
	db := filepath.Join(c.cfg.DataDir, "finex.db")
	if err := os.Remove(db); err != nil && !os.IsNotExist(err) {
		c.reopen() // finex.db is intact and the backup exists
		return StartOverResult{}, c.fail("start over remove", err)
	}
	// The lists describe the old ledger, whatever happens next.
	c.files = nil
	c.folder = &folderState{}
	c.showReading(false)
	c.exports = map[string]*walletsExport{}
	if c.watching == nil { // the stored list that couldn't be read is gone
		c.unwatched = false
		c.watch()
	}
	// The sidecar files belong to the removed database; a stale one would be
	// replayed into the new file.
	for _, ext := range []string{"-wal", "-shm"} {
		if err := os.Remove(db + ext); err != nil && !os.IsNotExist(err) {
			return StartOverResult{}, c.failClosed("start over remove", err)
		}
	}
	if err := c.open(); err != nil {
		return StartOverResult{}, c.failClosed("start over reopen", err)
	}
	c.boot.HideCommitted = false // the empty ledger has no such setting
	res := StartOverResult{Backup: backup}
	if err := c.setSetting(c.led, debugLogKey, debug); err != nil {
		res.Warning = "finex is empty, but the debug-log setting couldn't be restored: " + c.fail("start over setting", err).Error()
	}
	return res, nil
}

// reopen reopens finex.db after a failed Start over. If that fails too, no
// ledger handle is kept and every screen reports the error, as after a failed
// Boot. The caller holds c.mu.
func (c *Core) reopen() {
	if err := c.open(); err != nil {
		c.led = nil
		c.boot.Error = c.fail("start over reopen", err).Error()
	}
}

// failClosed is fail for a Start over that has already removed finex.db: the
// ledger is reopened empty if it can be, and the error says what's left.
func (c *Core) failClosed(step string, err error) error {
	c.reopen()
	return c.fail(step, err)
}
