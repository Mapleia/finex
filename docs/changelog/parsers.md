# Parsers

`internal/statement` and the format parsers under `internal/parsers/`.

## The registry picks the parser with the highest confidence

*Where:* `internal/statement` · *Updated:* 2026-11-26

Each parser's `Detect` returns `None`, `Name` (the file name looks right) or `Content` (the text matched). `Registry.Detect` returns the parser with the highest confidence, `ErrAmbiguous` when two or more tie above `None`, and an `*UnsupportedError` when all say `None`. `Registry.Add` panics on a duplicate parser ID.

A parser may set `Reject`. When no parser claims a file, the first non-empty `Reject` answer becomes `UnsupportedError.Hint`, for example "use balance statements". `Reject` is never consulted when some parser claims the file.

**Why:** a wrong guess would file a statement under the wrong institution and corrupt its balance proof, so a tie is an error the user resolves, never a pick by registration order. A duplicate ID is a programming mistake, so a start-up panic is enough. Some institutions offer several exports and only one carries what the engine needs; the hint says which one to download.

## `File.Text` is memoized per pdftotext mode

*Where:* `internal/statement` · *Updated:* 2026-11-26

`NewFile` wraps the PDF extractor so `Text(mode)` runs it once per mode (`-raw`, `-table`). A failed extraction is not stored, so a retry runs the tool again.

**Why:** every parser's `Detect` reads the text and `Parse` reads it again; running `pdftotext` per parser would make a drop several times slower. The extractor is passed in so `statement` stays free of `pdftext` and tests can supply fake text.

## Shared statement and money helpers for parsers

*Where:* `internal/statement`, `internal/money` · *Updated:* 2026-12-15

Rules that more than one parser needs live once, next to the type they act on:

- `statement.CivilDate(year, month, day)` dates a printed year, month name (short or full, any case) and day.
- `statement.YearlessDate(to, month, day)` dates a month and day printed without a year: the year of the statement's `To`, minus one when the month is after `To`'s month. `YearlessDates` does it for a row's transaction and posting dates. An impossible day (Feb 29 in a common year included) or unknown month is an error.
- `statement.Day(date, posted)` is a row's posting date, or its date when it has none.
- `File.IsPDF` checks the `%PDF-` header. `File.CSV(required...)` skips a UTF-8 BOM (`statement.UTF8BOM`), reads the header and returns the row reader and column indexes by name, or an error naming a missing required column; the CSV parsers use it to detect and parse. `Txn.SetForeign` fills the foreign fields and writes a leading "." rate as "0.".
- `statement.Only` finds a header value that must be printed, and `statement.Agreed` one that may be; both refuse a value printed twice with differences, naming it by its label and quoting nothing.
- `statement.ReadRows` signs rows printed without a sign. Each row lists its possible readings (amount, and the balance after it if printed); it returns the one combination that leads from the opening through every printed balance to the closing, or a `*ReadingError` naming the row where none or more than one fits. It follows paths keyed by balance, so rows with no balance between them stay cheap, and gives up as ambiguous past 65,536 balances at once.
- `Statement.Flow` sums rows into money in and money out (negative); `RowsSum` is their net.
- `money.DecimalsOf` returns a currency's decimals or `unsupported currency "XYZ"`; `money.Owed` parses a printed card balance and negates it into wallet sign.

Errors carry no package prefix; most parsers add theirs, and `wise` and `wsactivities` return `DecimalsOf`'s error as it is. Each parser's regexes, sections and sign rules stay local, since they are format-specific.

**Why:** the same lines were copied in two to five parsers and in reconcile. The year is chosen before the date is built, so the Dec-to-Jan rollover and a Feb 29 row in a January statement come out right everywhere.

## `parsers.Registry` lists nine parsers, and no fixture is claimed by two

*Where:* `internal/parsers` · *Updated:* 2026-12-15

