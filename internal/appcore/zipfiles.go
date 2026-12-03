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
// dropped zip. err is set when it can't be prepared.
type intake struct {
	id   string // the entry's stored ID when the list is restored; else "" for a new one
	name string // shown on the card
	file string // handed to the parsers, which read hints from it
	data []byte
	src  source
	err  string
}

// intake reads the path; a .zip is opened in memory and gives one item per
// file in it, in entry order.
func (c *Core) intake(p string) []intake {
	base := filepath.Base(p)
	isZip := strings.EqualFold(filepath.Ext(p), ".zip")
	// A zip can't unpack smaller than it is, so one over the limit is refused unread.
	if info, err := os.Stat(p); isZip && err == nil && info.Size() > maxZipBytes {
		return []intake{{name: base, src: source{path: p}, err: msgZipTooLarge}}
	}
	data, err := c.readFile(p)
	if err != nil {
		return []intake{{name: base, src: source{path: p}, err: err.Error()}}
	}
	if !isZip {
		return []intake{{name: base, file: base, data: data, src: source{path: p}}}
	}
	return c.unzip(p, base, data)
}

// unzip lists the files of the zip at p, whose bytes are data. Folders are flattened; folders,
// __MACOSX content and dot-files are skipped. A zip that is corrupt, has too
// many entries or unpacks too large gives one error item named after the zip.
func (c *Core) unzip(p, zipName string, data []byte) []intake {
	bad := func(msg string) []intake { return []intake{{name: zipName, src: source{path: p}, err: msg}} }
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
		src := source{p, f.Name}
		it := intake{name: src.name(), file: base, src: src}
		if strings.EqualFold(path.Ext(base), ".zip") {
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

// reintake reads s again for a retry; name is what the entry is called now.
// Whatever goes wrong comes back as the item's err, under that name.
func (c *Core) reintake(s source, name string) intake {
	return pick(c.intake(s.path), s, name)
}

// pick returns the item read from s out of items, what intake gave for s's
// path, or an error item named name.
func pick(items []intake, s source, name string) intake {
	for _, it := range items {
		if it.src == s {
			return it
		}
	}
	bad := func(msg string) intake { return intake{name: name, src: s, err: msg} }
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
