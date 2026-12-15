# Ingest

## A dropped file becomes a preview, then is committed whole

*Where:* `internal/ingest` · *Updated:* 2026-12-14

`Prepare(registry, ledger, file)` writes nothing. It is `Check(registry, ledger, Parse(registry, file))`. `Parse` uses no ledger: it hashes the file, detects the parser (`Unsupported` carries the parser's hint), and parses. `Check` sets `Duplicate` when the ledger has that content under any name; otherwise it is `Rematch` with nothing picked: each statement gets the account that identifies it by itself, then `Revise` checks it. `Commit(registry, ledger, preview, now)` stores the file and all its statements in one `ledger.Ingest` call, or nothing.

`Commit` refuses a duplicate, an unsupported or unreadable file, and a statement with no account, an account outside its candidates, a missing period, or a refusal (below) for the account chosen at commit time. A file that parses to zero statements (an unused Wise balance) is committed as the file row only, so dropping it again is a duplicate. A statement whose balances don't add up is committed with its problems stored, so it stays visible until the user accepts it. `Commit` runs `Revise` on the Preview first, so `reconcile.Check` runs again with the parser's proof, looked up by `ParserID`, and the Preview's own `Problems` and `Refused` are ignored; a refusal comes back as `statement N: <Refused>`.

**Why:** `Parse` is the slow step, since it may run pdftotext, and needs no ledger, so the app runs it without holding its lock; `Check` is quick and runs under it. The preview is the user's chance to check and correct the parse before anything is stored, and whole-file commits keep half-ingested statements out. The Preview travels through the page, where a field can be dropped or edited, so `Commit` trusts only what it can work out again: a lost `Problems` would store a red statement as clean and let export through, and a `Refused` worked out for the automatic account says nothing about the account the user picked instead.

## Matching a statement to an account

*Where:* `internal/ingest` · *Updated:* 2026-11-28

An account fits a statement when its `Formats` include the parser, and its `Currency` and `Kind` equal the statement's, and the identifier read from the file (card last four, Wise balance id) ends with any item of the account's comma-separated `Match`, ignoring case. A statement with no identifier (a Wise export renamed `export.csv`) fits every account with that format and currency, and so does an account whose `Match` has no items; a blank item fits nothing by suffix. `AccountID` is filled only when the statement has an identifier and exactly one account fits by suffix; otherwise the user picks from `Candidates`. `Commit` recomputes the candidates and refuses an account outside them.

The stored `IDMethod` is the parser's (`content` or `filename`) when the account is the automatic match and the parser gave the period. A user-picked account, or a period the parser left empty (`NeedsPeriod`, exported so a Preview keeps it through a JSON round trip), makes it `manual`.

**Why:** a renamed file, two accounts with one suffix, or an account with no `Match` must never be guessed into the wrong wallet; a second card's statement would otherwise slip into the one account with no `Match`. Restricting the pick to candidates stops a CAD statement landing in a USD account. Matching on kind lets one parser serve chequing and savings. `manual` records that a person made the link. Every parser sets `Kind`: `Prepare` refuses a statement with none, and `match` fits such a statement to no account, since an empty field matches nothing.

## Rows inside the first export's opening are refused

*Where:* `internal/ingest` · *Updated:* 2026-11-27

Once an account has been exported, a statement for it is refused when it holds new rows posted before the account's export anchor (`ledger.ExportAnchor`), the `From` of the statement whose printed `Opening` the first export used. A row's posting date is compared, or its date when it has none. A row is new when its `SourceID` isn't stored for the account or it has none. `Refused` names the count and the anchor (`2 new rows are posted before 2024-01-01, where this account's first export opened.`); rows on or after the anchor are accepted. `Commit` recomputes it for the account chosen then.

**Why:** the wallet's starting amount (recorded with its first export and set in Spendee) already includes every row posted before the anchor, whatever its transaction date, and Spendee can't undo an import, so exporting such a row would count it twice. A guard on the earliest exported row's transaction date would let in a row dated after a card purchase made before the period but posted before the anchor. Rows whose `SourceID` is stored are skipped by dedupe, so an overlapping re-download is still accepted. A row with no `SourceID` always counts as new here; a re-download repeating such rows is caught first by the next check.

## A statement already imported for the same period is refused

*Where:* `internal/ingest` (`samePeriod`) · *Updated:* 2026-12-15

A statement is refused when the account has a stored statement with the same From and To and every row of the new one is already stored: by `SourceID` with the same date, amount and description, or, for a row without one, by those details in a statement of that period. `Refused` names the earlier file (`this statement is already imported as "…": same period, and every row is already stored`). A statement with no rows is refused for a stored period too (`…: same period, and this file has no rows`), since it adds nothing. It runs first of the refusals, in `Prepare` and again in `Commit`.

A statement with another period passes, even when it overlaps and all its rows are known, and so does one with any new row. A known `SourceID` with other details goes on to the ledger's `ErrConflict`, which names the difference.

**Why:** a re-download can differ in bytes, so the SHA check misses it, and the ledger's dedupe by `SourceID` would store a second statement with no rows of its own, whose balances look off by the period's net change. Only an exact period counts because rows posted late are often repeated in the next statement, which must still be imported.

## A statement of another format over the same days is refused

*Where:* `internal/ingest` (`otherFormat`) · *Updated:* 2026-12-15

A statement is refused when its account stores a statement read by another parser whose period shares a day with it. `Refused` names the earlier file and its format (`its dates overlap "download.qbo", which is another format (RBC chequing QBO). Adding both would count the same transactions twice. Remove that file first, or leave this one out.`). It runs after the same-period check, in `Prepare`, `Revise` and `Commit`, whichever format came first. No format is exempt: RBC chequing's QBO and PDF are the only two that can share a wallet, since an account takes formats of one institution and kind (Wealthsimple Cash is chequing, its activities export investment).

**Why:** two formats give one transaction different ids and descriptions, so neither the `SourceID` dedupe nor the re-import check sees the repeat, and each file adds up on its own.

## Rows without an id imported again from another file are refused

*Where:* `internal/ingest` (`reimported`) · *Updated:* 2026-12-15

A statement is refused when the account has a stored statement whose period overlaps it and at least one of its rows without a `SourceID` equals a row of that statement (same date, amount and description). `Refused` names the count and the earlier file (`1 row without a transaction id looks already imported from "statement_11111111_CAD_2024-01-01_2024-01-31.csv", whose period overlaps this one. Adding it again would count it twice.`). It runs before the opening check, in `Prepare` for the automatic match and again in `Commit` for the chosen account. Confirming a genuine repeat is left to the user in the UI.

**Why:** one statement downloaded twice can differ in bytes (a PDF's creation time), so the SHA check misses it. Rows with a `SourceID` are deduped by the ledger, but rows without one (some RBC Visa credits and payments) would be stored twice, each copy reconciles on its own and the chain check skips two copies of one period, so nothing else would catch the wallet being off. Requiring an overlapping period keeps other periods out. The cost: a real repeat purchase (same day, amount and merchant) in an overlapping download blocks the file until the user confirms it.

## Revise re-checks an edited preview

*Where:* `internal/ingest` · *Updated:* 2026-12-15

`Revise(registry, ledger, preview)` returns a copy with each statement's `Candidates`, `Problems`, `Refused` and `Known` (see "Each statement counts the rows its wallet already has") recomputed from its `St` and `AccountID`, so the files screen shows the outcome of an account pick or period before Commit. `Refused` is empty while `AccountID` is empty (the needs-account state), `this file doesn't fit account "<id>"` when the account isn't a candidate, and otherwise the refusals above. `AccountID`, `St` and `NeedsPeriod` are kept as given. A preview with `Duplicate`, `Unsupported` or `Err` set comes back unchanged; an unknown parser or ledger error sets `Err`.

**Why:** an edited preview carries choices that can't be believed, so `Revise` takes only `St` and `AccountID` and re-reads the ledger. `Commit` still re-checks everything, since the ledger can change after the last `Revise` and a forged preview never calls it.

## Each statement counts the rows its wallet already has

*Where:* `internal/ingest` (`knownRows`) · *Updated:* 2026-12-15

`Planned.Known` is how many rows `ledger.Ingest` would count as `AlreadyKnown` for the chosen account: their `SourceID` is stored there with the same date, amount and description. It is 0 with no account. A row without a `SourceID` never counts.

**Why:** a statement whose rows are all known would be stored empty, and its card looks normal otherwise. Using the ledger's own test keeps the count equal to what the commit does.

## Hold decides whether a file may be committed without a click

*Where:* `internal/ingest/hold.go` · *Updated:* 2026-12-15

`Hold(registry, ledger, preview, waiting)` returns the first reason a file must wait for the user, or `""`. Every statement must have rows (or be a quiet month, below), be identified by its account number as exactly one wallet's, carry its dates, not be refused, have printed balances that add up, share no day with a stored statement of the wallet, another waiting file or another statement in the file, and have a row that isn't known. A file with no statements waits. It runs `Revise` on the preview first, so a stale or forged `Problems`, `Refused` or `Known` counts for nothing. A duplicate or unreadable preview is an error.

A format with `ProofFinal` or `ProofNone` always waits, with the reason for missing balances. RBC QBO is one: its parser works the opening out from the closing. A `ProofRunning` statement with one row waits for the same reason: a parser may work the balances out from the rows, and then one row always agrees with itself.

**Quiet months:** a statement with no rows passes only when the parser set `NoActivity`, which means the bank says in words that there were no transactions, and it starts after the wallet's last stored statement and opens on that one's closing balance (`followsLast`). All the other rules apply too. RBC savings is the only format that sets it. The statement folder commits new files oldest first, so several quiet months arriving together each find the one before.

Three limits. Wise prints a balance per row but no opening, so its opening is worked out from the oldest row: a Wise file that passes has every row checked except that one's amount. And a waiting file with no wallet or no dates holds nothing back: a later file is judged on its own rules, and the waiting one is checked against the ledger when the user commits it. And a download that stalls for 5 seconds under its final name can look finished: a Wise file cut between two rows still adds up, since it lists the newest row first, and its name gives the whole period. The complete file then waits, because its dates overlap. Browsers write to a temporary name, so this needs another program saving into the folder.

**Why:** nobody looks at such a commit, so a rule that can't fail doesn't count as passed. A derived opening always adds up, and `ProofNone` reports no problems because it checks nothing. Overlap compares days, with both ends included, because two downloads that share a day may share rows. An empty statement adds nothing that could be checked row by row, so it must fit the chain of balances; a file whose rows were merely not found must still wait.

## The files screen keeps previews in Go

*Where:* `internal/appcore/files.go`, `internal/appcore/zipfiles.go`, `cmd/finex/frontend/src/files.ts` · *Updated:* 2026-12-15

Files enter by a drop anywhere in the window (`OnFileDrop`) or "or pick files" (`appcore.StatementExts` and `.zip`), or from the statement folder (`app.md`, "The statement folder"). `AddFiles` reads them in the background, at most 4 at once (`maxExtract`; see "Files load in the background" in `app.md`), emitting `file:prepared` as each is listed and again as each is ready, and returns views in drop order. The Preview stays in the Core, keyed by SHA, and never comes from the page; the page gets a `FileView` and sends back only an account pick and period dates per statement (`EditFile`), which Go applies to its copy and stores `ingest.Revise` of. A period the parser read can't be edited. `PendingFiles`, called each time the screen shows, revises every file that isn't `committed`, `duplicate`, `unsupported` or `error`, so an account added on Wallets after the drop appears among the candidates. `CommitFile` calls `ingest.Commit` on the stored copy, then `Core.pairAll`, which re-checks the rules and pairs (`Categorized` counts rows the rules changed across the whole ledger, since rules also reach older rows), and keeps the file as `committed` with its row counts.

While its file is read an entry is `reading`. Once read, a status is the first that applies: `duplicate`, `unsupported`, `error`, `needs-account`, `needs-period` (no From or To), `refused`, `red`, `balanced`. A file with no statements is `balanced` ("No transactions in this file."). Only `red` and `balanced` files can be committed; `committed`, `duplicate`, `unsupported` and `error` files can't be edited.

**Zip files:** a `.zip` is opened in memory (never extracted to disk) and each regular file in it becomes its own item with its own SHA, duplicate check and `Prepare`, so re-dropping a zip refuses each file as already listed or ingested. Folders in the zip are flattened. The card is named `<zip> › <entry>` while parsers get the entry's base name, since they read account and period hints from it. Folders, `__MACOSX/` content and entries whose base name starts with `.` are skipped. A zip inside a zip gets an `error` card ("A zip inside a zip isn't opened. Unzip it first."). A zip with more than 500 entries (`maxZipEntries`) or a declared total over 200 MB (`maxZipBytes`) is refused whole as one `error` card, and a `.zip` over 200 MB is refused after a `Stat`, unread. Each entry is read through `io.LimitReader` at its declared size plus one byte, and an entry unpacking past its declared size is an error. A corrupt zip gives one `error` card with the first line of the `archive/zip` error; a zip with nothing usable gives "The zip has no files to import."

A file whose SHA is already pending, or repeated in one drop, shows as a duplicate naming the file already listed; that view has no SHA and isn't stored, so it can't replace, commit or discard the original. A `committed` entry isn't pending: dropping that file again replaces the entry and `Prepare` decides, so a file the ledger still has is a `duplicate` naming the earlier ingest, and one freed by removing its account is prepared again. An unreadable path or a folder also gets a view with no SHA, but it is stored, with its source, so it can be retried (`app.md`, "Retry a failed file").

**Why:** the page is untrusted, so a preview sent there and back could carry a forged account or dropped problems; keeping it in Go means only edits cross the boundary and `Commit` re-checks them. `pdftotext` is the slow step, and 4 at once keeps a large drop quick without flooding the machine. The ledger, not the list, is the authority on what was ingested, so removing an account and re-dropping its file works.

## A mirrored wallet takes no statement

*Where:* `internal/ingest/ingest.go` · *Updated:* 2026-11-29

`Revise` and `Commit` refuse a statement whose chosen account is a mirrored wallet, even one the page names by hand: `wallet "…" is mirrored: it has no statements`. The check runs before the candidate check, so the sentence says why instead of "doesn't fit".

**Why:** a mirrored wallet's rows are only generated from tracked rows by `ledger.AddMirrorRows`; a real statement in it would double those rows.

## Rematch gives a waiting statement the account that now fits

*Where:* `internal/ingest` (`Rematch`), `internal/appcore/files.go` (`reviseFiles`) · *Updated:* 2026-12-05

`Rematch` is `Revise` after giving each statement with no account the one account that identifies it by itself; `Check` is `Rematch` at drop time. A statement that has an account keeps it, and so does one the caller lists in `picked`. `PendingFiles` revises unsettled files with `Rematch`, so an account added or saved after the drop (Wallets' new wallet from a statement, or a hand-made one) takes the waiting statement without a second drop. `reviseFiles` passes as `picked` every statement the user edited, since an edit always sets the account. `EditFile` uses `Revise`.

**Why:** `Revise` keeps the account the preview had, so a file dropped before its account existed stayed at "Needs an account" and showed the new account only as a candidate to pick. A user's pick of "no account" is a decision, so neither an edit nor a later list revise or restart undoes it.