The registry holds, in order: `rbcvisa`, `rbcqbo`, `rbcchequing` (chequing and savings), `wise`, `simplii` (chequing and savings), `simpliivisa`, `amexpdf`, `wscash`, `wsactivities`. `TestEachFixtureHasOneParser` wraps every `testdata` file as a drop would and requires that its folder's parser returns `Content` and every other parser `None`. Wise's transaction-history file must be claimed by no parser. A `testdata` folder missing from the test's folder-to-ID map fails the test.

**Why:** two parsers tied at `Content` give `ErrAmbiguous`, and a parser claiming another format's file would misread it. A new parser is caught here before a real drop does.

## Wise balance statements are read one currency per file

*Where:* `internal/parsers/wise` · *Updated:* 2026-11-30

The `wise-balance-csv` parser claims a file at `Content` when the header has `TransferWise ID` and `Running Balance`; columns are found by header name and a UTF-8 BOM is accepted. `Date` is `DD-MM-YYYY`. Wise lists rows newest first and the parser reverses them. Every row keeps its running balance. `Opening` is the oldest row's balance minus its amount and `Closing` the newest row's balance, so the proof is `opening + Σ amounts = closing`, checked on every row. A file that mixes currencies is an error. Card foreign-exchange columns are not read. A blank or unreadable Amount or Running Balance refuses the file, naming the row and the column (`wise: row 3: running balance: ...`).

The account (balance id) and period come from the file name `statement_<id>_<CUR>_<from>_<to>.csv`, and the currency from the rows. When the name doesn't match, `Account` and `IDMethod` stay empty so the user picks the account, and the period is the first and last row dates.

A header with no rows (a balance that was never used; Wise writes that file with no BOM and no line ending) gives zero statements and no error. The real-sample test expects zero statements only for such a file and fails when no real file held rows.

**Why:** the running balance is the strongest proof any format offers, so it stays on every row. The file name is the only place the balance id appears, and a renamed file must not guess an account. An unused balance is a normal file, not a failure.

## Wise SourceIDs carry a direction suffix

*Where:* `internal/parsers/wise` · *Updated:* 2026-11-30

A row's `SourceID` is its `TransferWise ID` plus `/out` for a negative amount or `/in` for a positive one (`CARD-9/out`, `CARD-9/in`). An empty `TransferWise ID` gives an empty `SourceID`, so the ledger keys the row by position. Two rows of one direction sharing an id are a ledger conflict even when identical. The parser sets `statement.Parser.SharedIDs`, so transfer pairing strips the suffix to match a currency conversion's `BALANCE-` id across two Wise balances; it is the only format that does.

**Why:** Wise gives a card charge and its refund the same id. The ledger dedupes on (account, `SourceID`) and fails loudly when one id arrives with different details, so with the raw id a file holding both rows could never be ingested. A suffix on an empty id would give every id-less row of one direction the same key and block the file.

## Wise's transaction-history export is refused with a hint

*Where:* `internal/parsers/wise` · *Updated:* 2026-11-26

Wise's second CSV, the transaction history (header starts `ID,Status,Direction,"Created on"`), has no running balance. `Detect` returns `None` and `Reject` hints to download the balance statement for each currency.

**Why:** without a running balance the engine cannot prove the rows are complete.

## RBC Visa PDF statements are read from pdftotext's raw text

*Where:* `internal/parsers/rbcvisa` · *Updated:* 2026-12-12

`rbcvisa.Parser()` (ID `rbc-visa-pdf`, kind credit, currency always CAD) reads the `-raw` text. Detect says `Content` when the text has `RBC`, `Visa` and `STATEMENT FROM`, and `Name` for a file called like `Visa Statement-4321 2021-05-06.pdf`. The card's last four come from the masked number, or from the file name when the text lacks it (`IDMethod "filename"`).

