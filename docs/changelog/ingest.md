# Ingest

## A dropped file becomes a preview, then is committed whole

*Where:* `internal/ingest` · *Updated:* 2026-11-27

`Prepare(registry, ledger, file)` writes nothing. It hashes the file (SHA-256) and stops with `Duplicate` set when the ledger already has that content under any name. Otherwise it detects the parser (`Unsupported` carries the parser's hint, such as Wise's "download the balance statement" for a transaction-history export), parses the file, runs `reconcile.Check` on each statement, and matches each statement to the set-up accounts. `Commit(registry, ledger, preview, now)` stores the file and all its statements in one `ledger.Ingest` call, or nothing.

`Commit` refuses a duplicate, an unsupported or unreadable file, and any statement with no account, an account outside its candidates, a missing period, or a refusal (below) for the account chosen at commit time. A file that parses to zero statements (an unused Wise balance) is committed as the file row only, so dropping it again is recognised as a duplicate. A statement whose balances don't add up is still committed, with its problems stored, so it stays visible until the user accepts it. `Commit` runs `reconcile.Check` again with the parser's proof (looked up by `ParserID` in the registry) and stores those problems; it ignores the Preview's `Problems` and `Refused`.

**Why:** the preview is the user's chance to check and correct the parse before anything is stored, and committing whole files keeps the ledger free of half-ingested statements. The Preview travels through the page and back, where a field can be dropped or edited, so `Commit` trusts only what it can work out again: a lost `Problems` would store a red statement as clean and let export through, and a `Refused` worked out for the automatically matched account says nothing about the account the user picked instead.

## Matching a statement to an account

*Where:* `internal/ingest` · *Updated:* 2026-11-27

An account fits a statement when its `Formats` include the parser, its `Currency` equals the statement's, and the identifier read from the file (card last four, Wise balance id) ends with the account's `Match`. A statement with no identifier, such as a Wise export renamed to `export.csv`, fits every account with that format and currency, and so does an account whose `Match` is empty. `AccountID` is filled in only when the statement has an identifier and exactly one account's non-empty `Match` is a suffix of it. Otherwise the user picks from `Candidates`. `Commit` works the candidates out again from the ledger and refuses an account outside them.

The stored `IDMethod` is the parser's (`content` or `filename`) when the account is that automatic match and the parser gave the period. A user-picked account, or a period the parser left empty (`NeedsPeriod`), makes it `manual`. `NeedsPeriod` is an exported field so a Preview keeps it through a JSON round trip to the page.

**Why:** a renamed file, two accounts with the same suffix, or an account set up with no `Match` must never be guessed into the wrong wallet. A second card's statement would otherwise slip into the one card account that has no `Match`. Restricting the pick to candidates stops a CAD statement landing in a USD account. `manual` records that a person, not the file, made the link.

## Rows older than the first export are refused

*Where:* `internal/ingest` · *Updated:* 2026-11-27

Once an account has an exported row, a statement for it is refused when it holds new rows dated before `ledger.FirstExportedDate`. A row is new when its `SourceID` isn't stored for the account yet, or when it has no `SourceID`. Dates are compared as `YYYY-MM-DD`. `Refused` names the count and the date, for example `2 new rows are dated before 2024-01-01, this account's first exported row.` `Commit` works the refusal out again for the account chosen at that point, since the user may have picked it after `Prepare`.

**Why:** the first export sent Spendee an opening balance that already includes everything before it. Exporting those older rows on top would count them twice. Rows whose `SourceID` is already stored are skipped by dedupe, so an overlapping re-download of rows with a `SourceID` is still accepted. A row without a `SourceID` can't be recognised that way, so it always counts as new here; a re-download that repeats such rows is caught first by the check for a statement imported again from another file.

## A statement imported again from another file is refused

*Where:* `internal/ingest` · *Updated:* 2026-11-27

A statement is refused when the account already has a stored statement whose period overlaps it and at least one of its rows without a `SourceID` equals a row of that stored statement: same date, amount and description. `Refused` names the count and the earlier file, for example `1 row without a transaction id looks already imported from "statement_11111111_CAD_2024-01-01_2024-01-31.csv", whose period overlaps this one. Adding it again would count it twice.` The message is singular when the count is 1. This check runs before the first-export check, in `Prepare` for the automatic match and again in `Commit` for the chosen account. Resolving it, for instance confirming a genuine repeat, is left to the user in the app's UI.

**Why:** the same statement downloaded twice can have different bytes (a PDF with a new creation time), so the SHA check misses it. Rows with a `SourceID` are deduped by the ledger, but rows without one, such as some RBC Visa credits and payments, would be stored a second time. Each copy reconciles on its own and the chain check skips two copies of one period, so nothing else would catch it, and the wallet would be off by those rows. Requiring an overlapping period keeps statements of other periods out of the comparison. The cost is that a real repeat purchase (same day, amount and merchant) in an overlapping download blocks the file until the user confirms it.

## Revise re-checks an edited preview

*Where:* `internal/ingest` · *Updated:* 2026-11-27

`Revise(registry, ledger, preview)` returns a copy of the preview with each statement's `Candidates`, `Problems` and `Refused` worked out again from its `St` and `AccountID`, so the files screen can show the outcome of picking an account or setting a period before Commit. `Refused` is empty while `AccountID` is empty, which is the needs-account state and not a refusal. It is `this file doesn't fit account "<id>"` when the account is not among the candidates, and otherwise the refusal checks described above. `AccountID`, `St` and `NeedsPeriod` are kept as given. A preview with `Duplicate`, `Unsupported` or `Err` set comes back unchanged, and an unknown parser or a ledger error sets `Err`. Refusal messages are singular when the count is 1.

**Why:** the page holds the preview between edits, so nothing it sends can be believed. `Revise` takes only `St` and `AccountID` from it and reads the ledger again, and `Commit` still re-checks everything on its own, because the ledger can change between the last `Revise` and the commit and a forged preview never calls `Revise` at all.
