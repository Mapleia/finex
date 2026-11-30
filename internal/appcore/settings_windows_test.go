package appcore

import (
	"os"
	"path/filepath"
	"testing"
)

// Go opens files without FILE_SHARE_DELETE, so an open handle makes
// os.Remove of that file fail on Windows, with no seam needed.

func TestStartOverRemoveFails(t *testing.T) {
	c := startOverCore(t)
	if _, err := c.SaveAccount(wiseForm()); err != nil {
		t.Fatal(err)
	}
	c.AddFiles([]string{wiseFile})
	held, err := os.Open(filepath.Join(c.cfg.DataDir, "finex.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if _, err := c.StartOver(); err == nil {
		t.Fatal("StartOver succeeded although finex.db can't be removed")
	}
	if a, err := c.Accounts(); err != nil || len(a) != 1 {
		t.Errorf("Accounts() = %v, %v; want the account kept", a, err)
	}
	if len(c.PendingFiles()) == 0 {
		t.Error("the pending file was cleared although the ledger is intact")
	}
}

// A sidecar that can't be removed fails Start over after finex.db is gone:
// the ledger comes back empty, and the lists describing the old one are cleared.
func TestStartOverSidecarFailsClearsLists(t *testing.T) {
	c := startOverCore(t)
	c.AddFiles([]string{wiseFile})
	c.exports["wise-cad"] = &walletsExport{}
	held, err := os.Open(filepath.Join(c.cfg.DataDir, "finex.db-shm"))
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if _, err := c.StartOver(); err == nil {
		t.Fatal("StartOver succeeded although finex.db-shm can't be removed")
	}
	if n := len(c.PendingFiles()); n != 0 || len(c.exports) != 0 {
		t.Errorf("%d pending files, %d exports; want 0 and 0", n, len(c.exports))
	}
	if a, err := c.Accounts(); err != nil || len(a) != 0 {
		t.Errorf("Accounts() = %v, %v; want an empty, working ledger", a, err)
	}
}

// A reopen that fails leaves no closed handle behind, and the app says the
// ledger couldn't open, not that it is closing.
func TestReopenFailureDisablesApp(t *testing.T) {
	c := startOverCore(t)
	db := filepath.Join(c.cfg.DataDir, "finex.db")
	if err := c.led.Close(); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{db, db + "-wal", db + "-shm"} {
		if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(db, 0o755); err != nil { // a folder where the file belongs
		t.Fatal(err)
	}
	c.reopen()
	if c.led != nil {
		t.Error("c.led is set after a failed reopen")
	}
	if err := c.ready(); err == nil || err.Error() == "The app is closing." {
		t.Errorf("ready() = %v, want the reopen error", err)
	}
}
