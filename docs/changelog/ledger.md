# Ledger

## One SQLite file, with its pragmas set for every connection

*Where:* `internal/ledger/ledger.go` · *Updated:* 2026-11-26

`ledger.Open(path)` opens or creates the database with the pure-Go `modernc.org/sqlite` driver and runs pending migrations. `foreign_keys=1`, `busy_timeout=5000` and `journal_mode=WAL` are `_pragma=` parameters in the connection string. The path is URI-escaped, so a `?` or `#` in a folder name stays part of the path. The pool allows one connection, so writes are serial.

**Why:** pragmas belong to a connection and `database/sql` may replace connections. Running them once with `Exec` would leave a replacement with foreign keys off, and foreign keys are how the ledger refuses orphan rows. The connection string is the only place the driver applies them to each new connection. One writer is enough because the app runs one operation at a time.

## Migrations are an append-only slice

*Where:* `internal/ledger/ledger.go` · *Updated:* 2026-12-03

Schema changes are functions in the `migrations` slice. `PRAGMA user_version` records how many have run, and each migration runs in its own transaction with the version bump, so a failed one leaves the previous version. A shipped migration is never edited; a change is a new entry at the end. Each migration spells out its SQL instead of using shared constants such as `unexported` or `paired`, so changing a constant never changes a shipped migration. A migration that only adds tables and indexes (as the pairs migration does), or a column with a default (as `txns.held` does), leaves every existing row as it was. Migration 8 also writes rows: it rebuilds `rules` and backfills `txns.rule_id` (see "A row records the rule that set its category").

A file whose `user_version` is higher than the slice length is refused with an error saying the app is older than the data, and is never opened for writing.

**Why:** a newer ledger might rely on columns or rules this build doesn't enforce, and writing to it could corrupt what the newer app expects.

## Accounts

*Where:* `internal/ledger/accounts.go` · *Updated:* 2026-11-30

An account says which parsers read its statements (`Formats`, a JSON array of parser IDs), its currency, and its Spendee wallet. `AddAccount` and `UpdateAccount` trim `ID`, `Institution`, `Wallet` and `Match`, then reject, with an error naming the field, a bad ID, wallet, currency or kind, empty or repeated formats, and any format the registry doesn't know or whose parser doesn't fit the account's kind or institution. The registry is passed in because the ledger must not import the parsers.

`Match` is a comma-separated list of identifier suffixes (`1234, 5678` for a card and its replacement). `MatchItems` trims each item and drops blanks and case-insensitive repeats; the stored list is joined with `, `. Against every other account sharing a format and the currency, an item is refused when it equals one of that account's items ignoring case, or when one of the two ends with the other (`"234"` and `"1234"`).

`Start` is an optional `YYYY-MM-DD` date (read back as midnight UTC), only a backfill hint for how far back statements are expected; it never decides which rows are exported. `UpdateAccount` finds the account by `ID`, so the ID never changes. `Currency` is locked once the account has an export batch, a row in a live pair, or, for a mirrored account, any rows. `CurrencyLock(a)` returns that reason as a sentence, or "" when the currency can change; `UpdateAccount` refuses with the same sentence and the Wallets screen shows it. `Start` stays editable after an export.

**Why:** trimming makes `" rbc-visa"` and `"rbc-visa"` one account and keeps the wallet name equal to Spendee's. The institution check lets the Wallets screen offer only the chosen bank's formats and still refuse another from the page. Overlapping `Match` items would leave a statement fitting two accounts, so a new card number can't silently compete with an old one. Text keeps `Start` from picking up a time zone in SQLite. Spendee holds amounts in the account's currency, so changing to a currency with other decimals would rescale exported amounts; a pair's amounts were matched in the old currency, and a mirrored account's rows copy their sources' amounts. `Start` changes no exported data.

## Account removal

*Where:* `internal/ledger/accounts.go` · *Updated:* 2026-11-30

`RemoveAccount(id)` deletes an unexported account with its statements and transactions in one SQL transaction. A file record goes too when none of its statements is left; a file also holding another account's statement stays. An empty or unknown ID, or an account with an export batch (`HasBatch`), is refused and nothing is deleted.

