# Ingest

## A dropped file becomes a preview, then is committed whole

*Where:* `internal/ingest` · *Updated:* 2026-11-27

`Prepare(registry, ledger, file)` writes nothing. It hashes the file (SHA-256) and stops with `Duplicate` set when the ledger already has that content under any name. Otherwise it detects the parser (`Unsupported` carries the parser's hint, such as Wise's "download the balance statement" for a transaction-history export), parses the file, runs `reconcile.Check` on each statement, and matches each statement to the set-up accounts. `Commit(registry, ledger, preview, now)` stores the file and all its statements in one `ledger.Ingest` call, or nothing.

`Commit` refuses a duplicate, an unsupported or unreadable file, and any statement with no account, an account outside its candidates, a missing period, or a refusal (below) for the account chosen at commit time. A file that parses to zero statements (an unused Wise balance) is committed as the file row only, so dropping it again is recognised as a duplicate. A statement whose balances don't add up is still committed, with its problems stored, so it stays visible until the user accepts it. `Commit` runs `reconcile.Check` again with the parser's proof (looked up by `ParserID` in the registry) and stores those problems; it ignores the Preview's `Problems` and `Refused`.

**Why:** the preview is the user's chance to check and correct the parse before anything is stored, and committing whole files keeps the ledger free of half-ingested statements. The Preview travels through the page and back, where a field can be dropped or edited, so `Commit` trusts only what it can work out again: a lost `Problems` would store a red statement as clean and let export through, and a `Refused` worked out for the automatically matched account says nothing about the account the user picked instead.

## Matching a statement to an account

*Where:* `internal/ingest` · *Updated:* 2026-11-28

An account fits a statement when its `Formats` include the parser, its `Currency` equals the statement's, its `Kind` equals the statement's `Kind`, and the identifier read from the file (card last four, Wise balance id) ends with any item of the account's comma-separated `Match`, ignoring case. One account can so take the statements of a replaced card under both numbers. A statement with no identifier, such as a Wise export renamed to `export.csv`, fits every account with that format and currency, and so does an account whose `Match` has no items. A blank item fits nothing by suffix. `AccountID` is filled in only when the statement has an identifier and exactly one account fits it by suffix. Otherwise the user picks from `Candidates`. `Commit` works the candidates out again from the ledger and refuses an account outside them.

The stored `IDMethod` is the parser's (`content` or `filename`) when the account is that automatic match and the parser gave the period. A user-picked account, or a period the parser left empty (`NeedsPeriod`), makes it `manual`. `NeedsPeriod` is an exported field so a Preview keeps it through a JSON round trip to the page.

**Why:** a renamed file, two accounts with the same suffix, or an account set up with no `Match` must never be guessed into the wrong wallet. A second card's statement would otherwise slip into the one card account that has no `Match`. Restricting the pick to candidates stops a CAD statement landing in a USD account. Matching on kind lets one parser serve chequing and savings: with no `Match` set, a savings statement is offered only to the savings account, and two accounts sharing an identifier are told apart by kind. `manual` records that a person, not the file, made the link. Every parser sets `Kind`, so `Prepare` refuses a file with a statement that has none (`parser "x" gave statement 1 no account kind`), and `match` fits such a statement to no account: an empty field matches nothing.

## Rows inside the first export's opening are refused

*Where:* `internal/ingest` · *Updated:* 2026-11-27

Once an account has been exported, a statement for it is refused when it holds new rows posted before the account's export anchor (`ledger.ExportAnchor`): the `From` of the statement whose printed `Opening` the first export used. A row's posting date is compared, or its date when it has none. A row is new when its `SourceID` isn't stored for the account yet, or when it has no `SourceID`. `Refused` names the count and the anchor, for example `2 new rows are posted before 2024-01-01, where this account's first export opened.` Rows posted on or after the anchor are accepted and exported normally. `Commit` works the refusal out again for the account chosen at that point, since the user may have picked it after `Prepare`.

**Why:** the first export sent Spendee an opening balance equal to that statement's printed `Opening` less the stored rows posted before its `From`, so every row posted before the anchor is already inside it, whatever its transaction date. Exporting such a row on top would count it twice, and Spendee can't undo an import. The guard uses the opening's own date basis: a guard on the earliest exported row's transaction date lets in a row dated after a card purchase made before the period but posted before the anchor. Rows whose `SourceID` is already stored are skipped by dedupe, so an overlapping re-download of rows with a `SourceID` is still accepted. A row without a `SourceID` can't be recognised that way, so it always counts as new here; a re-download that repeats such rows is caught first by the check for a statement imported again from another file.

## A statement imported again from another file is refused

*Where:* `internal/ingest` · *Updated:* 2026-11-27

A statement is refused when the account already has a stored statement whose period overlaps it and at least one of its rows without a `SourceID` equals a row of that stored statement: same date, amount and description. `Refused` names the count and the earlier file, for example `1 row without a transaction id looks already imported from "statement_11111111_CAD_2024-01-01_2024-01-31.csv", whose period overlaps this one. Adding it again would count it twice.` The message is singular when the count is 1. This check runs before the first-export opening check, in `Prepare` for the automatic match and again in `Commit` for the chosen account. Resolving it, for instance confirming a genuine repeat, is left to the user in the app's UI.

**Why:** the same statement downloaded twice can have different bytes (a PDF with a new creation time), so the SHA check misses it. Rows with a `SourceID` are deduped by the ledger, but rows without one, such as some RBC Visa credits and payments, would be stored a second time. Each copy reconciles on its own and the chain check skips two copies of one period, so nothing else would catch it, and the wallet would be off by those rows. Requiring an overlapping period keeps statements of other periods out of the comparison. The cost is that a real repeat purchase (same day, amount and merchant) in an overlapping download blocks the file until the user confirms it.

## Revise re-checks an edited preview

*Where:* `internal/ingest` · *Updated:* 2026-11-27

`Revise(registry, ledger, preview)` returns a copy of the preview with each statement's `Candidates`, `Problems` and `Refused` worked out again from its `St` and `AccountID`, so the files screen can show the outcome of picking an account or setting a period before Commit. `Refused` is empty while `AccountID` is empty, which is the needs-account state and not a refusal. It is `this file doesn't fit account "<id>"` when the account is not among the candidates, and otherwise the refusal checks described above. `AccountID`, `St` and `NeedsPeriod` are kept as given. A preview with `Duplicate`, `Unsupported` or `Err` set comes back unchanged, and an unknown parser or a ledger error sets `Err`. Refusal messages are singular when the count is 1.

