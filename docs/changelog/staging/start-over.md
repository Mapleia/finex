## Start over

*Where:* `internal/appcore/settings.go`, `internal/ledger/backup.go`, `cmd/finex/settings.go` · *Updated:* 2026-11-30

`Core.StartOver` empties the ledger: accounts, categories, files, statements, rows, rules, pairs and export history, plus the files screen's pending list and the built exports held in memory. It keeps the debug-log setting, which it reads before the reset and writes back after, so the switch doesn't change behind the user's back. It returns the backup's path; `Core.BackupDir` gives the folder for the confirm text.

The backup comes first. `Ledger.BackupReset` copies the database with `VACUUM INTO` to `backups\finex-reset-YYYYMMDD-HHMMSS.db` (UTC; a second one in the same second gets a `-001` suffix), then opens the copy, runs SQLite's `PRAGMA quick_check` over it and reads its accounts. If the copy can't be made or fails a check, the file is removed, the error is returned and nothing else has happened. Only then does `StartOver` close the ledger, delete `finex.db` (then `-wal` and `-shm` when present) and open a fresh one at the current schema version. If deleting `finex.db` fails, the ledger is reopened with its data intact and the backup stays. Once `finex.db` is deleted, the pending files and built exports are cleared whatever happens next, since they describe accounts that no longer exist. If the ledger can't be reopened after a failure, no database handle is kept and every screen shows that error, as after a failed boot.

The reset backup is not an export backup. The keep-newest-20 pruning matches only `finex-<timestamp>.db`, so `finex-reset-` files are never deleted by the app.

**Why:** the reset is irreversible, so a verified copy must exist before the first deletion. A separate name keeps a later run of export backups from pruning the only copy of a ledger the user emptied.
