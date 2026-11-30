# Ledger

## One SQLite file, with its pragmas set for every connection

*Where:* `internal/ledger/ledger.go` · *Updated:* 2026-11-26

`ledger.Open(path)` opens (or creates) the database with the pure-Go `modernc.org/sqlite` driver, then runs pending migrations. `foreign_keys=1`, `busy_timeout=5000` and `journal_mode=WAL` are given in the connection string (`_pragma=` parameters), so every connection the pool opens has them. The path is URI-escaped, so a `?` or `#` in a folder name stays part of the path. The pool allows one open connection, so writes are serial.

**Why:** pragmas such as `foreign_keys` belong to a connection, and `database/sql` may close and replace connections. Running them once with `Exec` would leave a replacement connection with foreign keys off, and foreign keys are how the ledger refuses orphan rows. The connection string is the only place the driver applies them to each new connection. One writer is enough because the app runs one operation at a time.

## Migrations are an append-only slice

*Where:* `internal/ledger/ledger.go` · *Updated:* 2026-11-29

Schema changes are functions in the `migrations` slice. `PRAGMA user_version` records how many have run, and each migration runs in its own transaction together with the version bump, so a failed migration leaves the file at the previous version. A migration that has shipped is never edited; a change is a new entry at the end of the slice. Migration 1 creates `accounts` and `categories`; migration 2 creates `files`, `statements`, `txns` and `batches`; migration 3 creates `rules` and `settings`; migration 4 adds `batches.anchor`; migration 5 creates `pairs`, `pair_rules` and `mirror_refusals`. Migration 5 creates tables and their indexes only, so a ledger that already holds exported rows keeps every row, category, label and batch as it was.

A file whose `user_version` is higher than the slice length is refused with an error saying the app is older than the data. The app never opens it for writing.

**Why:** refusing is safer than guessing. A newer ledger might rely on columns or rules this build doesn't enforce, and writing to it could corrupt what the newer app expects.

## Accounts

*Where:* `internal/ledger/accounts.go` · *Updated:* 2026-11-29

An account says which parsers read its statements (`Formats`, a JSON array of parser IDs in the `accounts.formats` column), which currency it holds, and which Spendee wallet it exports to. `AddAccount` and `UpdateAccount` first trim surrounding spaces from `ID`, `Institution`, `Wallet` and `Match`, then reject an empty or duplicate ID, an empty wallet, a currency `money.Decimals` doesn't know, a `Kind` that is not one of the seven `statement` kinds, empty formats, a parser ID listed twice in `Formats`, and any format that the registry doesn't know, whose parser doesn't list the account's kind, or whose parser's `Institution` differs from the account's. Each error names the field. `money.Currencies()` lists the supported codes, sorted, for the setup screen to offer.

`Match` is a comma-separated list of identifier suffixes, such as `1234, 5678` for a card and its replacement. `MatchItems` splits it: each item trimmed, blanks dropped, later case-insensitive repeats dropped. The account stores those items joined with `, ` in the `match` column, so a single value is a one-item list. Against every other account that shares a format and the currency, an item is refused when it equals one of that account's items ignoring case (`account Match: "1234" is already listed by wallet "Other Visa"`), or when one of the two ends with the other (`account Match: "234" and "1234" of wallet "Other Visa" end alike, so one statement would fit both`). Both refusals apply to `AddAccount` and `UpdateAccount`.

**Why:** a replaced card is the same account with a new number. Two accounts that could both fit one identifier would leave the statement unmatched, so a new card number can't silently compete with an existing one.

`Start` is an optional date, stored as `YYYY-MM-DD` text (empty when there is none) and read back as midnight UTC. It is only a backfill hint: it tells the backfill guide how far back statements are expected and never decides which rows are exported. Anything that compares a transaction date with `Start` must compare dates, not instants in another time zone.

`UpdateAccount` finds the account by `ID`, so the ID never changes. `Currency` is locked once the account has an export batch, has a row in a live pair, or, for a mirrored account, has any rows. The refusal names the field and the reason (exported, paired as transfers, or mirrored with rows). `Start` can be set, changed or cleared after an export, like the other fields.