The same transaction removes the account's transfers: rows generated in mirrored wallets from its rows (and their generated statement and file once empty), every pair touching its rows, the pair rules naming it on either side, and its `mirror_refusals`. The other side of each live pair goes from `Transfer` back to uncategorized when unexported. When a generated row mirrored from its rows is exported or held in a saved export, removal is refused (`its rows are mirrored into wallet "…", which is already exported or in a saved export`).

**Why:** setup mistakes (wrong currency or match) should be fixable by removing and re-adding the account, and freeing the file records lets the same files be dropped again. Once rows are in Spendee, deleting them here would let a re-ingest export them twice. The other side of a removed pair keeps its category when it already has one, since it may have come from another pair or the user.

## Removing one file

*Where:* `internal/ledger/records.go` (`RemoveFile`) · *Updated:* 2026-12-15

`RemoveFile(sha)` deletes one ingested file in one SQL transaction: its statements in every account (with their accept notes and backfill marks), their rows, every pair and mirror refusal touching those rows, the rows generated from them in mirrored wallets, and the file record. The other side of a live pair goes from `Transfer` back to uncategorized when unexported. Rules, pair rules and categories stay. It returns the file's name and the statements and rows deleted.

It refuses, deleting nothing: an empty or unknown SHA, a mirrored wallet's generated file, and a file with a row that is exported or held, or mirrored into one that is. `RemoveAccount` shares `removePairs`, which takes the query that selects the rows being removed.

**Why:** a wrong or duplicate file should be fixable without removing the whole wallet. The key is the SHA because two copies of a statement can share a name and a period. An exported row can't go, since importing the file again would export it twice. A row that a later file repeats is stored only under the first file, so removing the first file takes it from both; importing the first file again brings it back.

## Rules

*Where:* `internal/ledger/rules.go` · *Updated:* 2026-12-03

The `rules` table stores mode (`contains` or `exact`), pattern, category and labels; a rule has a category, labels, or both. `Rules()` returns them in priority order: `exact` before `contains`, then the longer pattern (`length()`, in characters), then the lower id. `MatchMode.Matches` compares a pattern with a description; applying rules belongs to `internal/categorize`. `AddRule` trims pattern and category and refuses a blank pattern, an unknown mode, a rule with no category and no labels, a rule whose category is `Transfer` (see "Transfer belongs to pairing" in `categorization.md`), and a blank label or one containing `,`. `RemoveRule` of an unknown id is an error.

`SetLabelsEach(txns, rules, drop)` writes the label lists of transactions and rules verbatim and deletes the rules in `drop`, in one SQL transaction. It writes only labels, so exported rows are allowed and keep their `batch_id` and category. It refuses an empty call, an unknown id, and a bad label, and then writes nothing.

**Why:** an empty pattern would match every transaction, so it is refused in Go with a clear error and again by a schema `CHECK`. Spendee's CSV separates labels with commas, so a label holding one would split on export. `ledger.CheckLabel` (blank or containing a comma) is the one check, used by rules, `SetLabelsEach`, `categorize` and `export/spendee`. Labels are finex's own record and don't affect batching, so `SetLabelsEach` is the one write allowed on an exported row. The order is specificity, so no priority field is stored (see "Rules: the most specific category, every label" in `categorization.md`).

## A row records the rule that set its category

*Where:* `internal/ledger/ledger.go`, `records.go`, `pairs.go` · *Updated:* 2026-12-03

`txns.rule_id` (`Txn.RuleID`, 0 for NULL) is the id of the rule that set the row's category. `SetCategoryEach` writes `CategoryChange.RuleID`, and 0 stores NULL: `categorize.ApplyRules` passes the rule, every hand write passes 0. `setTransfer` gives `Transfer` to a row that is uncategorized or has a `rule_id`, and blanks `rule_id`; `clearTransfer` and a category removal in `EditCategories` blank it with the category. A rename keeps it, since the rules are renamed too. `SetLabelsEach` keeps it: its caller, `RemoveLabel`, edits the rules the same way. A `CHECK` allows `rule_id` only on a categorized row, and only above 0.

