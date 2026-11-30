package appcore

import (
	"archive/zip"
	"bytes"
	"errors"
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

// intake is one item AddFiles prepares: a dropped file or a file inside a
// dropped zip. err is set when it can't be prepared.
type intake struct {
	name string // shown on the card
	file string // handed to the parsers, which read hints from it
	data []byte
	err  string
}

// intake reads the path; a .zip is opened in memory and gives one item per
// file in it, in entry order.
func (c *Core) intake(p string) []intake {
	base := filepath.Base(p)
	isZip := strings.EqualFold(filepath.Ext(p), ".zip")
	// A zip can't unpack smaller than it is, so one over the limit is refused unread.
	if info, err := os.Stat(p); isZip && err == nil && info.Size() > maxZipBytes {
		return []intake{{name: base, err: msgZipTooLarge}}
	}
	data, err := c.readFile(p)
	if err != nil {
		return []intake{{name: base, err: err.Error()}}
	}
	if !isZip {
		return []intake{{name: base, file: base, data: data}}
	}
	return c.unzip(base, data)
}

// unzip lists the files of the zip in data. Folders are flattened; folders,
// __MACOSX content and dot-files are skipped. A zip that is corrupt, has too
// many entries or unpacks too large gives one error item named after the zip.
func (c *Core) unzip(zipName string, data []byte) []intake {
	bad := func(msg string) []intake { return []intake{{name: zipName, err: msg}} }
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
		it := intake{name: zipName + " › " + base, file: base}
		switch {
		case strings.EqualFold(path.Ext(base), ".zip"):
			it.err = "A zip inside a zip isn't opened. Unzip it first."
		default:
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
	var buf bytes.Buffer
	buf.Grow(int(f.UncompressedSize64)) // within maxZipBytes, checked by unzip
	if _, err := io.Copy(&buf, io.LimitReader(rc, int64(f.UncompressedSize64)+1)); err != nil {
		return nil, c.fail("read zip entry", err).Error()
	}
	return buf.Bytes(), ""
}