**Why:** trimming makes `" rbc-visa"` and `"rbc-visa"` one account and keeps the wallet name equal to the one in Spendee. The registry is passed in by the caller because validating formats needs the parsers, and the ledger must not import them. The institution check lets the setup screen offer only the formats of the chosen bank and still be refused if the page sends another. Storing `Start` as text keeps a date from picking up a time zone on its way through SQLite. Spendee holds amounts in the account's currency, so a currency with different decimals would rescale every amount already exported. A pair's amounts were matched in the old currency, and a mirrored account's rows copy their sources' amounts, so both would stop agreeing with the other side. `Start` changes no exported data, so editing it is always safe.

## Account removal

*Where:* `internal/ledger/accounts.go` · *Updated:* 2026-11-29

`RemoveAccount(id)` deletes an unexported account together with its ingested statements and transactions, in one SQL transaction. A file record is deleted too when none of its statements is left; a file that also holds another account's statement stays. An empty or unknown ID is an error, and an account with an export batch (`HasBatch`) is refused and nothing is deleted.

In the same transaction it removes the account's transfers: the rows generated in mirrored wallets from its rows (with their generated statement and file once empty), every pair touching its rows, the pair rules naming it on either side, and its `mirror_refusals` rows (by account or by its rows). The other side of each live pair goes back from `Transfer` to uncategorized when it is unexported. When a generated row mirrored from its rows is already exported, removal is refused (`its rows are mirrored into wallet "…", which is already in Spendee`) and nothing is deleted.

**Why:** setup mistakes (wrong currency, wrong match) should be fixable by removing and re-adding the account, and freeing the file records lets the same files be dropped again. Once rows are in Spendee, deleting them here would let a re-ingest export them twice, so an exported account stays, and so does an account whose mirrored copy is in Spendee. A refused pair's other side keeps its category: it may since have come from another pair or from the user.

## Rules

*Where:* `internal/ledger/rules.go` · *Updated:* 2026-11-29

The `rules` table stores each rule's mode (`contains` or `exact`), pattern, category and labels; a rule has a category, labels, or both. `Rules()` returns them by ID, oldest first, which is their priority order. `MatchMode.Matches` compares a pattern with a description; applying rules belongs to `internal/categorize` (see `categorization.md`). `AddRule` trims the pattern and category, and refuses a blank pattern, an unknown mode, a rule with no category and no labels, and a blank label or one containing `,`. The `rules` table also has `CHECK (pattern <> '')` and a `CHECK` on the mode. `RemoveRule` of an unknown id is an error. `SetLabelsEach(txns, rules, drop)` writes the label lists of transactions and rules verbatim and deletes the rules in `drop`, in one SQL transaction. It writes only labels, so exported transactions are allowed and keep their `batch_id` and category. It refuses an empty call, an unknown id, and a blank label or one containing `,`, and then writes nothing.

**Why:** an empty pattern would match every transaction, so it is refused twice: in Go with a clear error, and by the schema if anything ever bypasses Go. Spendee's CSV separates labels with commas, so a label holding one would split on export. `SetLabelsEach` is the one write that may touch an exported row, and only its labels: they are finex's own record and don't affect batching. Ordering by ID gives a stable priority without a separate priority field.

## Settings

*Where:* `internal/ledger/accounts.go` · *Updated:* 2026-11-27

`Setting(key)` and `SetSetting(key, value)` read and write the `settings` table, a key-value store; an unset key reads `""`. Its first use is whether the debug log is on.

**Why:** the app has no JSON config file, and one setting doesn't justify adding one. Keeping it in the ledger means it travels with the backups and the one data file.

## Categories

*Where:* `internal/ledger/accounts.go` · *Updated:* 2026-11-26

`SetCategories` replaces the whole list in one transaction. It trims names and drops empty names and exact repeats, keeping the first occurrence and the given order. `Categories` returns them in that order. "Groceries" and "groceries" are different categories.

**Why:** the order is the order the user arranged, so it is stored as a position. Repeats are compared exactly because Spendee treats category names as exact text, and merging case variants here could hide a name the user typed on purpose.

## Backups

*Where:* `internal/ledger/backup.go` · *Updated:* 2026-11-26

