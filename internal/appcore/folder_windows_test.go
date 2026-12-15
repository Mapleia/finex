package appcore

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// lockFile holds p open so that nothing else can open it, until the returned
// function runs.
func lockFile(t *testing.T, p string) (unlock func()) {
	t.Helper()
	name, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		t.Fatal(err)
	}
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	return func() { syscall.CloseHandle(h) }
}

// TestFolderUnreadableFile: a locked file is tried at every look, logged once,
// and taken when it opens.
func TestFolderUnreadableFile(t *testing.T) {
	c, rec, dir := folderCore(t, nil)
	c.Log.SetEnabled(true)
	unlock := lockFile(t, writeFile(t, dir, "a.pdf", "%PDF-fake-1"))
	lookTwice(c)
	lookTwice(c)
	if got := c.PendingFiles(); len(got) != 0 || len(rec.all()) != 0 {
		t.Errorf("list %+v, events %+v; want nothing while locked", got, rec.all())
	}
	unlock()
	c.lookFolder()
	wantCounts(t, rec, "1/0")
	logs, _ := filepath.Glob(filepath.Join(c.Log.Dir(), "*"))
	n := 0
	for _, p := range logs {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		n += strings.Count(string(data), "read file: ")
	}
	if n != 1 {
		t.Errorf("the log names the locked file %d times, want once", n)
	}
}

// TestFolderCopyOfLockedPresentFileWaits: finex can't compare the new file
// with one that was there at the choice, so the same size is enough to wait.
func TestFolderCopyOfLockedPresentFileWaits(t *testing.T) {
	c, _, dir := folderCore(t, map[string]string{"b.pdf": "%PDF-fake-1"})
	unlock := lockFile(t, filepath.Join(dir, "b.pdf"))
	defer unlock()
	writeFile(t, dir, "a.pdf", "%PDF-fake-1")
	lookTwice(c)
	wantWaits(t, c, "", 0)
}
