package statement

import (
	"errors"
	"testing"
)

// stub returns a parser with the given id that always reports conf.
func stub(id string, conf Confidence, reject string) Parser {
	return Parser{
		ID:     id,
		Detect: func(File) Confidence { return conf },
		Reject: func(File) string { return reject },
	}
}

func TestDetectPicksHighest(t *testing.T) {
	var r Registry
	r.Add(stub("a", Name, ""))
	r.Add(stub("b", Content, ""))

	p, conf, err := r.Detect(File{})
	if err != nil {
		t.Fatal(err)
	}
	if p.ID != "b" || conf != Content {
		t.Errorf("got %s/%d, want b/%d", p.ID, conf, Content)
	}
}

func TestDetectTieIsAmbiguous(t *testing.T) {
	var r Registry
	r.Add(stub("a", Content, ""))
	r.Add(stub("b", Content, ""))

	if _, _, err := r.Detect(File{}); !errors.Is(err, ErrAmbiguous) {
		t.Errorf("err = %v, want ErrAmbiguous", err)
	}
}

func TestDetectNoneUsesRejectHint(t *testing.T) {
	var r Registry
	r.Add(stub("a", None, ""))
	r.Add(stub("b", None, "use balance statements"))

	_, _, err := r.Detect(File{})
	var ue *UnsupportedError
	if !errors.As(err, &ue) {
		t.Fatalf("err = %v, want *UnsupportedError", err)
	}
	if ue.Hint != "use balance statements" {
		t.Errorf("Hint = %q", ue.Hint)
	}
}

func TestAddDuplicatePanics(t *testing.T) {
	var r Registry
	r.Add(stub("a", None, ""))
	defer func() {
		if recover() == nil {
			t.Error("Add of a duplicate ID did not panic")
		}
	}()
	r.Add(stub("a", None, ""))
}

func TestNewFileMemoizesText(t *testing.T) {
	calls := 0
	f := NewFile("x.pdf", nil, func([]byte, string) (string, error) {
		calls++
		return "text", nil
	})

	f.Text("-raw")
	f.Text("-raw")
	if calls != 1 {
		t.Errorf("after two -raw calls: %d extractions, want 1", calls)
	}
	f.Text("-table")
	if calls != 2 {
		t.Errorf("after -table: %d extractions, want 2", calls)
	}
}

func TestTextWithoutExtractorFails(t *testing.T) {
	if _, err := NewFile("x.pdf", nil, nil).Text("-raw"); err == nil {
		t.Error("want an error when no PDF extractor is set")
	}
}
