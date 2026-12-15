package appcore

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

const (
	maxZipEntries  = 500
	msgZipTooLarge = "The zip unpacks to more than 200 MB."
)

// maxZipBytes caps a zip's declared uncompressed total. A variable so tests can lower it.
var maxZipBytes int64 = 200 << 20

// source is where an item was read from: a path, and for a file inside a zip
// the entry's name in it.
type source struct{ path, entry string }

// name is what the card calls a file read from s: its base name, and for a
// zip entry "<zip> › <entry's base name>".
func (s source) name() string {
	base := filepath.Base(s.path)
	if s.entry == "" {
		return base
	}
	return base + " › " + path.Base(strings.ReplaceAll(s.entry, `\`, "/"))
}

// intake is one item AddFiles prepares: a dropped file or a file inside a
// dropped zip. The card calls it src.name(). err is set when it can't be
// prepared.
type intake struct {
	file string // handed to the parsers, which read hints from it
	data []byte
	src  source
	err  string
}

// intake reads the path; a .zip is opened in memory and gives one item per
// file in it, in entry order.
func (c *Core) intake(p string) []intake {
	data, msg := c.readSource(p, false)
	if msg != "" {
		return []intake{{src: source{path: p}, err: msg}}
	}
	return c.unpack(p, data)
}

// readSource reads the file at p, or says why it can't. quiet keeps a failed
// read out of the debug log.
func (c *Core) readSource(p string, quiet bool) ([]byte, string) {
	// A zip can't unpack smaller than it is, so one over the limit is refused unread.
	if info, err := os.Stat(p); hasExt(p, ".zip") && err == nil && info.Size() > maxZipBytes {
		return nil, msgZipTooLarge
	}
	data, err := c.readFile(p, quiet)
	if err != nil {
		return nil, err.Error()
	}
	return data, ""
}

// unpack returns the items in the file at p, whose bytes are data.
func (c *Core) unpack(p string, data []byte) []intake {
	if hasExt(p, ".zip") {
		return c.unzip(p, data)
	}
	return []intake{{file: filepath.Base(p), data: data, src: source{path: p}}}
}

// unzip lists the files of the zip at p, whose bytes are data. Folders are flattened; folders,
// __MACOSX content and dot-files are skipped. A zip that is corrupt, has too
// many entries or unpacks too large gives one error item named after the zip.
func (c *Core) unzip(p string, data []byte) []intake {
	bad := func(msg string) []intake { return []intake{{src: source{path: p}, err: msg}} }
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		first, _, _ := strings.Cut(err.Error(), "\n")
		return bad(c.fail("open zip", errors.New(first)).Error())
	}
	if len(r.File) > maxZipEntries {
		return bad("The zip holds more than 500 files.")
	}
	var total uint64
	for _, f := range r.File {
		// Checked before adding, so a huge declared size can't wrap the sum.
		if f.UncompressedSize64 > uint64(maxZipBytes) || total+f.UncompressedSize64 > uint64(maxZipBytes) {
			return bad(msgZipTooLarge)
		}
		total += f.UncompressedSize64
	}
	var items []intake
	for _, f := range r.File {
		n := strings.ReplaceAll(f.Name, `\`, "/")
		dirs, base := path.Split(n)
		if base == "" || !f.Mode().IsRegular() || strings.HasPrefix(base, ".") ||
			slices.Contains(strings.Split(dirs, "/"), "__MACOSX") {
			continue
		}
		it := intake{file: base, src: source{p, f.Name}}
		if hasExt(base, ".zip") {
			it.err = "A zip inside a zip isn't opened. Unzip it first."
		} else {
			it.data, it.err = c.zipEntry(f)
		}
		items = append(items, it)
	}
	if len(items) == 0 {
		return bad("The zip has no files to import.")
	}
	return items
}

// zipEntry reads f, never more than its declared size plus one byte. The
// zip reader errors when an entry unpacks past its declared size; the limit
// stops a bomb from being read whole first.
func (c *Core) zipEntry(f *zip.File) ([]byte, string) {
	rc, err := f.Open()
	if err != nil {
		return nil, c.fail("open zip entry", err).Error()
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, int64(f.UncompressedSize64)+1))
	if err != nil {
		return nil, c.fail("read zip entry", err).Error()
	}
	return data, ""
}

// pick returns the item read from s out of items, what intake gave for s's
// path, or an error item for s.
func pick(items []intake, s source) intake {
	for _, it := range items {
		if it.src == s {
			return it
		}
	}
	bad := func(msg string) intake { return intake{src: s, err: msg} }
	switch {
	case s.entry == "" && len(items) == 1:
		return items[0] // a zip that failed as a whole now holds one file
	case s.entry == "":
		return bad(fmt.Sprintf("This zip now holds %d files. Discard this entry and drop the zip again.", len(items)))
	case len(items) == 1 && items[0].src.entry == "":
		return bad(items[0].err) // the zip itself fails now
	}
	return bad("This file is no longer in the zip.")
}
