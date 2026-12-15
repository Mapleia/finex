package parsers

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"finex/internal/parsers/parsertest"
	"finex/internal/statement"
)

// owners maps each parser package directory to the ID of the parser that must
// claim its fixtures.
var owners = map[string]string{
	"amexpdf":      "amex-pdf",
	"rbcchequing":  "rbc-chequing-pdf",
	"rbcqbo":       "rbc-chequing-qbo",
	"rbcvisa":      "rbc-visa-pdf",
	"simplii":      "simplii-bank-pdf",
	"simpliivisa":  "simplii-visa-pdf",
	"wise":         "wise-balance-csv",
	"wscash":       "wealthsimple-cash-pdf",
	"wsactivities": "wealthsimple-activities-csv",
}

// rejects are fixtures no parser may claim; the registry must refuse them.
var rejects = map[string]bool{
	"wise/testdata/transaction-history.csv": true,
}

// fixtureFile builds the statement.File for one testdata file. Extracted PDF
// text (*.txt, *.table.txt) is served as a PDF whose -raw and -table text come
// from the file's stem; any other file is passed through as bytes.
func fixtureFile(t *testing.T, dir, name string) (statement.File, bool) {
	t.Helper()
	if !strings.HasSuffix(name, ".txt") {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return statement.NewFile(name, data, nil), true
	}
	stem := strings.TrimSuffix(strings.TrimSuffix(name, ".txt"), ".table")
	if strings.HasSuffix(name, ".table.txt") {
		// The -raw twin of a table fixture is optional; one file stands for the PDF.
		if _, err := os.Stat(filepath.Join(dir, stem+".txt")); err == nil {
			return statement.File{}, false
		}
	}
	return parsertest.PDFWith(stem+".pdf", func(mode string) (string, error) {
		file := stem + ".txt"
		switch mode {
		case "-raw":
		case "-table":
			file = stem + ".table.txt"
		default:
			return "", errors.New("unexpected pdftotext mode " + mode)
		}
		b, err := os.ReadFile(filepath.Join(dir, file))
		return string(b), err
	}), true
}

func TestEachFixtureHasOneParser(t *testing.T) {
	reg := Registry()
	dirs, err := filepath.Glob("*/testdata")
	if err != nil {
		t.Fatal(err)
	}
	if len(dirs) < len(owners) {
		t.Fatalf("found %d testdata folders, want at least %d", len(dirs), len(owners))
	}
	seen := 0
	for _, td := range dirs {
		pkg := filepath.Dir(td)
		id, ok := owners[pkg]
		if !ok {
			t.Errorf("%s has testdata but no entry in owners", pkg)
			continue
		}
		if _, ok := reg.ByID(id); !ok {
			t.Errorf("%s: parser %q is not registered", pkg, id)
		}
		entries, err := os.ReadDir(td)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			f, ok := fixtureFile(t, td, e.Name())
			if !ok {
				continue
			}
			seen++
			label := pkg + "/testdata/" + e.Name()
			if rejects[label] {
				if _, _, err := reg.Detect(f); err == nil {
					t.Errorf("%s: registry claimed a file it must refuse", label)
				} else if u := new(statement.UnsupportedError); !errors.As(err, &u) {
					t.Errorf("%s: got %v, want *statement.UnsupportedError", label, err)
				}
				for _, p := range reg.All() {
					if c := p.Detect(f); c != statement.None {
						t.Errorf("%s: %s claims a rejected file at %v", label, p.ID, c)
					}
				}
				continue
			}
			for _, p := range reg.All() {
				want := statement.None
				if p.ID == id {
					want = statement.Content
				}
				if got := p.Detect(f); got != want {
					t.Errorf("%s: %s detects %v, want %v", label, p.ID, got, want)
				}
			}
			got, _, err := reg.Detect(f)
			if err != nil || got.ID != id {
				t.Errorf("%s: registry gave %q, %v; want %q", label, got.ID, err, id)
				continue
			}
			// AccountDraft takes a statement's Kind as is, so it must be one the parser declares.
			sts, _ := got.Parse(f) // some fixtures are refusals; they have no statements to check
			for _, st := range sts {
				if !slices.Contains(got.Kinds, st.Kind) {
					t.Errorf("%s: statement kind %v is not in %s's Kinds %v", label, st.Kind, id, got.Kinds)
				}
			}
		}
	}
	if seen == 0 {
		t.Fatal("no fixtures were checked")
	}
	for label := range rejects {
		if _, err := os.Stat(filepath.FromSlash(label)); err != nil {
			t.Errorf("reject fixture %s is missing: %v", label, err)
		}
	}
}

// TestParserInfo pins each parser's proof level and account kinds: nothing
// else fails when one is wrong. It also checks that every parser has a row.
func TestParserInfo(t *testing.T) {
	want := map[string]struct {
		proof statement.Proof
		kinds []statement.Kind
	}{
		"amex-pdf":                    {statement.ProofStatement, []statement.Kind{statement.Credit}},
		"rbc-chequing-pdf":            {statement.ProofStatement, []statement.Kind{statement.Chequing, statement.Savings}},
		"rbc-chequing-qbo":            {statement.ProofFinal, []statement.Kind{statement.Chequing}},
		"rbc-visa-pdf":                {statement.ProofStatement, []statement.Kind{statement.Credit}},
		"simplii-bank-pdf":            {statement.ProofRunning, []statement.Kind{statement.Chequing, statement.Savings}},
		"simplii-visa-pdf":            {statement.ProofStatement, []statement.Kind{statement.Credit}},
		"wise-balance-csv":            {statement.ProofRunning, []statement.Kind{statement.Multicurrency}},
		"wealthsimple-activities-csv": {statement.ProofNone, []statement.Kind{statement.Investment}},
		"wealthsimple-cash-pdf":       {statement.ProofRunning, []statement.Kind{statement.Chequing}},
	}
	all := Registry().All()
	if len(all) != len(want) {
		t.Fatalf("Registry has %d parsers, want %d", len(all), len(want))
	}
	for _, p := range all {
		w, ok := want[p.ID]
		if !ok || p.Proof != w.proof || !slices.Equal(p.Kinds, w.kinds) {
			t.Errorf("%s: proof %v, kinds %v; want %v, %v (row found: %v)", p.ID, p.Proof, p.Kinds, w.proof, w.kinds, ok)
		}
	}
}
