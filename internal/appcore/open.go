package appcore

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"finex/internal/ledger"
)

// StatementExts are the extensions of the files finex reads, apart from .zip.
// The file dialog offers them, the statement folder is searched for them, and
// only they are opened.
var StatementExts = []string{".pdf", ".csv", ".qbo", ".xlsx"}

// hasExt reports whether name's extension is one of exts, ignoring case.
func hasExt(name string, exts ...string) bool {
	return slices.Contains(exts, strings.ToLower(filepath.Ext(name)))
}

// OpenTarget is what the shell opens for a statement's file: the file itself,
// or the zip that holds it, selected in its folder.
type OpenTarget struct {
	Path   string
	Select bool
}

// located is where a file was read from and the SHA it had then.
type located struct {
	src source
	sha string
}

// ListedTarget returns what to open for the files-list entry with that ID.
func (c *Core) ListedTarget(id string) (OpenTarget, error) {
	at, err := call(c, "open listed file", func() (located, error) {
		_, e := c.entryByID(id)
		if err := listed(e); err != nil {
			return located{}, err
		}
		return located{e.src, e.view.SHA}, nil
	})
	if err != nil {
		return OpenTarget{}, err
	}
	return c.openTarget(at)
}

// StoredTarget returns what to open for the ingested file with that SHA.
func (c *Core) StoredTarget(sha string) (OpenTarget, error) {
	at, err := call(c, "open stored file", func() (located, error) {
		f, ok, err := c.led.FileBySHA(sha)
		if err == nil && (!ok || sha == "") {
			err = errors.New("This file isn't in the ledger any more.")
		}
		return located{source{f.Path, f.Entry}, sha}, err
	})
	if err != nil {
		return OpenTarget{}, err
	}
	return c.openTarget(at)
}

// openTarget checks that the file at still has an extension finex reads and
// the bytes finex read, and returns what to open. It reads the file, so the
// caller must not hold c.mu.
func (c *Core) openTarget(at located) (OpenTarget, error) {
	t := OpenTarget{Path: at.src.path, Select: at.src.entry != ""}
	exts := StatementExts
	if t.Select {
		exts = []string{".zip"}
	}
	switch _, err := os.Stat(t.Path); {
	case t.Path == "":
		return OpenTarget{}, errors.New("finex didn't keep where this file was.")
	case !hasExt(t.Path, exts...):
		return OpenTarget{}, errors.New("finex can't open this type of file.")
	case errors.Is(err, fs.ErrNotExist):
		return OpenTarget{}, fmt.Errorf("This file isn't at %s any more.", t.Path)
	case at.sha == "":
		return OpenTarget{}, errors.New("finex couldn't read this file.")
	}
	it := pick(c.intake(t.Path), at.src)
	if it.err != "" {
		return OpenTarget{}, errors.New(it.err)
	}
	if ledger.FileSHA(it.data) != at.sha {
		return OpenTarget{}, fmt.Errorf("The file at %s has changed since finex read it.", t.Path)
	}
	return t, nil
}