Migration 8 rebuilds `rules` with `INTEGER PRIMARY KEY AUTOINCREMENT`, keeping the ids, and adds `txns.rule_id`. It then backfills in Go, in the same transaction: an unexported categorized row gets a rule id only when exactly one rule that sets a category matches its description, and the row has that rule's category and, ignoring case, all its labels. No match, two category rules matching, or a different category or label leaves it NULL. Labels-only rules don't count. Exported rows, sides of a live pair (pairing set their `Transfer`) and rows whose category is no longer in the list stay NULL; a rule can't set a category that left the list, so such a row would be blanked at the next re-check. Migration 9 removes `Transfer` from rules and blanks the open rows such a rule set (see "Transfer belongs to pairing" in `categorization.md`).

**Why:** pairing may take a row a rule categorized, since a broad rule such as `contains PAYMENT` would otherwise hide a card payment from pairing. A row the user categorized stays theirs. Ids are never reused, so a stale `rule_id` can never name a newer rule. `RemoveRule` leaves `rule_id` on its rows, with no foreign key; `appcore` re-checks the rules in the same transaction, and the rows fall to the next matching rule or back to the queue. The backfill runs in Go so it matches with `MatchMode.Matches`, not SQL's ASCII-only `lower()`, and it is conservative: a row it can't attribute to one rule stays manual, and pairing leaves it alone. Exported rows can't change, so they need no id.

## `Atomic` runs several operations in one transaction

*Where:* `internal/ledger/ledger.go` · *Updated:* 2026-12-02