`Backup(dir, now)` writes a consistent copy with `VACUUM INTO` to `dir/finex-YYYYMMDD-HHMMSS.db`, with the time in UTC, then deletes all but the newest 20 backups in `dir`. A second backup in the same second gets a `-001`, `-002`, ... suffix, one higher than any suffix already in the folder. If the copy fails, the partial file is removed.

Pruning orders files by name with the `.db` ending removed, so a suffixed backup sorts after the plain one from the same second. It matches names with `filepath.Match` on the file name only, so a backup folder whose own name contains `[` or `*` is still pruned.

**Why:** `VACUUM INTO` copies a live WAL database without a separate checkpoint step and produces a file that `Open` accepts. UTC keeps name order equal to time order across daylight-saving changes. The suffix is one above the highest existing one, not the first free number, because pruning may already have deleted the plain name, and reusing it would give a new backup the oldest-looking name and get it pruned first.

## Files, statements and transactions

*Where:* `internal/ledger/records.go` · *Updated:* 2026-11-27

`Ingest(file, statements)` refuses a file whose SHA is already stored, naming the earlier file, and otherwise writes a `files` row (keyed by the file's SHA), one `statements` row per statement and its `txns` rows, all in one SQL transaction. Any error rolls the whole file back, so a file is either fully in the ledger or not at all. Each statement keeps its account, how the account was matched (`IDMethod` from the `StatementRecord`, which overrides the parser's), its period, its opening and closing balances (NULL when not printed) and its reconciliation problems as a JSON array. A `StatementRecord` whose `IDMethod` is not `content`, `filename` or `manual` is refused before anything is written. A statement with problems is still stored; `Accept(id, note)` records the user's reason for accepting it and refuses a blank note.

Dates are `YYYY-MM-DD` text, money is integer minor units, labels and problems are JSON arrays. The running balance a parser reads is checked by reconciliation before ingest; the ledger does not store it. `Txns` returns rows ordered by date, then statement and position. `SetCategory` writes one category and label list to many rows; `SetCategoryEach` writes each row its own, verbatim (`""` blanks the category). Both run in one SQL transaction, and an unknown id or an empty `SetCategoryEach` list writes nothing.

**Why:** text dates can't pick up a time zone in SQLite. Storing red statements keeps the problem visible until the user accepts it, instead of silently dropping rows.

## Exact dedupe by source id

*Where:* `internal/ledger/records.go` · *Updated:* 2026-11-27

A row with a `SourceID` is unique per account (`UNIQUE INDEX txn_source ON txns(account_id, source_id) WHERE source_id <> ''`). When ingest meets an id the account already has, it compares date, amount and description. If all three match, the row is not stored again and counts as `AlreadyKnown`, so overlapping exports add only their new rows. If any differs, ingest returns `ErrConflict` naming the id and both amounts and dates, and nothing from that file is written. One `SourceID` that appears twice for an account within one `Ingest` call is `ErrConflict` too, even when both rows are identical. Rows without a `SourceID` are always stored, keyed by `(statement_id, position)`, so two identical rows in one statement (two equal parking charges on one day) are both kept.

**Why:** a differing row under the same id means the bank corrected the statement. Keeping either copy silently would make the ledger disagree with one of the two statements, so the user has to decide. A repeat inside one file can't be an overlap: the statement's balance counted both rows, so storing one would leave the ledger short by the other. Rows without ids can't be deduped by content here without dropping real repeated charges, so the ledger stores them. A statement that repeats such rows from an overlapping stored statement is refused earlier, by ingest, so the user decides.

## Export batches

*Where:* `internal/ledger/records.go` · *Updated:* 2026-11-27

`ConfirmBatch(account, txnIDs, opening, anchor, at)` records one export: a `batches` row with the opening-balance amount that went out with it (NULL when none did), and that batch's id on every listed transaction. Every id must be an unexported transaction of that account and appear once, and the list must not be empty; otherwise the call errors and writes nothing. The account's first batch must carry an anchor date, the `From` of the statement whose `Opening` that export used, and stores it in `batches.anchor` (`YYYY-MM-DD`); later batches store `''` and ignore the argument. In the same SQL transaction, the first batch also marks every other unexported row of the account whose posting date (or, with none, its date) is before the anchor as exported in that batch. `HasBatch` says whether the account has been exported before, and `ExportAnchor` returns the first batch's anchor, or an error if that batch has none.

