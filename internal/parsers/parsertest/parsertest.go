// Package parsertest holds helpers shared by the parser packages' tests.
// Import it only from _test.go files.
package parsertest

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"finex/internal/money"
	"finex/internal/pdftext"
	"finex/internal/reconcile"
	"finex/internal/statement"
)

// Date returns y-m-d at UTC midnight, the form parsers produce.
func Date(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// PDFWith builds a PDF-looking File whose text for each pdftotext mode comes
// from text.
func PDFWith(name string, text func(mode string) (string, error)) statement.File {
	return statement.NewFile(name, []byte("%PDF-1.4 synthetic"), func(_ []byte, mode string) (string, error) {
		return text(mode)
	})
}

// PDF builds a PDF-looking File whose text for each mode ("-raw", "-table") is
// in text. A mode not in text is an error.
func PDF(name string, text map[string]string) statement.File {
	return PDFWith(name, func(mode string) (string, error) {
		s, ok := text[mode]
		if !ok {
			return "", errors.New("unexpected mode " + mode)
		}
		return s, nil
	})
}

// ParseOne parses f and requires exactly one statement.
func ParseOne(t *testing.T, p statement.Parser, f statement.File) statement.Statement {
	t.Helper()
	sts, err := p.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(sts) != 1 {
		t.Fatalf("got %d statements, want 1", len(sts))
	}
	return sts[0]
}

// ClosingFromRows returns the closing balance the rows imply: the opening
// balance plus the net of all rows.
func ClosingFromRows(st statement.Statement) money.Minor {
	return *st.Opening + st.RowsSum()
}

// skipper is the part of *testing.T that Samples uses.
type skipper interface {
	Helper()
	Skip(args ...any)
	Fatal(args ...any)
}

// Sample is one real statement file from FINEX_PRIVATE_SAMPLES.
type Sample struct {
	Name string // base file name, the only thing a test may print
	File statement.File
	Data []byte
}

// Samples returns the files matching glob in FINEX_PRIVATE_SAMPLES/pkg. When
// pdf is true each File extracts text with the real pdftotext. It skips the
// test when FINEX_PRIVATE_SAMPLES, the files or (if pdf) pdftotext are missing,
// but fails it when FINEX_PDFTOTEXT is set to a path that does not exist.
func Samples(t skipper, pkg, glob string, pdf bool) []Sample {
	t.Helper()
	dir := os.Getenv("FINEX_PRIVATE_SAMPLES")
	if dir == "" {
		t.Skip("FINEX_PRIVATE_SAMPLES not set")
	}
	paths, _ := filepath.Glob(filepath.Join(dir, pkg, glob))
	if len(paths) == 0 {
		t.Skip("no " + pkg + " samples")
	}
	var extract func([]byte, string) (string, error)
	if pdf {
		exe, err := pdftext.Find(os.Getenv, "")
		if err != nil {
			if os.Getenv("FINEX_PDFTOTEXT") != "" {
				t.Fatal(err)
				return nil
			}
			t.Skip(err)
			return nil
		}
		x := pdftext.Extract(exe)
		extract = func(data []byte, mode string) (string, error) { return x(context.Background(), data, mode) }
	}
	var out []Sample
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
			return nil
		}
		name := filepath.Base(path)
		out = append(out, Sample{name, statement.NewFile(name, data, extract), data})
	}
	return out
}

// MustParse checks that p detects s with Content confidence and parses it to
// at least one statement. A failure names the file only, never the parse
// error, which may quote statement lines; the result is then nil.
func MustParse(t *testing.T, p statement.Parser, s Sample) []statement.Statement {
	t.Helper()
	if c := p.Detect(s.File); c != statement.Content {
		t.Errorf("%s: detect %v, want Content", s.Name, c)
	}
	sts, err := p.Parse(s.File)
	var cp *pdftext.CopyProtectedError
	if errors.As(err, &cp) {
		// This message holds no statement data.
		t.Errorf("%s: %v", s.Name, err)
		return nil
	}
	if err != nil {
		t.Errorf("%s: parse failed", s.Name)
		return nil
	}
	if len(sts) == 0 {
		t.Errorf("%s: no statements", s.Name)
	}
	return sts
}

// Named is a statement and the file it came from.
type Named struct {
	Name      string
	Statement statement.Statement
}

// reporter is the part of *testing.T that Chain uses.
type reporter interface {
	Helper()
	Errorf(format string, args ...any)
}

// Chain sorts all by period start, in place, and reports each statement whose
// opening balance is not the one before its closing balance, by file name. It
// also reports each adjacent pair reconcile.Chain would skip (overlapping
// periods or a missing balance), so a parse that broke one period or balance
// cannot pass unnoticed.
func Chain(t reporter, all []Named) {
	t.Helper()
	sort.Slice(all, func(i, j int) bool { return all[i].Statement.From.Before(all[j].Statement.From) })
	links := make([]reconcile.Link, len(all))
	for i, n := range all {
		st := n.Statement
		links[i] = reconcile.Link{From: st.From, To: st.To, Opening: st.Opening, Closing: st.Closing}
	}
	for i := 1; i < len(links); i++ {
		if !reconcile.Comparable(links[i-1], links[i]) {
			t.Errorf("%s and %s were not compared: their periods overlap or a balance is missing", all[i-1].Name, all[i].Name)
		}
	}
	for _, b := range reconcile.Chain(links) {
		t.Errorf("%s does not chain to %s", all[b.Index-1].Name, all[b.Index].Name)
	}
}

// ChainRuns chains each run of back-to-back statements, for a sample folder
// that may skip months: a statement starting after the day following the
// previous one's end starts a new run. It sorts all by period start, in place.
func ChainRuns(t reporter, all []Named) {
	t.Helper()
	sort.Slice(all, func(i, j int) bool { return all[i].Statement.From.Before(all[j].Statement.From) })
	start := 0
	for i := 1; i <= len(all); i++ {
		if i == len(all) || all[i].Statement.From.After(all[i-1].Statement.To.AddDate(0, 0, 1)) {
			Chain(t, all[start:i])
			start = i
		}
	}
}