`Ledger.Atomic(fn)` begins one SQL transaction and passes `fn` a `Ledger` bound to it; it commits when `fn` returns nil and rolls back otherwise. Every method runs on either kind of `Ledger`: reads go through `q()` (the transaction or the database), and writes start with `begin()`, which opens a transaction on a plain `Ledger` and a savepoint inside `Atomic`. A refused operation inside rolls back to its savepoint, so it undoes only its own writes, as it would alone; `pairing.Auto` relies on that when it retries a refused batch one item at a time. The bound `Ledger` has no `*sql.DB`, and backups refuse to run in it. `IsStorageError` tells the database failing (an I/O or lock error, a missing table) from it refusing the data (constraint errors and the ledger's own plain errors), so `appcore` can report the first as not saved.

**Why:** `appcore` stores a user's write and the pairing it triggers together or not at all, and pairing takes a `*Ledger`, so a `Ledger` bound to the transaction lets every existing method and `pairing` join it unchanged. The database has one connection and the transaction holds it, so a call on the outer `Ledger` inside `fn` waits for that connection forever (a deadlock, not an error). Nothing guards against it. The rule is that `fn` uses only the `Ledger` it is given, and `appcore` keeps the outer one in a local while `c.led` is swapped. The bound `Ledger` having no `*sql.DB` only makes a database-only call on it, such as `Backup`, fail. `VACUUM INTO` can't run in a transaction, hence the backup refusal.

## Settings and categories

*Where:* `internal/ledger/accounts.go` · *Updated:* 2026-12-02

`Setting(key)` and `SetSetting(key, value)` read and write a key-value `settings` table; an unset key reads `""`. Its first use is the debug-log switch. `AddCategories` appends trimmed names not yet listed and skips blanks; pairing adds `TransferCategory` the same way. "Groceries" and "groceries" are different categories.

**Why:** the app has no JSON config file and one setting doesn't justify one; in the ledger it travels with the backups. Spendee treats category names as exact text, so merging case variants could hide a name the user typed on purpose.

## Renaming and removing categories

*Where:* `internal/ledger/accounts.go` · *Updated:* 2026-12-03

`EditCategories` takes the whole list as `{Was, Name}` entries (`Was` is `""` for a new category) and writes it in one transaction. A rename reaches every unexported, unheld row and every rule, through one `CASE` update per table, so a swap works. A listed category that no entry names as `Was` is removed: its unexported, unheld rows become uncategorized with their labels kept, and its rules are deleted; it returns, per removed category, the ids of the rows it uncategorized and the count of rules deleted. Exported and held rows keep their old name. It refuses an unknown or repeated `Was`, a blank `Name` (a blank is never a removal), a repeated `Name`, a `Name` another category has unless that one is renamed away in the same call, and renaming or removing `TransferCategory` or renaming onto it. A refusal writes nothing.

**Why:** categories are stored by name, so changing only the list orphaned rows and rules. Exported and held rows keep the name the export has. Merging two categories by renaming one onto the other is refused because it can't be undone. Transfer is the name pairing writes, so it must stay. `unexported` (`batch_id IS NULL AND held = 0`) is the one SQL condition for "category can still change", shared with pairing.

## Backups

*Where:* `internal/ledger/backup.go` · *Updated:* 2026-12-15

`Backup(dir, now)` writes a consistent copy with `VACUUM INTO` to `dir/finex-YYYYMMDD-HHMMSS.db` (UTC), then deletes all but the newest 20. A second backup in the same second gets a suffix one higher than any already in the folder. A failed copy's partial file is removed. Pruning matches on the file name only, so a folder name containing `[` or `*` is still pruned. `BackupReset` makes the copy Start over needs, named `finex-reset-<timestamp>.db`, and `BackupExportReset` the one before Reset export history, named `finex-before-export-reset-<timestamp>.db`, and `BackupRemoveFile` the one before a statement file is removed, named `finex-before-remove-file-<timestamp>.db`. All three run the same readability check and are never pruned; see the Start over entry in `app.md`.

**Why:** `VACUUM INTO` copies a live WAL database with no separate checkpoint and gives a file `Open` accepts. UTC keeps name order equal to time order across daylight-saving changes. The suffix is one above the highest, not the first free number: pruning may have deleted the plain name, and reusing it would give a new backup the oldest-looking name and get it pruned first.

## Files, statements and transactions

*Where:* `internal/ledger/records.go` · *Updated:* 2026-12-15

`Ingest(file, statements)` refuses a file whose SHA is already stored, naming the earlier file, and otherwise writes the `files` row, one `statements` row per statement and its `txns` rows in one SQL transaction; any error rolls the whole file back. A statement keeps its account, how it was matched (`IDMethod` from the `StatementRecord`, overriding the parser's; anything but `content`, `filename` or `manual` is refused first), its period, its opening and closing (NULL when not printed) and its reconciliation problems as a JSON array. A statement with problems is still stored, and `Accept(id, note)` records the user's reason and refuses a blank note.

Dates are `YYYY-MM-DD` text, money integer minor units, labels and problems JSON arrays. Reconciliation checks a parser's running balances before ingest; the ledger doesn't store them. `SetCategoryEach` writes each row its own category and labels, verbatim (`""` blanks the category), in one SQL transaction; an unknown id or an empty list writes nothing. `StatementFiles(accountID)` maps statement IDs to their files and `BatchDates(accountID)` maps batch IDs to confirmation time (an unparsable stored time is an error), for the wallet view.

The `files` row also keeps the file's `FileSource`: the path it was read from, its name inside a zip, and whether it was committed from the statement folder without a click. The path is empty for a file stored before migration 13 and for a mirrored wallet's generated file, so there is nothing to open.

**Why:** text dates can't pick up a time zone. Storing red statements keeps the problem visible until the user accepts it, instead of silently dropping rows.

## Exact dedupe by source id

*Where:* `internal/ledger/records.go` · *Updated:* 2026-11-27

A row with a `SourceID` is unique per account (`UNIQUE INDEX txn_source ON txns(account_id, source_id) WHERE source_id <> ''`). When ingest meets an id the account already has and date, amount and description all match, the row isn't stored again and counts as `AlreadyKnown`, so overlapping exports add only new rows. If any differs, ingest returns `ErrConflict` naming the id and both amounts and dates, and writes nothing from that file. One `SourceID` twice for an account within one `Ingest` call is `ErrConflict` too, even for identical rows. Rows without a `SourceID` are always stored, keyed by `(statement_id, position)`, so two equal parking charges on one day are both kept.

**Why:** a differing row under the same id means the bank corrected the statement, and keeping either copy silently would make the ledger disagree with one of the two, so the user decides. A repeat inside one file can't be an overlap: the statement's balance counted both rows, so storing one would leave the ledger short. Id-less rows can't be deduped by content without dropping real repeated charges; ingest refuses a statement that repeats such rows from an overlapping stored statement, so the user decides.

## Export batches

*Where:* `internal/ledger/records.go` · *Updated:* 2026-12-15

`ConfirmBatch(account, txnIDs, opening, anchor, at)` records one export: a `batches` row with the wallet's starting amount (NULL when zero) and the batch id on every listed transaction. Every id must be an unexported transaction of that account and appear once, and the list must not be empty, or nothing is written. The account's first batch must carry an anchor date, the `From` of the statement whose `Opening` it used, stored in `batches.anchor`; later batches store `''`. In the same transaction the first batch also marks every other unexported row of the account whose posting date (else its date) is before the anchor as exported in that batch. `HasBatch` says whether the account has been exported, `ExportAnchor` returns the first anchor or an error when it has none, and `ExportOpening` returns the first batch's starting amount.

`Hold(ids)` marks the rows of saved exports the user hasn't confirmed yet in `txns.held`, replacing the earlier set; `nil` clears it, and a zero or unknown id is refused with nothing written. `Txn.Held` reports it. Pairing treats a held row as exported: `setTransfer`, `clearTransfer`, `DropAutoPairs`, the pair and mirror checks and `Unpair`'s refusal all read it with `batch_id`. `Open` clears every mark, since a saved export lives only in the running app.

`ResetExports()` forgets all export history in one transaction: `txns.batch_id` becomes NULL and `held` 0 on every row, and every `batches` row (with its opening and anchor) is deleted. Statements, rows, categories, labels, rules and pairs are untouched. Its caller takes `BackupExportReset` first.

**Why:** a row is exported at most once, so re-exporting can't duplicate it in the budgeting app. A held row is already in a file on its way to the app, so pairing must not change it between Save and Confirm. An empty batch would make `HasBatch` true with nothing exported, fixing the starting amount and anchor before anything went out. The anchor lets ingest refuse rows posted before it, which the starting amount already includes; a first batch without one would switch that guard off. The guard starts at the first batch, so a statement committed between saving and confirming the first export can store rows before the anchor; the opening already counts them and the sweep keeps them out of later exports. All three use the same date rule.

## Pairs and their invariants

*Where:* `internal/ledger/pairs.go` · *Updated:* 2026-12-03

A pair links the out side (negative row) and the in side of one transfer in `pairs`, with how it was made: `id` (equal bare source id once `BareSourceID` drops `/in` or `/out`, in one format, within `PairWindow`), `amount` (equal and opposite), `user` (picked from a question's candidates) or `mirror` (a generated row in a mirrored wallet). `AddPairs(ps, rule, at)` stores `id`, `amount` and `user` pairs in one SQL transaction (only `AddMirrorRows` makes a `mirror` pair) and re-checks every pair whatever the caller decided: stored non-zero IDs, out < 0 < in, two different non-mirrored accounts, the kind's own match (same currency and `in == -out`; or an equal non-empty bare source id, both rows from files of one parser and `Near` each other, any amounts), neither row in a live pair, the pair not refused, not both rows exported or held, no row listed twice. `Txn.Format` is the parser ID of the row's file. `PairWindow` is 5 days and `Near` compares `Date` and `Posted` of both rows; pairing uses the same two. Each unexported, unheld side that is uncategorized or categorized by a rule (`Txn.Movable`) gets the category `Transfer` (`TransferCategory`) with no rule id, added to the category list when missing; a category set by hand and an exported row are left alone. Any refusal writes nothing.

A pair rule (`pair_rules`) remembers which wallet the user chose for rows like one: the row's account, a `contains` or `exact` pattern and the other account. It is stored only with the pair or mirror it came from and checked against it: a trimmed non-blank pattern that matches the source row under `MatchMode.Matches`, a valid mode, and the source row's and other side's accounts. `AddPairs` takes a rule only with exactly one pair. A duplicate rule is refused, in Go and by the unique index `pair_rule_once`, and the pair or mirror it came with isn't stored. `PairPartners(account)` maps the account's live-paired rows to the other side's account; an empty account ID is an error. Partial unique indexes keep a row in at most one live pair, and `CHECK` constraints back the Go checks.

**Why:** the ledger is the last place every pair passes through, so its invariants hold even if pairing or the page sends something stale. A blank pattern, a zero ID or an empty source id would match everything or nothing silently, so each is refused. Pairing never overwrites a category the user chose and never touches a row already exported.

## Unpairing is remembered

*Where:* `internal/ledger/pairs.go` · *Updated:* 2026-11-30

`Unpair(id)` refuses an unknown or already-refused pair and one whose both sides are exported. An `id`, `amount` or `user` pair stays in `pairs` with `refused = 1`, so `AddPairs` never remakes it, and each unexported side goes from `Transfer` back to uncategorized. A `mirror` pair is deleted with its generated row (and the generated statement and file once empty), and `mirror_refusals` records the source row and wallet so `AddMirrorRows` refuses that row for that wallet from then on; the unexported source goes back to uncategorized. When the generated row is exported, unpairing is refused (`the mirrored row in wallet "…" is already exported, so this transfer can't be unpaired`). A held row counts as exported here, and the sentence says where the rows are: "already exported", "in a saved export" when every row it names is only held, or "exported or in a saved export" for one of each. `unpairRefusal` holds the three refusals of a known pair (already unpaired, exported on both sides, mirror whose generated row is exported); `Unpair` returns its sentence as the error, and `UnpairRefusal(id)` returns it as a string, "" when `Unpair` would go ahead, so the Transfers screen can show the reason without trying. Both refuse a zero pair id ("pair id is zero") before any query.

**Why:** an automatic pair the user undid must not return on the next pairing run. There are two refusal tables because a mirror's generated row is gone after unpairing and a `pairs` row must reference two stored rows.

## Mirrored accounts and generated rows

*Where:* `internal/ledger/accounts.go`, `internal/ledger/mirror.go` · *Updated:* 2026-12-03

An account of kind `mirrored` is a Spendee wallet finex has no statements for (a GIC), whose rows are the opposite of tracked rows the user sends to it. It needs a non-blank `Institution`, no `Formats` and no `Match`, and skips the registry checks. Once it has rows, its kind can't change to or from `mirrored`.

`AddMirrorRows(account, sourceIDs, rule, at)` reads the target inside its SQL transaction and refuses a target that isn't a stored mirrored account, an empty list, a zero or repeated ID, and a source that isn't a stored row of a tracked account in the target's currency, has a zero amount, is exported, has a category set by hand other than `Transfer`, is in a live pair, or is refused for that wallet. A rule needs exactly one source and is checked as for pairs. In one transaction it writes one `files` row (`sha` = `mirror:` + `FileSHA` of the account ID and sorted source IDs, parser `mirror`), one manual `statements` row spanning the sources' dates with no balances, one row per source (negated amount, same dates and description, source id `mirror/<sourceID>`, category `Transfer`), a `mirror` pair per source, `Transfer` on each source not already `Transfer`, and the rule. A generated statement keeps its period when a row is unpaired and deleted, so the period can be wider than its remaining rows; with no balances, reconciliation never reads it.

**Why:** a generated file and statement mean every reader of `txns` (wallet view, export, opening-balance logic) handles mirrored rows unchanged, and `txns.statement_id` stays `NOT NULL` with no table rebuild. The `mirror:` prefix keeps the generated SHA apart from any real file's hash.

## Query helpers keep the empty-result contract

*Where:* `internal/ledger/records.go` · *Updated:* 2026-11-30

List reads go through `queryAll`, which returns nil when there are no rows; map reads (`Labels`, `PairPartners`, `StatementFiles`, `BatchDates`) go through `queryMap`, which returns an empty, non-nil map. Both, and `exists` (a `SELECT EXISTS` check), take one `querier` interface that `*sql.DB` and `*sql.Tx` both satisfy, so the reads inside `RemoveAccount` use them too. Per-row decoding stays in each read's scan function. `loadPair` reads one pair inside a transaction and words the unknown-id error; `unmirror` is the delete-pair, delete-generated-row, record-refusal sequence shared by `Unpair` and `ReplaceMirror`. `TestEmptyReadsNilSlicesEmptyMaps` pins the empty results.

**Why:** the same query loop was written twelve times. Two typed generic helpers keep each read's SQL in plain view; a reflection-based scanner was rejected as harder to read.

## `FileSHA` and `MatchMode.Valid` are the single sources

*Where:* `internal/ledger` · *Updated:* 2026-11-30

`ledger.FileSHA(data)` is the one place a file's SHA-256 key is computed, including the `mirror:` key of a generated file. `MatchMode.Valid` is the one check for a known match mode.

**Why:** each was hand-written in several places, and a second copy could drift from the key the ledger stores.

## `ledgertest` holds the shared test helpers for packages above ledger

*Where:* `internal/ledger/ledgertest` · *Updated:* 2026-12-05

`ledgertest` is imported only from `_test.go` files of `pairing`, `export`, `ingest`, `categorize`, `backfill` and `appcore`. It has `Open` (temp ledger), `Txns`, `Pairs`, `SetCategory` (one row's category and labels by hand, through `SetCategoryEach`; the ledger has no batch-by-hand setter of its own), `Store` (rows as one file, one statement per account; returns the new row ids), `Statement` (one empty statement with chosen dates and opening; returns its id), and `WiseFixture`/`IngestWise` (a Wise testdata file, checked against its proof and stored). Tests inside package `ledger` keep their own helpers, because importing `ledgertest` from there is an import cycle.

**Why:** the same temp-ledger setup and row-storing code was written out in eight test files.

## Pending files

*Where:* `internal/ledger/pending.go`, migrations 7 and 13 · *Updated:* 2026-12-15

`pending_files` holds the files screen's list: `position` (list order), a unique non-empty `id`, the source `path` and zip `entry` (`''` for a plain file), `folder` (1 when the file came from the statement folder), and `edits`, a JSON array of `PendingEdit` (statement index, account ID, from, to). It references no other table, so an edit can name an account that has since been removed; `appcore` drops such an edit on restore. `SavePendingFiles` replaces the whole list in one transaction and refuses a blank ID or path, storing nothing. `DeletePendingFile` refuses a blank ID; an ID not stored is not an error, since the entry's save may have failed. `PendingFiles` returns a row whose `edits` can't be read without its edits, so one bad cell can't empty the list at the next save.

**Why:** remembering paths and edits lets the list survive a restart without copying statements. No foreign key to `accounts`, so removing an account never fails on a pending edit.

## Statement folder state

*Where:* `internal/ledger/folder.go`, migration 13 · *Updated:* 2026-12-15

The folder's path is the setting `statement_folder` (`FolderSetting`; missing or `''` is off). `folder_present` holds the names of the files in it when it was chosen, which always wait for the user. `folder_files` maps the SHA of each file picked up from it to its name and whether finex recognised it. `SetFolder` stores the path, replaces the names and deletes the unrecognised rows in one transaction; it refuses a blank path other than `''` with no names, and a blank name. `RememberFolderFile` inserts or updates by SHA and refuses a blank SHA or name.

**Why:** remembering content, not names, keeps a discarded or removed statement from coming back under any name. Unrecognised files are forgotten with a new folder so they are tried again; recognised ones stay remembered. `folder_files` has no key to `files`, since most of its point is files that aren't there.

## Backfill marks

*Where:* `internal/ledger/backfill.go`, migration 11 · *Updated:* 2026-12-05

`backfill_marks` holds the user's backfill decisions: `account_id`, `kind` (`first`, `no-older` or `unavailable`), `statement_id` (0 for unavailable) and `from_date`/`to_date` (`''` except for unavailable), unique over all five. They are only decisions: the guide in `internal/backfill` reads them but derives everything else from the statements. `AddBackfillMark` refuses an empty or unknown account, an unknown kind, a first or no-older mark without a statement of that account or with dates, an unavailable mark with a statement, without both dates or with From after To, and a mark already stored. `RemoveBackfillMark` errors when the mark isn't stored. `RemoveAccount` deletes the account's marks in its transaction.

**Why:** the table has no foreign keys, so a mark never blocks removing anything; a first or no-older mark on a statement that is no longer the earliest is simply ignored by the guide.

## Dismissed rule suggestions

*Where:* `internal/ledger/dismissals.go`, migration 12 · *Updated:* 2026-12-14

`dismissed_suggestions` holds the (pattern, category) pairs the user hid from the rule suggestions; the pair is the primary key. `Dismiss` and `Undismiss` trim both fields, uppercase the pattern and refuse a blank one; a repeat dismissal and removing an absent pair are no-ops. `Dismissals` lists them by pattern, then category.

**Why:** in the ledger, a dismissal survives restarts and is in every backup, and Start over clears it with the file. The page may be stale, so a dismissal needn't match a current suggestion.
