# Parsers

`internal/statement` and the format parsers under `internal/parsers/`.

## The registry picks the parser with the highest confidence

*Where:* `internal/statement` · *Updated:* 2026-11-26

Each parser has a `Detect` function that returns `None`, `Name` (the file name looks right) or `Content` (the file's text matched). `Registry.Detect` asks every parser and returns the one with the highest confidence. If two or more parsers tie at the highest level above `None`, it returns `ErrAmbiguous` instead of choosing. If every parser says `None`, it returns an `*UnsupportedError`. `Registry.Add` panics on a duplicate parser ID, and `All` returns parsers in registration order.

**Why:** A wrong guess would file a statement under the wrong institution and corrupt its balance proof, so a tie is an error the user resolves, never a silent pick by registration order. A duplicate ID is a programming mistake that shows up at start-up, so a panic is enough.

## Reject hints explain a wrong export from a known institution

*Where:* `internal/statement` · *Updated:* 2026-11-26

A parser may set `Reject`. When no parser claims a file, the registry calls each `Reject` and puts the first non-empty answer in `UnsupportedError.Hint`, for example "use balance statements". `Reject` is never consulted when some parser claims the file.

**Why:** Some institutions offer several exports and only one carries what the engine needs. "Unsupported file" leaves the user guessing, while the hint says which file to download.

## `File.Text` is memoized per pdftotext mode

*Where:* `internal/statement` · *Updated:* 2026-11-26

`NewFile` wraps the PDF extractor so that `Text(mode)` runs it once per mode (`-raw`, `-table`) and returns the stored text afterwards. A failed extraction is not stored. With a nil extractor, `Text` returns an error.

**Why:** Every parser's `Detect` reads the file's text, and then `Parse` reads it again. Running `pdftotext` once per parser would make dropping a file several times slower. Failures are left out of the cache so a retry runs the tool again. The extractor is passed in so `statement` stays free of `pdftext` and tests can supply fake text.

## Wise balance statements are read one currency per file

*Where:* `internal/parsers/wise` · *Updated:* 2026-11-26

The `wise-balance-csv` parser reads the CSV that Wise exports per currency balance. It claims a file at `Content` confidence when the header has both `TransferWise ID` and `Running Balance`, finds columns by header name, and accepts a leading UTF-8 BOM. The `Date` column is `DD-MM-YYYY`. Wise lists rows newest first, so the parser reverses them to oldest first. Every row keeps its `TransferWise ID` as `SourceID` and its running balance as `Balance`. `Opening` is the oldest row's balance minus its amount, and `Closing` is the newest row's balance, so the proof is `opening + Σ amounts = closing` with a check on every row. Amounts go through `money.Parse` with the currency's decimals. A file that mixes currencies is an error. Card foreign-exchange columns are not read yet.

The account (balance id) and period come from the file name `statement_<id>_<CUR>_<from>_<to>.csv`, and the currency comes from the rows. When the name doesn't match, `Account` and `IDMethod` stay empty so the user picks the account, and the period is the first and last row dates. A header with no rows (a balance that was never used) gives zero statements and no error.

**Why:** The running balance is the strongest proof any format offers, so the parser keeps it on every row rather than only at the ends. The file name is the only place the balance id appears, and a renamed file must not guess an account. A balance with no rows is a normal file, so it is skipped rather than reported as a failure.

## Wise's transaction-history export is refused with a hint

*Where:* `internal/parsers/wise` · *Updated:* 2026-11-26

Wise offers a second CSV, the transaction history, whose header starts `ID,Status,Direction,"Created on"`. It has no running balance, so the parser's `Detect` returns `None` for it. Its `Reject` returns a hint to download the balance statement for each currency instead.

**Why:** Without a running balance, the engine cannot prove that the rows are complete. The hint tells the user which Wise download to use.
