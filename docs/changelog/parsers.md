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

The `wise-balance-csv` parser reads the CSV that Wise exports per currency balance. It claims a file at `Content` confidence when the header has both `TransferWise ID` and `Running Balance`, finds columns by header name, and accepts a leading UTF-8 BOM. The `Date` column is `DD-MM-YYYY`. Wise lists rows newest first, so the parser reverses them to oldest first. Every row keeps its running balance as `Balance`, and its `SourceID` is built from the `TransferWise ID` (see the next entry). `Opening` is the oldest row's balance minus its amount, and `Closing` is the newest row's balance, so the proof is `opening + Σ amounts = closing` with a check on every row. Amounts go through `money.Parse` with the currency's decimals. A file that mixes currencies is an error. Card foreign-exchange columns are not read yet.

The account (balance id) and period come from the file name `statement_<id>_<CUR>_<from>_<to>.csv`, and the currency comes from the rows. When the name doesn't match, `Account` and `IDMethod` stay empty so the user picks the account, and the period is the first and last row dates. A header with no rows (a balance that was never used) gives zero statements and no error.

**Why:** The running balance is the strongest proof any format offers, so the parser keeps it on every row rather than only at the ends. The file name is the only place the balance id appears, and a renamed file must not guess an account. A balance with no rows is a normal file, so it is skipped rather than reported as a failure.

## Wise SourceIDs carry a direction suffix

*Where:* `internal/parsers/wise` · *Updated:* 2026-11-27

A Wise row's `SourceID` is its `TransferWise ID` plus `/out` when the amount is negative or `/in` when it is positive, for example `CARD-9/out` for a charge and `CARD-9/in` for its refund. A row with an empty `TransferWise ID` gets an empty `SourceID`, so the ledger keys it by position. Within one file, `SourceID` is unique unless two rows of the same direction share an id, which the ledger refuses as a conflict even when the two rows are identical. Transfer pairing strips the suffix to match a currency conversion's `BALANCE-` id.

**Why:** Wise gives a card charge and its refund the same `TransferWise ID`. The ledger dedupes on (account, `SourceID`) and fails loudly when one id arrives with different details, so with the raw id a file holding both rows could never be ingested. Making the direction part of the key separates the two rows while keeping a re-downloaded corrected row detectable. Pairing needs the bare id, so it strips the suffix. A suffix on an empty id would give every id-less row of one direction the same key, `/in` or `/out`, and block the file.

## Wise's transaction-history export is refused with a hint

*Where:* `internal/parsers/wise` · *Updated:* 2026-11-26

Wise offers a second CSV, the transaction history, whose header starts `ID,Status,Direction,"Created on"`. It has no running balance, so the parser's `Detect` returns `None` for it. Its `Reject` returns a hint to download the balance statement for each currency instead.

**Why:** Without a running balance, the engine cannot prove that the rows are complete. The hint tells the user which Wise download to use.

## RBC Visa PDF statements are read from pdftotext's raw text

*Where:* `internal/parsers/rbcvisa` · *Updated:* 2026-11-28

`rbcvisa.Parser()` (ID `rbc-visa-pdf`, kind credit, proof per statement) reads the `-raw` text. Detect says `Content` when the text has `RBC`, `Visa` and `STATEMENT FROM`, and `Name` when the file is called like `Visa Statement-4321 2021-05-06.pdf`. The card's last four come from the masked number `1234 56** **** 4321`, or from the file name when the text lacks it (`IDMethod "filename"`). The opening balance is the `PREVIOUS ACCOUNT BALANCE $x` line and the closing balance the `NEW BALANCE $x` line; the payment slip's `NEW BALANCE MINIMUM PAYMENT ...` header is skipped because it has no amount on the same line. A row starts at a line `MMM DD MMM DD description` (transaction date, posting date), takes a 23-digit line as its `SourceID` and a `Foreign Currency-USD 16.40 Exchange rate-1.250000` line as its FX fields, and ends at its first `$x.xx` or `-$x.xx` line. A row-start line that itself ends in ` $x.xx` or ` -$x.xx`, such as `NOV 06 NOV 07 SAMPLE PAYMENT - THANK YOU -$100.00`, is a complete row: that trailing amount is split off the description, and a reference or FX line right after it still belongs to it. An amount inside the description is left alone. A row-start line that comes before the open row's amount is a parse error. Other lines inside a row are ignored. Currency is always CAD.

**Why:** `-raw` keeps each printed field on its own line, which is the simplest shape to walk. Only 23-digit references become `SourceID`: some credits carry a short reference instead, and a short code that repeats across statements would look like a corrected duplicate to the ledger, so those rows have no `SourceID` and are keyed by position. Some statements print a payment's amount on its dated line instead of on a line of its own, so only a trailing amount ends a row there. A second row start inside an open row would merge two rows into one, and the statement would only show up red with a wrong amount; failing the parse keeps an odd layout from being accepted with a note.

## RBC Visa amounts are negated into wallet sign

*Where:* `internal/parsers/rbcvisa` · *Updated:* 2026-11-26

The card prints a charge as positive and a payment as negative, and prints the owed balance as positive. The parser negates every row amount and both balances, so a $3.17 charge is `-317`, a `-$47.30` payment is `+4730`, and an owed $92.58 is `-9258`. The foreign amount is the printed magnitude, always positive, in the currency's decimals from `money.Decimals`; a foreign currency `money` does not know is a parse error naming it, since its decimals would be a guess. A rate printed with a leading dot, such as `.275000`, is stored as `0.275000`.

**Why:** The engine's proof is `opening + Σ amounts = closing` with positive meaning money into the wallet, and that only holds if rows and balances flip together.

## RBC Visa dates take their year from the statement's closing date

*Where:* `internal/parsers/rbcvisa` · *Updated:* 2026-11-26

Rows print `MMM DD` without a year. A row gets the year of the statement's `TO` date, minus one when its month is after the closing month, so in `STATEMENT FROM DEC 07, 2020 TO JAN 06, 2021` a `DEC 20` row is 2020-12-20 and a `JAN 02` row is 2021-01-02. The `FROM` date uses its own printed year, or the same rule when it has none.

**Why:** A statement spans at most about a month, so any month later than the closing month must be from the previous year. Deciding the year before building the date also keeps a Feb 29 row valid.
