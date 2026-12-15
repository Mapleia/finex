package ledger

import (
	"reflect"
	"testing"
)

// wantFolder fails the test unless the stored folder state is exactly this.
func wantFolder(t *testing.T, l *Ledger, path string, present, files map[string]bool) {
	t.Helper()
	if got, err := l.Setting(FolderSetting); err != nil || got != path {
		t.Errorf("folder = %q, %v; want %q", got, err, path)
	}
	if got, err := l.FolderPresent(); err != nil || !reflect.DeepEqual(got, present) {
		t.Errorf("FolderPresent = %v, %v; want %v", got, err, present)
	}
	if got, err := l.FolderFiles(); err != nil || !reflect.DeepEqual(got, files) {
		t.Errorf("FolderFiles = %v, %v; want %v", got, err, files)
	}
}

func TestFolderState(t *testing.T) {
	l := openTemp(t)
	none := map[string]bool{}
	wantFolder(t, l, "", none, none)

	if err := l.SetFolder(`C:\in`, []string{"a.pdf", "b.csv"}); err != nil {
		t.Fatal(err)
	}
	remember := func(sha, name string, recognised bool) {
		t.Helper()
		if err := l.RememberFolderFile(sha, name, recognised); err != nil {
			t.Fatal(err)
		}
	}
	remember("s1", "a.pdf", false)
	remember("s1", "a.pdf", true) // an upgrade recognises it
	remember("s2", "b.csv", false)
	present, files := map[string]bool{"a.pdf": true, "b.csv": true}, map[string]bool{"s1": true, "s2": false}
	wantFolder(t, l, `C:\in`, present, files)

	// Refused calls store nothing.
	for _, f := range [][2]string{{"", "a.pdf"}, {" ", "a.pdf"}, {"s3", ""}, {"s3", " "}} {
		if err := l.RememberFolderFile(f[0], f[1], true); err == nil {
			t.Errorf("RememberFolderFile(%q, %q): no error", f[0], f[1])
		}
	}
	for _, f := range []struct {
		path    string
		present []string
	}{{`C:\other`, []string{"c.pdf", ""}}, {`C:\other`, []string{"c.pdf", " "}}, {"", []string{"c.pdf"}}, {" ", nil}} {
		if err := l.SetFolder(f.path, f.present); err == nil {
			t.Errorf("SetFolder(%q, %q): no error", f.path, f.present)
		}
		wantFolder(t, l, `C:\in`, present, files)
	}

	// Another folder replaces the names and forgets the unrecognised files.
	if err := l.SetFolder(`C:\other`, []string{"c.pdf"}); err != nil {
		t.Fatal(err)
	}
	wantFolder(t, l, `C:\other`, map[string]bool{"c.pdf": true}, map[string]bool{"s1": true})

	if err := l.SetFolder("", nil); err != nil {
		t.Fatal(err)
	}
	wantFolder(t, l, "", none, map[string]bool{"s1": true})
}
