package ledger

import (
	"errors"
	"slices"
	"strings"
)

// FolderSetting is the settings key of the statement folder's path; missing
// or "" means off.
const FolderSetting = "statement_folder"

// SetFolder makes path the statement folder, in one transaction. present
// names the files in it now, which wait for the user however clean they are;
// it replaces the earlier names. Names are stored as given, so the caller
// folds their letter case, here and when it looks one up in FolderPresent.
// Files remembered as unrecognised are forgotten, so they can be tried again.
// An empty path with no names turns the folder off; a blank path otherwise, or
// a blank name, is refused.
func (l *Ledger) SetFolder(path string, present []string) error {
	if strings.TrimSpace(path) == "" && (path != "" || len(present) > 0) {
		return errors.New("statement folder has no path")
	}
	if slices.ContainsFunc(present, func(name string) bool { return strings.TrimSpace(name) == "" }) {
		return errors.New("a file in the statement folder has no name")
	}
	return l.Atomic(func(l *Ledger) error {
		if err := l.SetSetting(FolderSetting, path); err != nil {
			return err
		}
		if _, err := l.q().Exec(`DELETE FROM folder_present`); err != nil {
			return err
		}
		for _, name := range present {
			if _, err := l.q().Exec(`INSERT INTO folder_present (name) VALUES (?)`, name); err != nil {
				return err
			}
		}
		_, err := l.q().Exec(`DELETE FROM folder_files WHERE recognised = 0`)
		return err
	})
}

// FolderPresent returns the names of the files that were in the statement
// folder when it was chosen, as SetFolder was given them.
func (l *Ledger) FolderPresent() (map[string]bool, error) {
	return queryMap(l.q(), `SELECT name FROM folder_present`, func(s scanner) (name string, _ bool, err error) {
		err = s.Scan(&name)
		return name, true, err
	})
}

// FolderFiles maps the SHA of every file picked up from the statement folder
// to whether finex recognised it.
func (l *Ledger) FolderFiles() (map[string]bool, error) {
	return queryMap(l.q(), `SELECT sha, recognised FROM folder_files`, func(s scanner) (sha string, recognised bool, err error) {
		err = s.Scan(&sha, &recognised)
		return sha, recognised, err
	})
}

// RememberFolderFile records a file picked up from the statement folder,
// replacing what was recorded for that SHA. A blank sha or name is refused.
func (l *Ledger) RememberFolderFile(sha, name string, recognised bool) error {
	if strings.TrimSpace(sha) == "" || strings.TrimSpace(name) == "" {
		return errors.New("folder file has no SHA or no name")
	}
	_, err := l.q().Exec(`INSERT INTO folder_files (sha, name, recognised) VALUES (?, ?, ?)
		ON CONFLICT (sha) DO UPDATE SET name=excluded.name, recognised=excluded.recognised`, sha, name, recognised)
	return err
}