**Why:** a row is exported at most once, so re-exporting can't duplicate it in Spendee. An empty batch is refused because it would make `HasBatch` true with nothing exported, and the opening-balance row would never be written. The anchor is what lets ingest refuse rows posted before it, which the exported opening balance already includes. A first batch without one would switch that guard off, so it is refused. The guard only starts at the first batch, so a statement committed between saving the first export and confirming it can store rows before the anchor; the opening already counts them, and the sweep keeps them out of later exports. It uses the same date rule as the ingest guard and the export's opening balance. No database with batches predates migration 4, so it doesn't backfill.

## Reads for the wallet view

`StatementFiles(accountID)` maps each of the account's statement IDs to the name of its file. `BatchDates(accountID)` maps each of its export batch IDs to the moment the batch was confirmed; a stored time that doesn't parse is an error. Both are read-only.

## Pairs and their invariants

*Where:* `internal/ledger/pairs.go` · *Updated:* 2026-11-29

A pair links the out side (the negative row) and the in side of one transfer, in the `pairs` table, with how it was made: `id` (both rows share a source id once `BareSourceID` drops the parser's `/in` or `/out`), `amount` (an equal and opposite amount), `user` (picked by the user from a question's candidates) or `mirror` (a generated row in a mirrored wallet). `AddPairs(ps, rule, at)` stores `id`, `amount` and `user` pairs (a `mirror` pair is refused: only `AddMirrorRows` makes one) in one SQL transaction and re-checks every pair whatever the caller decided: both IDs non-zero and stored, out < 0 < in, two different accounts, neither mirrored, for `amount` and `user` the same currency and `in == -out`, for `id` an equal non-empty bare source id, neither row in a live pair, the pair not refused, not both rows exported, and no row listed twice in the call. Each side that is unexported and uncategorized gets the category `Transfer` (`TransferCategory`), which joins the category list in the same transaction when missing. A category already set and an exported row are left alone. Any refusal writes nothing.

A pair rule (`pair_rules`) remembers which wallet the user chose for rows like one: the row's account, a `contains` or `exact` pattern on its description, and the other account. It is stored only with the pair or mirror it came from, and is checked against it: a trimmed, non-blank pattern that matches the source row under `MatchMode.Matches`, a valid mode, both accounts stored and different, the account being the source row's and the other account the other side's. `AddPairs` takes a rule only with exactly one pair. A rule equal to a stored one (same account, mode, pattern and other account) is refused, in Go and by the unique index `pair_rule_once`, and the pair or mirror it came with is not stored. `PairRules` lists them by ID; `RemovePairRule` of a zero or unknown id is an error. `PairPartners(account)` maps the account's live-paired rows to the other side's account; an empty account ID is an error. Partial unique indexes keep a row in at most one live pair, and `CHECK` constraints back the Go checks.

**Why:** the ledger is the last place every pair passes through, so its invariants hold even if pairing or the page sends something stale. A blank pattern, a zero ID or an empty source id would match everything or nothing silently, so each is refused. Pairing never overwrites a category the user chose and never touches a row already in Spendee.

## Unpairing is remembered

*Where:* `internal/ledger/pairs.go` · *Updated:* 2026-11-29

`Unpair(id)` refuses an unknown or already-refused pair and one whose both sides are exported. An `id`, `amount` or `user` pair stays in `pairs` with `refused = 1`, so `AddPairs` never makes it again, and each unexported side goes back from `Transfer` to uncategorized. A `mirror` pair is deleted with its generated row (and the generated statement and file once they hold no rows). `mirror_refusals` records the source row and the mirrored wallet, so `AddMirrorRows` refuses that row for that wallet from then on, and the source goes back to uncategorized when unexported. When the generated row is exported, unpairing is refused: `the mirrored row in wallet "…" is already in Spendee, so this transfer can't be unpaired`. `MirrorRefusals` lists the refusals.

**Why:** an automatic pair the user undid must not come back on the next pairing run. There are two refusal tables because a mirror's generated row is gone after unpairing, and a `pairs` row must reference two stored rows.

