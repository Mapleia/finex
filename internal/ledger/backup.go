package ledger

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// backupsKept is how many backup files Backup leaves in the folder.
const backupsKept = 20

// Backup writes a consistent copy of the ledger to dir/finex-YYYYMMDD-HHMMSS.db
// (named from now in UTC) and deletes all but the newest 20 backups in dir. A
// second backup in the same second gets a "-001", "-002", ... suffix instead of
// overwriting or failing. It returns the new file's path.
func (l *Ledger) Backup(dir string, now time.Time) (string, error) {
	path, err := l.snapshot(dir, "finex-", now)
	if err != nil {
		return "", err
	}
	return path, pruneBackups(dir)
}

// BackupReset writes a copy of the ledger to dir/finex-reset-YYYYMMDD-HHMMSS.db
// for Start over, then checks that the copy opens, passes SQLite's quick check
// and reads, so a bad copy is an error before anything is emptied. Pruning never matches
// this name, so the copy stays until the user deletes it.
func (l *Ledger) BackupReset(dir string, now time.Time) (string, error) {
	return l.checkedSnapshot(dir, "finex-reset-", now)
}

// checkedSnapshot is snapshot followed by checkReadable; a copy that fails
// the check is removed.
func (l *Ledger) checkedSnapshot(dir, prefix string, now time.Time) (string, error) {
	path, err := l.snapshot(dir, prefix, now)
	if err != nil {
		return "", err
	}
	if err := checkReadable(path); err != nil {
		os.Remove(path)
		return "", fmt.Errorf("backup check: %w", err)
	}
	return path, nil
}

// BackupExportReset writes a copy of the ledger to
// dir/finex-before-export-reset-YYYYMMDD-HHMMSS.db before ResetExports, with
// the same check and keeping as BackupReset.
func (l *Ledger) BackupExportReset(dir string, now time.Time) (string, error) {
	return l.checkedSnapshot(dir, "finex-before-export-reset-", now)
}

// BackupRemoveFile writes a copy of the ledger to
// dir/finex-before-remove-file-YYYYMMDD-HHMMSS.db before RemoveFile, with the
// same check and keeping as BackupReset.
func (l *Ledger) BackupRemoveFile(dir string, now time.Time) (string, error) {
	return l.checkedSnapshot(dir, "finex-before-remove-file-", now)
}

// checkReadable opens the ledger copy at path, runs SQLite's quick integrity
// check over every table and index, and reads its accounts.
func checkReadable(path string) error {
	b, err := Open(path)
	if err != nil {
		return err
	}
	defer b.Close()
	var res string
	if err := b.db.QueryRow("PRAGMA quick_check").Scan(&res); err != nil {
		return err
	}
	if res != "ok" {
		return fmt.Errorf("integrity check: %s", res)
	}
	_, err = b.Accounts()
	return err
}

// snapshot writes a VACUUM INTO copy to dir/<prefix>YYYYMMDD-HHMMSS.db and
// returns its path.
func (l *Ledger) snapshot(dir, prefix string, now time.Time) (string, error) {
	if l.tx != nil {
		return "", errors.New("backup: can't run inside a transaction")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	stem := prefix + now.UTC().Format("20060102-150405")
	path := filepath.Join(dir, stem+".db")
	// The suffix is one more than the highest already in the folder, so a
	// pruned name is never reused (that would make a new backup sort as old).
	// ponytail: the suffix sorts correctly up to 999 backups in one second.
	if n := sameSecond(dir, stem); n > 0 {
		path = filepath.Join(dir, fmt.Sprintf("%s-%03d.db", stem, n))
	}
	// VACUUM INTO does not accept a bound parameter, so quote the path by hand.
	if _, err := l.db.Exec(fmt.Sprintf("VACUUM INTO '%s'", strings.ReplaceAll(path, "'", "''"))); err != nil {
		os.Remove(path) // don't leave a partial file that pruning would count
		return "", fmt.Errorf("backup: %w", err)
	}
	return path, nil
}

// sameSecond returns the suffix number the next backup named stem needs: 0 if
// no file in dir uses stem yet, otherwise one more than the highest suffix
// (the plain name counts as 0).
func sameSecond(dir, stem string) int {
	entries, _ := os.ReadDir(dir)
	next := 0
	for _, e := range entries {
		name := strings.TrimSuffix(e.Name(), ".db")
		if name == stem {
			next = max(next, 1)
		} else if rest, ok := strings.CutPrefix(name, stem+"-"); ok {
			if n, err := strconv.Atoi(rest); err == nil {
				next = max(next, n+1)
			}
		}
	}
	return next
}

// pruneBackups keeps the newest backupsKept backups. Names sort as time once
// ".db" is trimmed. Only the file name is matched, so "[" or "*" in dir is harmless.
func pruneBackups(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var names []string
	for _, e := range entries {
		if ok, _ := filepath.Match("finex-????????-??????*.db", e.Name()); ok && !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	slices.SortFunc(names, func(a, b string) int {
		return strings.Compare(strings.TrimSuffix(a, ".db"), strings.TrimSuffix(b, ".db"))
	})
	for _, name := range names[:max(0, len(names)-backupsKept)] {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return nil
}
