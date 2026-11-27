# Ingest

## A dropped file becomes a preview, then is committed whole

*Where:* `internal/ingest` · *Updated:* 2026-11-27

`Prepare(registry, ledger, file)` writes nothing. It hashes the file (SHA-256) and stops with `Duplicate` set when the ledger already has that content under any name. Otherwise it detects the parser (`Unsupported` carries the parser's hint, such as Wise's "download the balance statement" for a transaction-history export), parses the file, runs `reconcile.Check` on each statement, and matches each statement to the set-up accounts. `Commit(ledger, preview, now)` stores the file and all its statements in one `ledger.Ingest` call, or nothing.

`Commit` refuses a duplicate, an unsupported or unreadable file, and any statement with no account, an account outside its candidates, a missing period, or a refusal (below). A file that parses to zero statements (an unused Wise balance) is committed as the file row only, so dropping it again is recognised as a duplicate. A statement whose balances don't add up is still committed, with its problems stored, so it stays visible until the user accepts it.

**Why:** the preview is the user's chance to check and correct the parse before anything is stored, and committing whole files keeps the ledger free of half-ingested statements.

## Matching a statement to an account

*Where:* `internal/ingest` · *Updated:* 2026-11-27

An account fits a statement when its `Formats` include the parser, its `Currency` equals the statement's, and the identifier read from the file (card last four, Wise balance id) ends with the account's `Match`. A statement with no identifier, such as a Wise export renamed to `export.csv`, fits every account with that format and currency. `AccountID` is filled in only when the statement has an identifier and exactly one account fits; otherwise the user picks from `Candidates`.

The stored `IDMethod` is the parser's (`content` or `filename`) when the account was that single automatic match and the parser gave the period. Anything the user supplied, the account or the period, makes it `manual`.

**Why:** a renamed file or two accounts with the same suffix must never be guessed into the wrong wallet. Restricting the pick to candidates stops a CAD statement landing in a USD account. `manual` records that a person, not the file, made the link.

## Rows older than the first export are refused

*Where:* `internal/ingest` · *Updated:* 2026-11-27

Once an account has an exported row, a statement for it is refused when it holds new rows dated before `ledger.FirstExportedDate`. A row is new when its `SourceID` isn't stored for the account yet, or when it has no `SourceID`. Dates are compared as `YYYY-MM-DD`. `Refused` names the count and the date, for example `2 new rows are dated before 2024-01-01, this account's first exported row.` `Commit` works the refusal out again for the account chosen at that point, since the user may have picked it after `Prepare`.

**Why:** the first export sent Spendee an opening balance that already includes everything before it. Exporting those older rows on top would count them twice. Rows already stored are skipped by dedupe, so an overlapping re-download is still accepted.
