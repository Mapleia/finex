## RBC chequing QBO is read with a small tokenizer

*Where:* `internal/parsers/rbcqbo` · *Updated:* 2026-11-28

The parser splits the file on `<`. `TAG>value` gives the trimmed, HTML-unescaped value up to the next `<`, and `</TAG>` closes an aggregate. An empty-valued tag opens an aggregate when the file closes that tag somewhere and the next token is not its own close; otherwise it is an empty leaf. The same code reads SGML files (leaf tags never closed) and XML-style ones (every tag closed). It reads `<STMTRS>` with `CURDEF`, `BANKACCTFROM` (`ACCTID`, `ACCTTYPE`), `BANKTRANLIST` (`DTSTART`, `DTEND`, each `STMTTRN`) and `LEDGERBAL/BALAMT`. Dates keep the first eight digits (`YYYYMMDD`); time and zone are ignored. `TRNAMT` may carry a leading `+`. Detect requires the OFX header, `<FI><ORG>` containing `RBC` (assumed; constant `rbcMarker`) and a `<STMTRS>`, so card files (`<CCSTMTRS>`) are not claimed. Parse refuses a missing, repeated or empty header value, an `ACCTTYPE` other than `CHECKING`, a currency `money` does not know, more than one `<STMTRS>`, a `STMTTRN` outside `BANKTRANLIST` or left unclosed, any leaf directly in `BANKTRANLIST` other than `DTSTART` and `DTEND`, and a row with a missing tag, an empty `FITID` or an unreadable date or amount.

**Why:** OFX 1.x SGML leaves leaf tags unclosed, so `encoding/xml` cannot read it, and a third-party OFX library is outside the dependency policy. The tags finex needs fit in a short walk.

## RBC QBO rows are keyed by FITID

*Where:* `internal/parsers/rbcqbo` · *Updated:* 2026-11-28

Each row's `SourceID` is its `FITID`. Later QBO downloads overlap earlier ones, and the ledger's source-id dedupe drops the repeated rows. A file that repeats a `FITID` is refused, since the ledger would otherwise drop a real row.

**Why:** `FITID` dedupe is best-effort. It removes overlap without comparing dates and amounts, but a bank can issue new `FITID`s for the same rows in a later download, and those rows then count twice. The account-level final-balance check catches that: export stays blocked until the rows add up to the latest closing balance.

## RBC QBO opening balance is derived; the account-level final check is the proof

*Where:* `internal/parsers/rbcqbo` · *Updated:* 2026-11-28

A QBO file carries only the ledger balance as of the download (`<LEDGERBAL><BALAMT>`). `Closing` is that balance, and `Opening` is `Closing` minus the sum of the file's rows, so each statement adds up by construction. The parser's proof is `ProofFinal`: the real check is the account-level one, which blocks export until the account's rows add up to the closing balance of its latest statement. One file gives one statement, even when it spans years. `From` and `To` are the `DTSTART` and `DTEND` dates, and rows are sorted oldest first (stable, since RBC lists newest first).

**Why:** RBC's QBO has no opening balance, so a per-statement check proves nothing; only the account's running total against what RBC shows today can catch a missing or doubled row.

## RBC QBO description is NAME / MEMO

*Where:* `internal/parsers/rbcqbo` · *Updated:* 2026-11-28

A row's `Description` is `NAME`, or `NAME + " / " + MEMO` when `MEMO` is non-empty, for example `Interac purchase - 0005 / SAMPLE BOOKSTORE`.

**Why:** RBC puts the transaction type in `NAME` and the merchant in `MEMO`; either alone is too vague for categorization.
