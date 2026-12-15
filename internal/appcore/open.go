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

// ListedTarget returns what to open for the files-list entry with that ID.
func (c *Core) ListedTarget(id string) (OpenTarget, error) {
	var src source
	var sha string
	if err := callErr(c, "open listed file", func() error {
		_, e := c.entryByID(id)
		if err := listed(e); err != nil {
			return err
		}
		src, sha = e.src, e.view.SHA
		return nil
	}); err != nil {
		return OpenTarget{}, err
	}
	return c.openTarget(src, sha)
}

// StoredTarget returns what to open for the ingested file with that SHA.
func (c *Core) StoredTarget(sha string) (OpenTarget, error) {
	src, err := call(c, "open stored file", func() (source, error) {
		f, ok, err := c.led.FileBySHA(sha)
		if err == nil && (!ok || sha == "") {
			err = errors.New("This file isn't in the ledger any more.")
		}
		return source{f.Path, f.Entry}, err
	})
	if err != nil {
		return OpenTarget{}, err
	}
	return c.openTarget(src, sha)
}

// openTarget checks that the file at src still has an extension finex reads
// and the bytes finex read, whose SHA is sha, and returns what to open. It
// reads the file, so the caller must not hold c.mu.
func (c *Core) openTarget(src source, sha string) (OpenTarget, error) {
	t := OpenTarget{Path: src.path, Select: src.entry != ""}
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
	case sha == "":
		return OpenTarget{}, errors.New("finex couldn't read this file.")
	}
	it := pick(c.intake(t.Path), src)
	if it.err != "" {
		return OpenTarget{}, errors.New(it.err)
	}
	if ledger.FileSHA(it.data) != sha {
		return OpenTarget{}, fmt.Errorf("The file at %s has changed since finex read it.", t.Path)
	}
	return t, nil
}
