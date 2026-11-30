package appcore

import (
	"os"
	"path/filepath"
)

// BackupDir is the folder that holds the database backups, for the page's
// confirm text.
func (c *Core) BackupDir() string { return filepath.Join(c.cfg.DataDir, "backups") }

// StartOver backs the ledger up to backups\finex-reset-<timestamp>.db, checks
// that the copy reads, and then replaces the ledger with an empty one. It
// returns the backup's path. The debug-log setting survives. If the backup
// fails nothing is removed.
func (c *Core) StartOver() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ready(); err != nil {
		return "", err
	}
	backup, err := c.led.BackupReset(c.BackupDir(), c.cfg.Now())
	if err != nil {
		return "", c.fail("start over backup", err)
	}
	debug, err := c.led.Setting(debugLogKey)
	if err != nil {
		return "", c.fail("start over setting", err)
	}
	if err := c.led.Close(); err != nil {
		c.reopen()
		return "", c.fail("start over close", err)
	}
	c.led = nil
	db := filepath.Join(c.cfg.DataDir, "finex.db")
	if err := os.Remove(db); err != nil && !os.IsNotExist(err) {
		c.reopen() // finex.db is intact and the backup exists
		return "", c.fail("start over remove", err)
	}
	// The lists describe the old ledger, whatever happens next.
	c.files = nil
	c.exports = map[string]*walletsExport{}
	// The sidecar files belong to the removed database; a stale one would be
	// replayed into the new file.
	for _, ext := range []string{"-wal", "-shm"} {
		if err := os.Remove(db + ext); err != nil && !os.IsNotExist(err) {
			return "", c.failClosed("start over remove", err)
		}
	}
	if err := c.open(); err != nil {
		return "", c.failClosed("start over reopen", err)
	}
	if err := c.led.SetSetting(debugLogKey, debug); err != nil {
		return "", c.fail("start over setting", err)
	}
	return backup, nil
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