**Why:** an edited preview carries the user's choices, which can't be believed. `Revise` takes only `St` and `AccountID` from it and reads the ledger again, and `Commit` still re-checks everything on its own, because the ledger can change between the last `Revise` and the commit and a forged preview never calls `Revise` at all.

## The files screen keeps previews in Go

*Where:* `internal/appcore/files.go`, `cmd/finex/frontend/src/files.ts` · *Updated:* 2026-11-27

Files enter by a drop anywhere in the window, which Wails delivers to `OnFileDrop`, or through "or pick files" (`*.pdf;*.csv;*.qbo;*.xlsx;*.zip`). The drop zone's CSS property `--wails-drop-target: drop` only highlights the zone while a file is dragged over it. `AddFiles` reads each path and runs `ingest.Prepare` on at most 4 files at once (`maxExtract`), emitting `file:prepared` as each one is ready. A path ending in `.zip` (any case) is opened in memory by `internal/appcore/zipfiles.go` and never extracted to disk. Each regular file in it becomes its own item with its own SHA, duplicate check and `Prepare`, so re-dropping a zip refuses each file as already in the list or the ledger, and a file identical to one dropped separately is a duplicate. Folders inside the zip are flattened. The card is named `<zip> › <entry>` (for example `documents.zip › Visa Statement-1234 2024-01-04.pdf`), while the parsers get the entry's base name, since they read account and period hints from it. Folders, `__MACOSX/` content and entries whose base name starts with `.` are skipped without a card. A zip inside the zip is not opened; it gets an `error` card, "A zip inside a zip isn't opened. Unzip it first." A zip with more than 500 entries (`maxZipEntries`) or a declared total over 200 MB (`maxZipBytes`) is refused whole, as one `error` card named after the zip; each entry is read through `io.LimitReader` at its declared size plus one byte and errors if it is larger. A corrupt zip gives one `error` card with the first line of the `archive/zip` error, and a zip with nothing usable gives "The zip has no files to import." `AddFiles` returns the views in drop order with a zip's files in place, in entry order. The Preview stays in the Core, keyed by SHA, and never comes from the page. The page gets a `FileView` and sends back only an account pick and period dates per statement (`EditFile`). Go applies them to its stored copy and stores `ingest.Revise` of it. A period the parser read can't be edited. `PendingFiles`, which the page calls each time it shows the screen, runs `ingest.Revise` again on every file that isn't `committed`, `duplicate`, `unsupported` or `error`, so an account added on the Setup screen after the drop appears among the candidates. `CommitFile` calls `ingest.Commit` on the stored copy, then `categorize.ApplyRules`, and keeps the file in the list as `committed` with its row counts. The categorized count covers the whole ledger, since the rules also reach rows from earlier files.

A file's status is the first that applies: `duplicate`, `unsupported`, `error`, `needs-account` (a statement with no account), `needs-period` (a statement with no From or To), `refused`, `red` (reconciliation problems), `balanced`. A file with no statements is `balanced` with "No transactions in this file." Only `red` and `balanced` files can be committed, and `committed`, `duplicate`, `unsupported` and `error` files can't be edited.

A file whose SHA is already pending, or repeated in the same drop, is shown as a duplicate naming the file already in the list. That view has no SHA and isn't stored, so it can't replace, commit or discard the original. A `committed` entry doesn't count as pending: dropping that file again replaces the entry, and `Prepare` decides. If the ledger still has the file, it is a `duplicate` that names the earlier ingest; if removing its account freed it, it is prepared again. An unreadable path or a folder also gets a view with no SHA.

**Why:** the page is untrusted, so a preview sent there and back could carry a forged account or dropped problems. Keeping it in Go means only edits cross the boundary, and `Commit` re-checks those. `pdftotext` is the slow step, and 4 at once keeps a large drop quick without flooding the machine with processes. Commits run one at a time under the Core's lock. The ledger, not the list, is the authority on what was ingested, so removing an account and re-dropping its file works.

## A mirrored wallet takes no statement

*Where:* `internal/ingest/ingest.go` · *Updated:* 2026-11-29

`Revise` and `Commit` refuse a statement whose chosen account is a mirrored wallet, even one the page names by hand: `wallet "…" is mirrored: it has no statements`. The check runs before the candidate check, so the sentence says why instead of "doesn't fit".

**Why:** a mirrored wallet's rows are only generated from tracked rows by `ledger.AddMirrorRows`. A real statement in it would double those rows.
