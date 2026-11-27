package ledger

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// backupsKept is how many backup files Backup leaves in the folder.
const backupsKept = 20

// Backup writes a consistent copy of the ledger to dir/finex-YYYYMMDD-HHMMSS.db
// (named from now) and deletes all but the newest 20 backups in dir. It returns
// the new file's path.
func (l *Ledger) Backup(dir string, now time.Time) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "finex-"+now.Format("20060102-150405")+".db")
	// VACUUM INTO does not accept a bound parameter, so quote the path by hand.
	if _, err := l.db.Exec(fmt.Sprintf("VACUUM INTO '%s'", strings.ReplaceAll(path, "'", "''"))); err != nil {
		return "", fmt.Errorf("backup: %w", err)
	}
	return path, pruneBackups(dir)
}

// pruneBackups removes the oldest backups so that backupsKept remain. The
// timestamp in the name sorts the same as time.
func pruneBackups(dir string) error {
	files, err := filepath.Glob(filepath.Join(dir, "finex-????????-??????.db"))
	if err != nil {
		return err
	}
	sort.Strings(files)
	for len(files) > backupsKept {
		if err := os.Remove(files[0]); err != nil {
			return err
		}
		files = files[1:]
	}
	return nil
}