- **Period:** `STATEMENT FROM MMM D[, YYYY] TO MMM D, YYYY`, with a day of one or two digits (2025 statements print `MAR 4`).
- **Balances:** `PREVIOUS ACCOUNT BALANCE $x` and `NEW BALANCE $x`, which may have other text after the amount on the same line (a sidebar heading such as `IMPORTANT INFORMATION`). The payment slip's `NEW BALANCE MINIMUM PAYMENT ...` header has no amount on its line and is skipped.
- **Rows:** a row starts at `MMM DD MMM DD description` (transaction and posting date) and ends at its first `$x.xx` or `-$x.xx` line. Some statements print a payment's amount on its dated line (`NOV 06 NOV 07 SAMPLE PAYMENT - THANK YOU -$100.00`); that trailing amount is split off the description, and a reference or FX line after it still belongs to the row. An amount inside a description is left alone. A row start before the open row's amount is a parse error; other lines inside a row are ignored.
- **SourceID:** only a 23-digit reference line.
- **Foreign amount:** `Foreign Currency-USD 16.40 Exchange rate-1.250000` fills the FX fields. The amount is the printed magnitude in the currency's decimals; a leading-dot rate (`.275000`) is stored as `0.275000`; a currency `money` doesn't know is an error that says "foreign currency".
- **Sign:** the card prints a charge as positive and an owed balance as positive. Rows and both balances are negated, so a $3.17 charge is `-317` and an owed $92.58 is `-9258`.
- **Dates** use `statement.YearlessDate` with the statement's `TO` date; `FROM` uses its own printed year.

**Why:** `-raw` keeps each printed field on its own line. Some credits carry a short reference, and a short code repeating across statements would look like a corrected duplicate to the ledger, so those rows have no `SourceID` and are keyed by position. A second row start inside an open row would merge two rows and show up only as a red statement; failing the parse keeps an odd layout from being accepted with a note. Rows and balances flip sign together because the proof is `opening + Σ amounts = closing` with positive meaning money into the wallet.

## RBC chequing QBO is read with a small tokenizer, keyed by FITID

*Where:* `internal/parsers/rbcqbo` · *Updated:* 2026-11-28

The parser splits the file on `<`: `TAG>value` gives the trimmed, HTML-unescaped value, and `</TAG>` closes an aggregate. An empty-valued tag opens an aggregate when the file closes that tag later and the next token isn't its own close, else it is an empty leaf. The same code reads SGML (leaf tags never closed) and XML-style files. Dates keep their first eight digits; `TRNAMT` may carry a leading `+`.

Detect requires the OFX header, `<SONRS><INTU.BID>` equal to `00015` (`rbcBankID`, verified on one real file, which has no `<FI>`) and a `<STMTRS>`, so card files (`<CCSTMTRS>`) are not claimed. Parse refuses malformed structure, an `ACCTTYPE` other than `CHECKING`, a currency `money` doesn't know, and a row with a missing tag, empty `FITID`, unreadable date or amount, or `DTPOSTED` outside `DTSTART`..`DTEND`.

Each row's `SourceID` is its `FITID`; a file that repeats one is refused. A row's `Description` is `NAME`, or `NAME / MEMO` when `MEMO` is set.

**Why:** OFX 1.x leaves leaf tags unclosed, so `encoding/xml` can't read it, and a third-party OFX library is outside the dependency policy. Later downloads overlap earlier ones, and the ledger's source-id dedupe drops the repeats; refusing a repeated `FITID` in one file keeps a real row from being dropped. `FITID` dedupe is best-effort, since a bank can issue new ids for the same rows in a later download and those rows then count twice; the account-level final check catches that. RBC puts the transaction type in `NAME` and the merchant in `MEMO`; either alone is too vague for categorization.

## RBC QBO opening balance is derived; the account-level final check is the proof

*Where:* `internal/parsers/rbcqbo` · *Updated:* 2026-11-28

A QBO file carries only the ledger balance as of the download (`<LEDGERBAL><BALAMT>`, dated `DTASOF`). RBC sets `DTEND` to the newest row's date, and the balance covers every row up to the download. When `DTASOF` falls on or up to 7 days after `DTEND` (`maxAsOfGap`), `To` is the `DTASOF` date and `Closing` that balance. Any other `DTASOF` is refused with an error asking the user to download through today. `Opening` is `Closing` minus the file's rows, so each statement adds up by construction. The proof is `ProofFinal`: export stays blocked until the account's rows add up to the closing balance of its latest statement. One file gives one statement however long its span; `From` is `DTSTART`. RBC lists newest first within a day too, so the parser reverses the file order before a stable sort by date.

