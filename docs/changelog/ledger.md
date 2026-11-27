# Ledger

## One SQLite file, opened with WAL and foreign keys

*Where:* `internal/ledger/ledger.go` · *Updated:* 2026-11-26

`ledger.Open(path)` opens (or creates) the database with the pure-Go `modernc.org/sqlite` driver, sets `busy_timeout`, `journal_mode=WAL` and `foreign_keys=ON`, then runs pending migrations. The pool is limited to one connection, so the pragmas apply to every statement and writes are serial.

**Why:** the app has one writer, and a single connection is the simplest way to keep per-connection pragmas such as `foreign_keys` in force. This matches the user's vid-to-gif store.

## Migrations are an append-only slice

*Where:* `internal/ledger/ledger.go` · *Updated:* 2026-11-26

Schema changes are functions in the `migrations` slice. `PRAGMA user_version` records how many have run, and each migration runs in its own transaction together with the version bump, so a failed migration leaves the file at the previous version. A migration that has shipped is never edited; a change is a new entry at the end of the slice. Migration 1 creates `accounts` and `categories`.

A file whose `user_version` is higher than the slice length is refused with an error saying the app is older than the data. The app never opens it, so it can't write a schema it doesn't understand.

**Why:** refusing is safer than guessing. A newer ledger might rely on columns or rules this build doesn't enforce.

## Accounts

*Where:* `internal/ledger/accounts.go` · *Updated:* 2026-11-26

An account says which parsers read its statements (`Formats`, a JSON array of parser IDs in the `accounts.formats` column), which currency it holds, and which Spendee wallet it exports to. `Start` is a date stored as `YYYY-MM-DD`, or an empty string when there is none; rows before it are never exported.

`AddAccount` and `UpdateAccount` reject an empty or duplicate ID, an empty wallet, a currency `money.Decimals` doesn't know, empty formats, and any format that the registry doesn't know or whose parser doesn't list the account's kind. Each error names the field. Validation needs the parser registry, so callers pass it in; the ledger doesn't import the parsers.

## Categories

*Where:* `internal/ledger/accounts.go` · *Updated:* 2026-11-26

`SetCategories` replaces the whole list in one transaction. It trims names and drops empty names and repeats, keeping the first occurrence and the given order. `Categories` returns them in that order.

## Backups

*Where:* `internal/ledger/backup.go` · *Updated:* 2026-11-26

`Backup(dir, now)` writes a consistent copy with `VACUUM INTO` to `dir/finex-YYYYMMDD-HHMMSS.db`, named from the `now` the caller passes in, then deletes all but the newest 20 `finex-*.db` files in `dir`. The timestamp in the name sorts the same as time, so pruning sorts by name.

**Why:** `VACUUM INTO` copies a live WAL database without a separate checkpoint step and produces a file that `Open` accepts. Passing `now` in keeps the function testable.
