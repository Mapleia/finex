package ledger

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// PendingFile is one entry of the files screen's list, as stored so the list
// survives a restart: where the file is, not what it holds.
type PendingFile struct {
	ID     string
	Path   string
	Entry  string // the file's name inside the zip at Path; "" for a plain file
	Folder bool   // the file came from the statement folder
	Edits  []PendingEdit
}

// PendingEdit is the user's account pick and period for one statement of a
// pending file. From and To are YYYY-MM-DD or "".
type PendingEdit struct {
	Index               int
	AccountID, From, To string
}

// SavePendingFiles replaces the stored list with fs, in order. It refuses an
// entry with a blank ID or Path, and then stores nothing.
func (l *Ledger) SavePendingFiles(fs []PendingFile) error {
	tx, err := l.begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM pending_files`); err != nil {
		return err
	}
	for _, f := range fs {
		if strings.TrimSpace(f.ID) == "" || strings.TrimSpace(f.Path) == "" {
			return fmt.Errorf("pending file %q has no ID or no path", f.ID)
		}
		edits, _ := json.Marshal(f.Edits)
		if _, err := tx.Exec(`INSERT INTO pending_files (id, path, entry, folder, edits) VALUES (?, ?, ?, ?, ?)`,
			f.ID, f.Path, f.Entry, f.Folder, string(edits)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// PendingFiles returns the stored list, in order. A row whose edits can't be
// read comes back without them, so one bad cell can't lose the whole list.
func (l *Ledger) PendingFiles() ([]PendingFile, error) {
	return queryAll(l.q(), `SELECT id, path, entry, folder, edits FROM pending_files ORDER BY position`, func(s scanner) (PendingFile, error) {
		var f PendingFile
		var edits string
		if err := s.Scan(&f.ID, &f.Path, &f.Entry, &f.Folder, &edits); err != nil {
			return f, err
		}
		if json.Unmarshal([]byte(edits), &f.Edits) != nil {
			f.Edits = nil
		}
		return f, nil
	})
}

// DeletePendingFile removes the entry with that ID. An ID not stored is not
// an error: the entry's save may have failed. A blank ID is refused.
func (l *Ledger) DeletePendingFile(id string) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("pending file ID is empty")
	}
	_, err := l.q().Exec(`DELETE FROM pending_files WHERE id=?`, id)
	return err
}