**Why:** RBC's QBO has no opening balance, so a per-statement check proves nothing; only the account's running total against what RBC shows today can catch a missing or doubled row.

## RBC chequing PDF rows are signed by the balances, then by the columns

*Where:* `internal/parsers/rbcchequing` · *Updated:* 2026-12-15

`rbc-chequing-pdf` reads `-raw` for everything but the columns. Amounts print unsigned, and only some rows print a running balance. `statement.ReadRows` picks the signs that fit every printed balance and the closing balance. When more than one way fits, such as two equal amounts between two balances, the parser reads `-table`: on each page, amounts starting in exactly two columns at least 6 characters apart are withdrawals (left) and deposits (right). A page whose `-table` rows don't match its `-raw` rows gives no signs. If the rows still read two ways, or the columns contradict the balances, the file is refused.

The summary must add up, the Opening and Closing Balance rows must equal it, and the rows must give both printed totals. The proof is `ProofStatement`, since opening and closing are printed and not every row has a balance. Rows carry no `Balance` and no `SourceID`.

On each page rows start after the column titles. The legal footer is skipped, because some pages print rows after it, and `Important information about your account` ends the page. Page header or margin text among the rows, and text with no amount, are refused.

`From` is the printed From plus one day. An account's first statement prints `Your opening balance` without a date; its `From` is the printed day, when the account opened and may already have rows. `Account` is the account number without its dash, as in the QBO's `ACCTID`, so one `Match` fits both. Errors name rows by number and date and quote no amount or description.

**Why:** `-table` glues words together, so descriptions can't come from it, and `-raw` loses the columns. Column positions move from page to page, so header offsets can't be trusted. RBC prints the previous statement's closing day as From, with that day's rows in the previous statement; keeping it would make neighbouring statements overlap by a day. A wrong sign on two equal rows passes every balance check, so it is refused, never guessed.

## One parser reads RBC chequing and savings PDFs

*Where:* `internal/parsers/rbcchequing` · *Updated:* 2026-12-15

The title line gives the kind: `Your RBC personal banking` is chequing, `Your RBC personal savings` is savings, and a file with both is refused. Everything else is read the same way. A month without transactions prints `- No activity for this period - - -` in place of the rows and both balance rows; it gives a statement with no rows, whose summary must still show equal balances and zero totals. The parser keeps the ID `rbc-chequing-pdf`, because ledgers store it.

**Why:** RBC prints both on one form. A quiet month still counts for the missing-statement check and the balance chain.

## One Simplii parser reads chequing and savings statements

*Where:* `internal/parsers/simplii` · *Updated:* 2026-11-28

`simplii.Parser()` (ID `simplii-bank-pdf`, kinds chequing and savings, proof running balance, currency CAD) reads the `-raw` text. The kind comes from the first non-empty line, compared case-insensitively by prefix: `your no fee chequing account` or `your high interest savings account`; any other first line is a parse error. Detect says `Content` only for `%PDF-` data whose first line names one of those kinds and whose text has a `statement period:` line, and never calls `pdftotext` for a non-PDF. The account is the digits after `account number:` to the end of the line (`IDMethod "content"`; anything else on that line is an error). Ingest matches the statement to an account by kind.

**Why:** both statements share one layout and differ only in the first line.

## Simplii rows take their direction from the running balance

*Where:* `internal/parsers/simplii` · *Updated:* 2026-12-15

Rows run from `BALANCE FORWARD <amount>` (the opening) to `closing balance <amount>`. A row starts at `Mon DD Mon DD description` (transaction date, effective date) and holds exactly two money tokens, at the end of that line or on token-only lines after it; any other count is an error. The parser reads each row as amount ±a with balance b, or ±b with balance a, keeps readings where the previous balance plus the amount gives the balance, and follows every surviving reading with `statement.ReadRows`. Only the reading that reaches the closing balance counts: none is an error, and two that reach it with different amounts are refused as ambiguous. The row, `BALANCE FORWARD` and `closing balance` shapes are assumed and each sits in one regexp (`rowRe`, `openingRe`, `closingRe`) for checking against real files.