## Mirrored accounts and generated rows

*Where:* `internal/ledger/accounts.go`, `internal/ledger/mirror.go` · *Updated:* 2026-11-29

An account of kind `mirrored` is a Spendee wallet finex has no statements for (a GIC, for example), whose rows are the opposite of tracked rows the user sends to it. It needs a non-blank `Institution`, no `Formats` and no `Match`, and skips the parser registry checks. Once an account has rows, its kind can't change to or from `mirrored`.

`AddMirrorRows(account, sourceIDs, rule, at)` reads the target inside its SQL transaction and refuses a target that isn't a stored mirrored account, an empty list, a zero or repeated ID, and a source that isn't a stored row of a tracked account in the target's currency, has a zero amount, is exported, is categorized other than `Transfer`, is in a live pair, or is refused for that wallet in `mirror_refusals`. A rule needs exactly one source and is checked as for pairs, with the mirrored account as the other side. In one SQL transaction it writes one `files` row (`sha` = `mirror:` + the hex SHA-256 of the account ID and the sorted source IDs, name `Mirrored rows`, parser `mirror`), one `statements` row (`id_method` `manual`, from the earliest to the latest source date, no opening, closing or problems), one row per source (the negated amount, the same date, posting date and description, source id `mirror/<sourceID>`, category `Transfer`), one `mirror` pair per source with the negative row as out, `Transfer` on each uncategorized source and in the category list, and the rule. It returns the number of rows added.

A generated statement keeps the From and To it was written with when one of its rows is unpaired and deleted, so its period can be wider than its remaining rows. It has no opening or closing balance, so reconciliation never reads that period.

**Why:** a generated file and statement mean every reader of `txns` (the wallet view, export, the opening-balance logic) handles mirrored rows unchanged, and `txns.statement_id` stays `NOT NULL` with no table rebuild. The `mirror:` prefix keeps the generated SHA apart from any real file's hash.

## Query helpers keep the empty-result contract

*Where:* `internal/ledger/records.go` · *Updated:* 2026-11-30

List reads (`Accounts`, `Txns`, `Pairs` and the rest) go through `queryAll`, which returns nil when there are no rows. Map reads (`Labels`, `PairPartners`, `StatementFiles`, `BatchDates`) go through `queryMap`, which returns an empty, non-nil map. Both, and `exists` (a `SELECT EXISTS` check), take one `querier` interface that `*sql.DB` and `*sql.Tx` both satisfy, so the reads inside `RemoveAccount` use them too. Per-row decoding stays in each read's scan function. `loadPair` reads one pair inside a transaction and words the unknown-id error; `unmirror` is the delete-pair, delete-generated-row, record-refusal sequence shared by `Unpair` and `ReplaceMirror`. `TestEmptyReadsNilSlicesEmptyMaps` pins the empty results.

**Why:** the same query loop was written twelve times. Two typed generic helpers keep each read's SQL in plain view; a reflection-based scanner was rejected as harder to read.

## `FileSHA` and `MatchMode.Valid` are the single sources

*Where:* `internal/ledger` · *Updated:* 2026-11-30

`ledger.FileSHA(data)` is the one place a file's SHA-256 key is computed, including the `mirror:` key of a generated file. `MatchMode.Valid` is the one check for a known match mode.

**Why:** each was hand-written in several places, and a second copy could drift from the key the ledger stores.

## `ledgertest` holds the shared test helpers for packages above ledger

*Where:* `internal/ledger/ledgertest` · *Updated:* 2026-11-30

`ledgertest` is imported only from `_test.go` files of `pairing`, `export`, `ingest`, `categorize` and `appcore`. It has `Open` (temp ledger, closed with the test), `Txns`, `Pairs`, `SetCategory`, `Store` (rows as one file, one statement per account; returns the new row ids), and `WiseFixture` and `IngestWise` (a Wise testdata file, checked against its proof and stored). Tests inside package `ledger` keep their own helpers, because importing `ledgertest` from there is an import cycle.

**Why:** the same temp-ledger setup and row-storing code was written out in eight test files. One copy keeps a fix in one place.
