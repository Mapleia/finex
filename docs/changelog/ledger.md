# Ledger

## One SQLite file, with its pragmas set for every connection

*Where:* `internal/ledger/ledger.go` · *Updated:* 2026-11-26

`ledger.Open(path)` opens (or creates) the database with the pure-Go `modernc.org/sqlite` driver, then runs pending migrations. `foreign_keys=1`, `busy_timeout=5000` and `journal_mode=WAL` are given in the connection string (`_pragma=` parameters), so every connection the pool opens has them. The path is URI-escaped, so a `?` or `#` in a folder name stays part of the path. The pool allows one open connection, so writes are serial.

**Why:** pragmas such as `foreign_keys` belong to a connection, and `database/sql` may close and replace connections. Running them once with `Exec` would leave a replacement connection with foreign keys off, and foreign keys are how the ledger refuses orphan rows. The connection string is the only place the driver applies them to each new connection. One writer is enough because the app runs one operation at a time.

## Migrations are an append-only slice

*Where:* `internal/ledger/ledger.go` · *Updated:* 2026-11-26

Schema changes are functions in the `migrations` slice. `PRAGMA user_version` records how many have run, and each migration runs in its own transaction together with the version bump, so a failed migration leaves the file at the previous version. A migration that has shipped is never edited; a change is a new entry at the end of the slice. Migration 1 creates `accounts` and `categories`.

A file whose `user_version` is higher than the slice length is refused with an error saying the app is older than the data. The app never opens it for writing.

**Why:** refusing is safer than guessing. A newer ledger might rely on columns or rules this build doesn't enforce, and writing to it could corrupt what the newer app expects.

## Accounts

*Where:* `internal/ledger/accounts.go` · *Updated:* 2026-11-26

An account says which parsers read its statements (`Formats`, a JSON array of parser IDs in the `accounts.formats` column), which currency it holds, and which Spendee wallet it exports to. `AddAccount` and `UpdateAccount` first trim surrounding spaces from `ID`, `Institution`, `Wallet` and `Match`, then reject an empty or duplicate ID, an empty wallet, a currency `money.Decimals` doesn't know, empty formats, and any format that the registry doesn't know or whose parser doesn't list the account's kind. Each error names the field.

`Start` is a date, stored as `YYYY-MM-DD` text (empty when there is none) and read back as midnight UTC. Anything that compares a transaction date with `Start` must compare dates, not instants in another time zone.

**Why:** trimming makes `" rbc-visa"` and `"rbc-visa"` one account and keeps the wallet name equal to the one in Spendee. The registry is passed in by the caller because validating formats needs the parsers, and the ledger must not import them. Storing `Start` as text keeps a date from picking up a time zone on its way through SQLite.

## Categories

*Where:* `internal/ledger/accounts.go` · *Updated:* 2026-11-26

`SetCategories` replaces the whole list in one transaction. It trims names and drops empty names and exact repeats, keeping the first occurrence and the given order. `Categories` returns them in that order. "Groceries" and "groceries" are different categories.

**Why:** the order is the order the user arranged, so it is stored as a position. Repeats are compared exactly because Spendee treats category names as exact text, and merging case variants here could hide a name the user typed on purpose.

## Backups

*Where:* `internal/ledger/backup.go` · *Updated:* 2026-11-26

`Backup(dir, now)` writes a consistent copy with `VACUUM INTO` to `dir/finex-YYYYMMDD-HHMMSS.db`, with the time in UTC, then deletes all but the newest 20 backups in `dir`. A second backup in the same second gets a `-001`, `-002`, ... suffix, one higher than any suffix already in the folder. If the copy fails, the partial file is removed.

Pruning orders files by name with the `.db` ending removed, so a suffixed backup sorts after the plain one from the same second. It matches names with `filepath.Match` on the file name only, so a backup folder whose own name contains `[` or `*` is still pruned.

**Why:** `VACUUM INTO` copies a live WAL database without a separate checkpoint step and produces a file that `Open` accepts. UTC keeps name order equal to time order across daylight-saving changes. The suffix is one above the highest existing one, not the first free number, because pruning may already have deleted the plain name, and reusing it would give a new backup the oldest-looking name and get it pruned first.