Lines between those two markers that are neither a row start nor token-only lines (page headers, `Page 1 of 2`, a repeated period line, column titles, labelled totals) are skipped, and a wrapped description's second line is dropped. A row has no `SourceID`, so the ledger keys it by (statement, position); Simplii statements don't overlap.

**Why:** `-raw` prints the amount and balance in either order, so token order can't give the sign; the running balance does and checks every row. A row can read two ways on its own, so later rows and the closing balance decide, and a statement that still reads two ways is refused rather than guessed. Skipping unknown lines is safe because a dropped row breaks the running-balance chain and fails the parse. A wrapped line can't be told from a page header, so pulling it into the description would pull headers in too.

## Simplii Posted is the effective date only inside the period

*Where:* `internal/parsers/simplii` · *Updated:* 2026-11-28

A row's `Date` is its transaction date and `Posted` its effective date, both via `statement.YearlessDate`. When the effective date falls outside the statement's From..To, `Posted` is left empty and the row counts on its transaction date (`Jan 31 Feb 01 ...` on a January statement gives no `Posted`). Open question: whether Simplii prints effective dates outside the period at all, and whether they should be refused.

**Why:** export counts a row in the period of its `Posted` date, falling back to `Date`. A Feb 1 date on a January statement would drop the row from the final-balance sum and block export with a false mismatch (with no year printed it would even be dated a year early). Refusing the row would block a statement whose balances chain.

## Simplii Visa rows take their sign from their section

*Where:* `internal/parsers/simpliivisa` · *Updated:* 2026-11-29

`simplii-visa-pdf` reads `pdftotext -raw`. Amounts print unsigned; a row under `Your payments` is money in and one under `Your new charges and credits` is money out. Any other line starting with `Your ` ends the section, and a row outside a known section is an error, so a row under an unknown header never takes the previous sign. `Previous balance $x` and `New balance $x` are negated into wallet sign. The summary prints `New balance = $x` and the payment slip `New balance $x`; both are read and a mismatch is an error. `Detect` claims `Content` only when the text holds `Simplii`, the masked card `dddd XXXX XXXX <last4>` and the `<Month> D to <Month> D, YYYY` period; the mask alone doesn't name Simplii because CIBC issues the cards. The account is the last four digits, the currency CAD, and rows have no `SourceID`.

A row is `Mon DD Mon DD <description> <amount>`. A charge may print its two dates alone on a line with the description and amount on the next; a dates-only line followed by nothing, another dated line or a `Your ` heading is an error. A description's leading cash-back marker glyph (a first token with no letter or digit) is dropped; the spend-category text stays. Row dates and the period start print no year and take the closing date's year, minus one when the month is after the closing month. Patterns were verified on one real file and each is one named regexp or constant.

A row amount that is not plain `\d[\d,]*\.\d\d` (leading `-`, trailing `CR`, parentheses) is an error saying credits in this section have not been seen, and so is a balance that is not `$x.xx`.

**Why:** the section is the only thing on the page that tells a payment from a charge. A skipped dates-only line would drop a row silently, so it is joined or refused. No sample holds a refund, so its printed form and sign are unknown; refusing keeps a guessed sign out of the ledger (`docs/debugging/` says what to do when one turns up). The glyph means nothing in Spendee and would break description rules; splitting off the category column would need its unpinned layout.

## Amex PDF reads pdftotext's -table text

*Where:* `internal/parsers/amexpdf` · *Updated:* 2026-12-01

