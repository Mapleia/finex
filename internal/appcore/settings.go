package appcore

import (
	"os"
	"path/filepath"
)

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
	c.exports = map[string]*walletsExport{}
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
