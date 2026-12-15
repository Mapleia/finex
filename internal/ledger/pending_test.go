package ledger

import (
	"reflect"
	"testing"
)

func mustPendingFiles(t *testing.T, l *Ledger) []PendingFile {
	t.Helper()
	fs, err := l.PendingFiles()
	if err != nil {
		t.Fatal(err)
	}
	return fs
}

func TestPendingFilesRoundTrip(t *testing.T) {
	l := openTemp(t)
	if got := mustPendingFiles(t, l); len(got) != 0 {
		t.Fatalf("new ledger: %+v, want none", got)
	}
	want := []PendingFile{
		{ID: "f2", Path: `C:\in\b.pdf`},
		{ID: "f1", Path: `C:\in\all.zip`, Entry: "jan/a.csv", Folder: true,
			Edits: []PendingEdit{{Index: 0, AccountID: "chq", From: "2024-01-01", To: "2024-01-31"}}},
	}
	if err := l.SavePendingFiles(want); err != nil {
		t.Fatal(err)
	}
	if got := mustPendingFiles(t, l); !reflect.DeepEqual(got, want) {
		t.Fatalf("PendingFiles = %+v, want %+v in that order", got, want)
	}
	// A save replaces the whole list.
	if err := l.SavePendingFiles(want[1:]); err != nil {
		t.Fatal(err)
	}
	if got := mustPendingFiles(t, l); !reflect.DeepEqual(got, want[1:]) {
		t.Fatalf("after a second save: %+v, want %+v", got, want[1:])
	}
	if err := l.DeletePendingFile("f1"); err != nil {
		t.Fatal(err)
	}
	if got := mustPendingFiles(t, l); len(got) != 0 {
		t.Fatalf("after delete: %+v, want none", got)
	}
	if err := l.DeletePendingFile("f1"); err != nil {
		t.Errorf("deleting an ID not stored: %v, want nil", err)
	}
}

func TestPendingFilesRejectEmpty(t *testing.T) {
	l := openTemp(t)
	keep := []PendingFile{{ID: "f1", Path: `C:\in\a.pdf`}}
	if err := l.SavePendingFiles(keep); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []PendingFile{{Path: `C:\in\b.pdf`}, {ID: " ", Path: `C:\in\b.pdf`}, {ID: "f2"}} {
		if err := l.SavePendingFiles([]PendingFile{bad}); err == nil {
			t.Errorf("SavePendingFiles(%+v): no error", bad)
		}
	}
	if err := l.DeletePendingFile(""); err == nil {
		t.Error(`DeletePendingFile(""): no error`)
	}
	if got := mustPendingFiles(t, l); !reflect.DeepEqual(got, keep) {
		t.Errorf("after refused calls: %+v, want %+v", got, keep)
	}
}

// A row whose edits can't be read keeps its place, without its edits.
func TestPendingFilesBadEdits(t *testing.T) {
	l := openTemp(t)
	want := []PendingFile{
		{ID: "f1", Path: `C:\in\a.pdf`, Edits: []PendingEdit{{Index: 0, AccountID: "chq"}}},
		{ID: "f2", Path: `C:\in\b.pdf`},
	}
	if err := l.SavePendingFiles(want); err != nil {
		t.Fatal(err)
	}
	if _, err := l.q().Exec(`UPDATE pending_files SET edits = 'not json' WHERE id = 'f1'`); err != nil {
		t.Fatal(err)
	}
	want[0].Edits = nil
	if got := mustPendingFiles(t, l); !reflect.DeepEqual(got, want) {
		t.Errorf("PendingFiles = %+v, want %+v", got, want)
	}
}