`amex-pdf` reads only `f.Text("-table")`, one row per line: transaction date, posted date, description and amount separated by two or more spaces, days not zero-padded (`May 1   May 1   SAMPLE COFFEE  4.50`). Detect returns `Content` for `%PDF-` data whose text has `American Express`, `Previous Balance $x` and `New Balance $x`, and never claims by name (the name is only the closing date). Every page header prints `Opening Date` and `Closing Date` side by side; they give From and To. A row's year is the closing year, minus one when its month is after the closing month. The account is the five digits after the mask `XXXX XXXXX1 99999` (`IDMethod "content"`, or `""` when none is printed). pdftotext may pad month and day apart or put two spaces before a foreign amount, so `rowRe` and `fxRe` take one or more spaces there. Shapes were verified on three real statements and each is one regexp in `amexpdf.go`. Negative row amounts and a refund's foreign line are assumed: that statement had no payment rows.

Charges print positive and payments negative, so rows and both balances are negated into wallet sign. A line starting with two dates must end in a readable amount or the statement is an error. Other lines are skipped, travel detail lines under an airline row included; a row hidden that way fails the proof. A balance, period or account mask printed twice with different values is an error. A line `<CURRENCY NAME> [-]<amount> @ <rate>` right after a row fills its foreign magnitude, currency and rate; the name maps to a code through `currencyNames` and an unlisted name is an error ("unknown foreign currency ... not supported yet"). `currencyNames` holds the ISO 4217 English name of every currency `money` supports plus names Amex prints instead (`JAPANESE YEN`, `MALAYSIAN RINGGIT`, `BRITISH POUND`); a test fails when a supported currency has no name. A whole-number foreign amount such as `1,234 @ 0.0093` parses, for zero-decimal currencies. The PDF prints no reference, so rows have no `SourceID`.

**Why:** `-raw` prints descriptions and amounts as separate blocks that can't be paired back up; `-table` keeps each row on one line. Amex statements don't overlap and all months come from this parser, so they chain from the oldest, which opens at $0.00. Unlisted currency names are refused rather than guessed.

## Wealthsimple Cash PDF parser

*Where:* `internal/parsers/wscash` · *Updated:* 2026-12-03

`wealthsimple-cash-pdf` reads `pdftotext -table` as one CAD chequing statement with a running balance on every row (`ProofRunning`). Detect returns `Content` for `%PDF-` data whose text has the title line `Wealthsimple Cash monthly statement` or, from 2025-04, `Wealthsimple Chequing monthly statement` (`-table` pads the gap after `Wealthsimple`); it never runs `pdftotext` for other data. The period is `Mon D - Mon D, YYYY`; its start takes the closing year, minus one when the month is after the closing month. The summary prints `<MON D> BALANCE  <MON D> BALANCE` on one line and the two amounts at the end of the next non-blank line: opening, then closing.

A row is one line starting at the left margin: `YYYY-MM-DD [YYYY-MM-DD] <description> [–]$amount $balance`, signed as printed; the minus prints as an en dash (`–`), and a hyphen is read too. The second date is the posted date, printed from 2024-04; it fills `Posted`. A line that starts with a date but doesn't end in an amount and a balance is an error. A wrapped description goes on in the indented lines under its row, up to the next line at the left margin, and is joined with single spaces; a description cut by a page break keeps only its first page's part. Other lines (headers, footers, notes, the `Account number:` line printed from 2024-08) are skipped. Rows have no `SourceID`. Shapes were verified on 35 real statements, 2023-12 to 2026-11.

With `-enc UTF-8`, pdftotext prints `Interac e-Transfer®` with a real ®. The parser removes every ® and U+FFFD (a glyph pdftotext couldn't map) from descriptions and collapses spaces; other non-ASCII text, such as the masked account's `∙`, is kept, and a description empty after cleaning is an error.

The account id comes only from the file name `Chequing-monthly-statement-<accountId>CAD-YYYY-MM-v_<n>.pdf` (`IDMethod "filename"`). A name naming a currency other than CAD is an error. Any other name gives `Account ""` and the user picks the account.

**Why:** `-raw` breaks lines inside numbers on some pages (a balance or a date split after a `1`), which dropped or refused rows; `-table` keeps every row, and both balances, on whole lines. The format prints no transaction ids, so the ledger keys rows by position. A dated line that isn't a whole row is refused rather than skipped, so a row can't vanish unnoticed; a dropped row would also break the running balance. Category rules and the Spendee note match on description text, so a stray ® or replacement character would make `Interac e-Transfer` rules miss. The printed account number differs from the file name's id, which accounts already match on, so the file name stays the source.

## Wealthsimple activities CSV: one statement per account and currency, no proof

*Where:* `internal/parsers/wsactivities` · *Updated:* 2026-11-28

The parser reads `activities-export-YYYY-MM-DD.csv`, finding columns by header name (a BOM is allowed). Detect gives `Content` when the header has `account_type`, `activity_type` and `net_cash_amount`, and `Name` on the file name alone. It keeps rows whose `activity_type` is `MoneyMovement` and ignores trades, dividends and interest. `net_cash_amount` is signed, positive into the account (assumed until checked against a real withdrawal). Each (`account_type`, `currency`) pair becomes a statement sorted by account then currency, with `Account` = `account_type`, `IDMethod "content"` and `Kind Investment`; `From`/`To` are the first and last kept row dates and rows run oldest first. An empty `account_type` or an unsupported currency on a kept row is an error; a file with no money movements gives no statements and no error. The proof is `ProofNone`: `Opening` and `Closing` are nil and the wallets open at 0.

Each kept row's `SourceID` is `account|currency|date|amountMinor|description#n` (`TFSA|CAD|2025-02-15|50000|Deposit from SAMPLE BANK#2`). `n` counts identical keys within the file from 1, in file order, per (account, currency). `activity_type`, `account_type` and `currency` are trimmed and the description's whitespace is collapsed.

**Why:** the TFSA and RRSP wallets track net contributions, so only cash moving in or out matters; trades and income stay inside the account. One drop fills both wallets because ingest matches each statement by `Account`. The export prints no balances and the wallets hold net cash, not market value, so there is nothing to reconcile. The export is cumulative and prints no row ids: content keys let the ledger store a row from a re-dropped, longer export once, and the counter keeps two identical same-day deposits as two rows with the same ids next time. Currency in the key means reordering a USD row ahead of a CAD row changes neither id, and collapsed whitespace keeps an id when a description is re-spaced. A reworded description still gets a new id (see `docs/debugging/parsers.md`). If the real export has a time column it should join the key.

## Parser tests share `internal/parsers/parsertest`

*Where:* `internal/parsers/parsertest` · *Updated:* 2026-12-03

`parsertest` holds what every parser's tests repeated: `Date`, `PDF`/`PDFWith` (a PDF-looking `File` with scripted text per mode), `ParseOne`, `ClosingFromRows` (opening plus the rows' net), and for real statements `Samples`, `MustParse`, `Chain` and `ChainRuns`.

- `Samples` skips the test when `FINEX_PRIVATE_SAMPLES`, the files, or `pdftotext` with `FINEX_PDFTOTEXT` unset are missing, but fails it when `FINEX_PDFTOTEXT` is set to a path that doesn't exist, so a typo can't skip the PDF suite and still print ok.
- `MustParse` and `Chain` name a failing file and print nothing from it, since parse errors can quote statement lines. The exception is a `*pdftext.CopyProtectedError`, whose fixed sentence `MustParse` prints, since it holds no statement data and says why the file can't be read.
- `Chain` sorts statements by period and checks them with `reconcile.Chain`. It also reports, by file name, each adjacent pair `reconcile.Comparable` says can't be compared (overlapping periods or a missing balance), so a parse that broke one period or balance can't pass having checked the rest.
- `ChainRuns` sorts the statements and calls `Chain` on each run of back-to-back periods, for a sample folder that skips months (Amex, Wealthsimple Cash). RBC Visa and RBC chequing PDFs use `Chain` over all their statements, so a missing month fails them.
- A real-sample test logs "ok" only while the test has not failed.
- Only `_test.go` files import the package, and it may import `reconcile` (`docs/architecture.md`).

**Why:** eight real-statement loops and six sets of builders had drifted apart, and the privacy rule (file names only) had to be kept in each copy. Checks that differ per format, such as what "reconciles" means, stay in each parser's test.
