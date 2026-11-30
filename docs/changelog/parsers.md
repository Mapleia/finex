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

## `YearlessDate` dates a month and day printed without a year

*Where:* `internal/statement` · *Updated:* 2026-11-28

`statement.YearlessDate(to, month, day)` takes a month name, short or full and in any case (`Dec`, `DEC`, `December`), and a day, and returns the date at UTC midnight in the year of the statement's `To` date, minus one when the month is after `To`'s month. A day the month does not have, Feb 29 in a common year included, or an unknown month is an error with no package prefix; callers wrap it. The amexpdf, rbcvisa, simplii, simpliivisa and wscash parsers use it for every date printed without a year.

**Why:** Five parsers need the same rule, and one copy keeps the Dec→Jan rollover and the leap-day check the same everywhere. The year is chosen before the date is built, so a Feb 29 row in a January statement lands in the leap year before.

## Shared statement and money helpers for parsers

*Where:* `internal/statement`, `internal/money` · *Updated:* 2026-11-30

Rules that more than one parser needs live once, next to the type they act on. `statement.CivilDate(year, month, day)` dates a printed year, month name (short or full, any case) and day; `statement.YearlessDates` dates a row's transaction and posting dates with `YearlessDate`. `statement.Day(date, posted)` is a row's posting date, or its date when it has none. `File.IsPDF` checks the `%PDF-` header. `Txn.SetForeign` fills the foreign fields and writes a leading "." rate as "0.". `Statement.Flow` sums rows into money in and money out (negative); `RowsSum` is their net. `money.DecimalsOf` returns a currency's decimals or the error `unsupported currency "XYZ"`; `money.Owed` parses a printed card balance and negates it into wallet sign. Errors carry no package prefix; most parsers add theirs, and `wise` and `wsactivities` return `DecimalsOf`'s error as it is.

**Why:** the same lines were copied in two to five parsers and in reconcile. Each parser's regexes, sections and sign rules stay local, since they are format-specific.

## Wise balance statements are read one currency per file

*Where:* `internal/parsers/wise` · *Updated:* 2026-11-30

The `wise-balance-csv` parser reads the CSV that Wise exports per currency balance. It claims a file at `Content` confidence when the header has both `TransferWise ID` and `Running Balance`, finds columns by header name, and accepts a leading UTF-8 BOM. The `Date` column is `DD-MM-YYYY`. Wise lists rows newest first, so the parser reverses them to oldest first. Every row keeps its running balance as `Balance`, and its `SourceID` is built from the `TransferWise ID` (see the next entry). `Opening` is the oldest row's balance minus its amount, and `Closing` is the newest row's balance, so the proof is `opening + Σ amounts = closing` with a check on every row. Amounts go through `money.Parse` with the currency's decimals. A file that mixes currencies is an error. Card foreign-exchange columns are not read yet.

The account (balance id) and period come from the file name `statement_<id>_<CUR>_<from>_<to>.csv`, and the currency comes from the rows. When the name doesn't match, `Account` and `IDMethod` stay empty so the user picks the account, and the period is the first and last row dates. A header with no rows (a balance that was never used) gives zero statements and no error; Wise writes that file with no BOM and no line ending. The real-sample test expects zero statements only for such a header-only file, requires one statement holding every row from any other file, and fails when no real file held rows.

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

Rows print `MMM DD` without a year. A row gets the year of the statement's `TO` date, minus one when its month is after the closing month, so in `STATEMENT FROM DEC 07, 2020 TO JAN 06, 2021` a `DEC 20` row is 2020-12-20 and a `JAN 02` row is 2021-01-02. The `FROM` date uses its own printed year, or the same rule when it has none. The rule is `statement.YearlessDate`.

**Why:** A statement spans at most about a month, so any month later than the closing month must be from the previous year. Deciding the year before building the date also keeps a Feb 29 row valid.

## `parsers.Registry` lists eight parsers, and no fixture is claimed by two

*Where:* `internal/parsers` · *Updated:* 2026-11-28

`parsers.Registry()` adds, in order: `rbcvisa`, `rbcqbo`, `wise`, `simplii` (chequing and savings), `simpliivisa`, `amexpdf`, `wscash` and `wsactivities`. `TestEachFixtureHasOneParser` walks every `testdata` folder under `internal/parsers`, wraps each file as the drop would (extracted-text fixtures as a `%PDF-` file whose `-raw` and `-table` text come from the fixture, other files as their bytes) and requires that the folder's own parser returns `Content` and every other parser returns `None`. Wise's transaction-history file must be claimed by no parser and refused as unsupported. A `testdata` folder missing from the test's folder-to-ID map fails the test.

**Why:** Two parsers tied at `Content` give `ErrAmbiguous`, and a parser that claims another format's file would misread it. A new parser gets caught here before a real drop does.

## RBC chequing QBO is read with a small tokenizer

*Where:* `internal/parsers/rbcqbo` · *Updated:* 2026-11-28

The parser splits the file on `<`. `TAG>value` gives the trimmed, HTML-unescaped value up to the next `<`, and `</TAG>` closes an aggregate. An empty-valued tag opens an aggregate when the file closes that tag somewhere and the next token is not its own close; otherwise it is an empty leaf. The same code reads SGML files (leaf tags never closed) and XML-style ones (every tag closed). It reads `<STMTRS>` with `CURDEF`, `BANKACCTFROM` (`ACCTID`, `ACCTTYPE`), `BANKTRANLIST` (`DTSTART`, `DTEND`, each `STMTTRN`) and `LEDGERBAL` (`BALAMT`, `DTASOF`). Dates keep the first eight digits (`YYYYMMDD`); time and zone are ignored. `TRNAMT` may carry a leading `+`. Detect requires the OFX header, `<SONRS><INTU.BID>` equal to `00015` (constant `rbcBankID`, verified on one real file, which has no `<FI>`) and a `<STMTRS>`, so card files (`<CCSTMTRS>`) are not claimed. Parse refuses a missing, repeated or empty header value, an `ACCTTYPE` other than `CHECKING`, a currency `money` does not know, more than one `<STMTRS>`, a `STMTTRN` outside `BANKTRANLIST` or left unclosed, any leaf directly in `BANKTRANLIST` other than `DTSTART` and `DTEND`, and a row with a missing tag, an empty `FITID`, an unreadable date or amount, or a `DTPOSTED` outside `DTSTART`..`DTEND`.

**Why:** OFX 1.x SGML leaves leaf tags unclosed, so `encoding/xml` cannot read it, and a third-party OFX library is outside the dependency policy. The tags finex needs fit in a short walk.

## RBC QBO rows are keyed by FITID

*Where:* `internal/parsers/rbcqbo` · *Updated:* 2026-11-28

Each row's `SourceID` is its `FITID`. Later QBO downloads overlap earlier ones, and the ledger's source-id dedupe drops the repeated rows. A file that repeats a `FITID` is refused, since the ledger would otherwise drop a real row.

**Why:** `FITID` dedupe is best-effort. It removes overlap without comparing dates and amounts, but a bank can issue new `FITID`s for the same rows in a later download, and those rows then count twice. The account-level final-balance check catches that: export stays blocked until the rows add up to the latest closing balance.

## RBC QBO opening balance is derived; the account-level final check is the proof

*Where:* `internal/parsers/rbcqbo` · *Updated:* 2026-11-28

A QBO file carries only the ledger balance as of the download (`<LEDGERBAL><BALAMT>`, dated by `DTASOF`). RBC sets `DTEND` to the newest row's date, and the balance covers every row up to the download, so when `DTASOF` falls on or up to 7 days after `DTEND` (constant `maxAsOfGap`), `To` is the `DTASOF` date and `Closing` is that balance. A `DTASOF` before `DTEND` or more than 7 days after it is refused with an error asking the user to download through today, since the balance belongs to a later date than the rows. `Opening` is `Closing` minus the sum of the file's rows, so each statement adds up by construction. The parser's proof is `ProofFinal`: the real check is the account-level one, which blocks export until the account's rows add up to the closing balance of its latest statement. One file gives one statement, even when it spans years. `From` is the `DTSTART` date, and rows are sorted oldest first. RBC lists newest first within a day too, so the parser reverses the file order before a stable sort by date.

**Why:** RBC's QBO has no opening balance, so a per-statement check proves nothing; only the account's running total against what RBC shows today can catch a missing or doubled row.

## RBC QBO description is NAME / MEMO

*Where:* `internal/parsers/rbcqbo` · *Updated:* 2026-11-28

A row's `Description` is `NAME`, or `NAME + " / " + MEMO` when `MEMO` is non-empty, for example `Interac purchase - 0005 / SAMPLE BOOKSTORE`.

**Why:** RBC puts the transaction type in `NAME` and the merchant in `MEMO`; either alone is too vague for categorization.

## One Simplii parser reads chequing and savings statements

*Where:* `internal/parsers/simplii` · *Updated:* 2026-11-28

`simplii.Parser()` (ID `simplii-bank-pdf`, kinds chequing and savings, proof running balance) reads the `-raw` text. The account kind comes from the first non-empty line, compared case-insensitively by prefix: `your no fee chequing account` is chequing, `your high interest savings account` is savings, and any other first line is a parse error. Detect says `Content` only for a file whose data starts with `%PDF-`, whose first line names one of those kinds and whose text has a `statement period:` line; it never calls `pdftotext` for a non-PDF. The account is the digits after `account number:`, up to the end of the line (`IDMethod "content"`; anything else on that line is a parse error), the period is `statement period: January 1, 2024 - January 31, 2024`, and currency is always CAD. Ingest matches the statement to an account by its kind.

**Why:** Both statements share one layout, so one parser covers them; the first line is the only place they differ.

## Simplii rows take their direction from the running balance

*Where:* `internal/parsers/simplii` · *Updated:* 2026-11-28

The rows run from `BALANCE FORWARD <amount>` (the opening) to `closing balance <amount>` (the closing). A row starts at a line `Mon DD Mon DD description` (transaction date, effective date) and holds exactly two money tokens such as `1,250.00`, at the end of that line or on token-only lines after it; any other count is a parse error. The parser tries each row as amount ±a with balance b or ±b with balance a, keeps only readings where the previous balance plus the amount gives the balance, and follows every surviving reading at once, keyed by balance. At the end only the reading that reaches the closing balance counts. None gives "rows don't follow the balances"; two readings that reach the same balance with different amounts give "rows read more than one way". Each row's `Balance` is set. A dated row before `BALANCE FORWARD` is an error. The row-date shape, the `BALANCE FORWARD` line and the `closing balance` label are assumed, and each sits in one regexp (`rowRe`, `openingRe`, `closingRe`) for checking against real files.

**Why:** `-raw` prints the amount and the balance in either order, so token order cannot give the sign. The running balance does, and it checks every row. A row can read two ways on its own (opening 300.00 with tokens 100.00 and 200.00), so later rows and the closing balance decide; a statement that still reads two ways is refused rather than guessed.

## Simplii Posted is the effective date only inside the period

*Where:* `internal/parsers/simplii` · *Updated:* 2026-11-28

A row's `Date` is its transaction date and `Posted` its effective date, both dated with `statement.YearlessDate`. When the effective date falls outside the statement's From..To, `Posted` is left empty, so the row is counted on its transaction date. On a January 1–31 statement, `Jan 31 Feb 01 ...` gives `Date` 2024-01-31 and no `Posted`. To be checked against real statements: whether Simplii prints effective dates outside the period at all, and whether they should instead be refused.

**Why:** Export counts a row in the period of its `Posted` date, falling back to `Date`. A Feb 1 effective date on a January statement would drop the row out of the final-balance sum and block export with a false mismatch; with no year printed it would even be dated a year early. Refusing the row would block a statement whose balances chain, so the row is kept on its in-period date.

## Simplii rows have no SourceID

*Where:* `internal/parsers/simplii` · *Updated:* 2026-11-28

Simplii prints no transaction id, so every row's `SourceID` is empty and the ledger keys rows by (statement, position).

**Why:** Simplii statements do not overlap, so position within the file is a stable key.

## Simplii page headers are skipped

*Where:* `internal/parsers/simplii` · *Updated:* 2026-11-28

Lines between `BALANCE FORWARD` and `closing balance` that are neither a dated row start nor token-only lines after a row are skipped: page headers, `Page 1 of 2`, a repeated period line, column titles and labelled totals. If a description wraps, its second line is dropped too, so the description is only the text on the dated line.

**Why:** A multi-page statement repeats its header between rows. Skipping unknown lines is safe because a dropped row breaks the running-balance chain and fails the parse. A wrapped line can't be told apart from a page header, so pulling wrapped lines into the description would pull headers in as well.

## Simplii Visa rows take their sign from their section

*Where:* `internal/parsers/simpliivisa` · *Updated:* 2026-11-29

The Simplii Visa PDF parser (`simplii-visa-pdf`) reads `pdftotext -raw` text. Both the `Your payments` and the `Your new charges and credits` sections print positive amounts, so a row in payments is money in (`+`) and a row in charges is money out (`−`). `Previous balance $x` and `New balance $x` are negated into wallet sign, as for every card. The summary prints `New balance = $x` and the payment slip prints `New balance $x`; both are read, and a mismatch between them is an error. Any other line starting with `Your ` ends the current section, and a row outside a known section is an error, so a row under an unknown header never takes the previous section's sign. A `Your ` line with no rows after it, such as a summary heading, is harmless. `Detect` claims a file as Content only when its text holds `Simplii` as well as the masked card number `dddd XXXX XXXX <last4>` and the `<Month> D to <Month> D, YYYY` period. The card mask alone does not name Simplii, because CIBC issues the cards. Rows have no transaction id, so `SourceID` stays empty. The account is the card's last four digits, and the currency is CAD.

A row is `Mon DD Mon DD <description> <amount>` on one line. A charge may also print its two dates alone on a line, with the description and amount on the next line. A dates-only line followed by nothing, by another dated line or by a `Your ` heading is an error.

All of these patterns were verified on one real file. Each one lives in a single named regexp or constant in `simpliivisa.go`.

**Why:** The printed amounts carry no sign, and the section is the only thing on the page that tells a payment from a charge. A dates-only line that was skipped would drop a row silently, so it is joined with the line after it, or refused.

## Simplii Visa credits in a section are refused

*Where:* `internal/parsers/simpliivisa` · *Updated:* 2026-11-28

A row amount that is not plain `\d[\d,]*\.\d\d` (a leading `-` or `- `, a trailing `CR`, parentheses) is a parse error that names the line and says credits in this section have not been seen. A balance that is not `$x.xx` is also an error.

**Why:** No sample statement holds a refund or credit, so its printed form and its sign are unknown. Refusing keeps a guessed sign out of the ledger; the debugging note `Simplii Visa row refused: credits in this section have not been seen` says what to do when one turns up.

## Simplii Visa marker glyphs are dropped from descriptions

*Where:* `internal/parsers/simpliivisa` · *Updated:* 2026-11-28

A charge's description may start with a cash-back marker glyph. When the description's first token holds no letter or digit, the parser drops it. The spend-category text stays in the description.

**Why:** The glyph means nothing in Spendee and would break description rules. Splitting off the category column would need its layout, which is not pinned, and v1 does not use bank categories.

## Simplii Visa dates without a year take the closing year

*Where:* `internal/parsers/simpliivisa` · *Updated:* 2026-11-28

Row dates and the period's start print no year. Each takes the closing date's year, minus one when its month is after the closing month, so `December 6 to January 5, 2024` starts on 2023-12-06 and its December rows fall in 2023.

**Why:** The period line prints the year only once, at its end.

## Amex PDF reads pdftotext's -table text

*Where:* `internal/parsers/amexpdf` · *Updated:* 2026-11-29

The Amex PDF parser (`amex-pdf`) reads only `f.Text("-table")`. Each row is one line: transaction date, posted date, description and amount, separated by two or more spaces, with days not zero-padded (`May 1   May 1   SAMPLE COFFEE  4.50`). Detect returns Content when the file starts with `%PDF-` and its text has `American Express`, `Previous Balance $x` and `New Balance $x`; it never claims a file by name, since the name is only the closing date. Every page header prints `Opening Date` and `Closing Date` side by side (`Apr 14, 2023  May 13, 2023`), which give From and To; there is no `<date> to <date>` line. A row's year is the closing year, minus one when its month is after the closing month. The account is the five digits after the mask `XXXX XXXXX1 99999` (one visible digit ends the masked group; the gap after `XXXX` varies by page), read as `IDMethod "content"`, or `""` when none is printed. These shapes are verified on one real statement; each is one regexp at the top of `amexpdf.go`. Negative row amounts and a refund's foreign line are still assumed: that statement had no payment rows.

**Why:** `-raw` prints descriptions and amounts as separate blocks, so rows can't be paired back up. `-table` keeps each row on one line.

## Amex PDF signs, rows and foreign amounts

*Where:* `internal/parsers/amexpdf` · *Updated:* 2026-11-29

Amex prints charges positive and payments negative, so the parser negates every row and both balances into wallet sign (an owed balance is negative). A line that starts with two dates must end in a readable amount (`-?1,234.56`), or the statement is an error. Every other line is skipped, including the travel detail lines under an airline row; a row hidden that way fails the statement proof. Runs of spaces inside a description (the city column) collapse to one. A balance, period or masked account number printed twice with different values is an error; spacing differences between pages don't count. A line `<CURRENCY NAME> [-]<amount> @ <rate>` right after a row (`UNITED STATES DOLLAR 115.00 @ 1.3633`) fills that row's ForeignAmount (the magnitude; a refund's minus is dropped), ForeignCurrency and Rate; rows without one leave them empty. The name maps to a code through `currencyNames`; a name not listed there is an error.

**Why:** the PDF prints no reference, so rows have no SourceID and the ledger keys them by (statement, position). Amex statements don't overlap, and every Amex PDF month is read from this parser, so statements chain month to month from the oldest, which opens at $0.00. The foreign line spells the currency out, so unlisted names are refused rather than guessed.

## Wealthsimple Cash PDF parser

*Where:* `internal/parsers/wscash` · *Updated:* 2026-11-29

`wscash.Parser()` (ID `wealthsimple-cash-pdf`) reads Wealthsimple Cash monthly statements from `pdftotext -raw` text as one CAD chequing statement with a running balance on every row (`ProofRunning`). The period is `Mon D - Mon D, YYYY`; the start takes the closing year, minus one when its month is after the closing month, so `Dec 15 - Jan 14, 2024` starts on 2023-12-15. The summary prints each balance as a `<MON D> BALANCE` label line with its `$x` on the next line; the first is the opening balance and the last is the closing. Rows are `YYYY-MM-DD <description> [–]$amount $balance`, signed as printed. The minus prints as an en dash (`–`); a hyphen is also read. Rows carry no SourceID. Detect returns None for data that does not start with `%PDF-`, without running `pdftotext`. The period, BALANCE, row and footer shapes are verified on one real file.

**Why:** the format prints no transaction ids, so the ledger keys rows by position. A missing period, fewer than two BALANCE labels, a BALANCE label not followed by an amount line, or a row with no amount and balance is an error, so an unknown layout is refused, not guessed. A label with its amount on the same line is not read, because no real file prints it that way.

## Wealthsimple Cash account comes from the file name only

*Where:* `internal/parsers/wscash` · *Updated:* 2026-11-28

The account id is read from the file name `Chequing-monthly-statement-<accountId>CAD-YYYY-MM-v_<n>.pdf`, with `IDMethod "filename"`. A file name naming a currency other than CAD is an error, since the parser knows only CAD statements. A file with any other name gets `Account ""` and `IDMethod ""`, and the user picks the account.

**Why:** the statement text has no account id the parser relies on, and the download's file name carries it.

## Wealthsimple Cash wrapped descriptions

*Where:* `internal/parsers/wscash` · *Updated:* 2026-11-29

A description can wrap onto following lines; the amount and balance then end the last of them, usually on a line of their own. The parser joins the lines with one space. When a row runs across a page break, the page footer (the issuer's address line starting `Wealthsimple Payments Inc.,` and `Page N of M`), the title `Wealthsimple Cash monthly statement` and a period line are skipped, so they stay out of the description. Both footer lines are verified on one real file (`footerRe`, `pageRe`); a row split by a real page break has not been seen. A new dated row or a BALANCE label before the row's amount and balance is an error.

**Why:** joining keeps descriptions such as `Sample transfer to account ∙∙∙∙12 (executed at 2024-01-10)` whole; the masked account prints as `∙` (U+2219) marks, which are kept. Only whole-line matches are skipped, so description text that merely contains a date range is kept. Erroring on an unclosed row stops two rows from merging into one.

## Wealthsimple Cash drops ® and U+FFFD from descriptions

*Where:* `internal/parsers/wscash` · *Updated:* 2026-11-29

With `-enc UTF-8`, pdftotext prints `Interac e-Transfer®` with a real ® (verified on one real file). The parser removes every ® and every U+FFFD (what pdftotext prints for a glyph it cannot map) from descriptions and collapses runs of spaces. Other non-ASCII text is kept, and the regexps never assume ASCII in descriptions. A row whose description is empty after cleaning is an error.

**Why:** category rules and the Spendee note match on description text. A trailing ® or a stray replacement character would make `Interac e-Transfer` rules miss and would show up in Spendee.

## Wealthsimple activities CSV keeps money movements only

*Where:* `internal/parsers/wsactivities` · *Updated:* 2026-11-28

The parser reads Wealthsimple's `activities-export-YYYY-MM-DD.csv`, finding columns by header name (a UTF-8 BOM is allowed). It keeps rows whose `activity_type` is `MoneyMovement` and ignores trades, dividends and interest. `net_cash_amount` is taken as signed, positive into the account (assumed until checked against a real withdrawal). Detect gives Content when the header has `account_type`, `activity_type` and `net_cash_amount`, and Name on the file name alone.

**Why:** the TFSA and RRSP wallets track net contributions, so only cash moving in or out of an account matters. Trades and income stay inside the account.

## One Wealthsimple activities file gives one statement per account and currency

*Where:* `internal/parsers/wsactivities` · *Updated:* 2026-11-28

One export covers every account. Each (`account_type`, `currency`) pair becomes its own statement, sorted by account then currency, with `Account` = `account_type`, `IDMethod "content"` and `Kind Investment`. `From`/`To` are the first and last kept row dates; rows are sorted oldest first. An empty `account_type` or an unsupported currency on a kept row is a parse error. A file with no money movements gives no statements and no error.

**Why:** ingest matches each statement to its own wallet by `Account`, so a single drop fills the TFSA and RRSP wallets.

## Wealthsimple activities rows get a content SourceID with a counter

*Where:* `internal/parsers/wsactivities` · *Updated:* 2026-11-28

Each kept row's SourceID is `account|currency|date|amountMinor|description#n`, for example `TFSA|CAD|2025-02-15|50000|Deposit from SAMPLE BANK#2`. `n` counts identical keys within the file, from 1, in file order, so it runs per (account, currency). `activity_type`, `account_type` and `currency` are trimmed, and the description has its whitespace collapsed to single spaces.

**Why:** the export is cumulative and prints no row ids. Content keys let the ledger store a row from a re-dropped, longer export once (AlreadyKnown). The counter keeps two identical deposits on one day as two rows, and gives them the same ids again in the next export. Currency is in the key, so moving a USD row ahead of a CAD row with the same date, amount and description doesn't change either id. Collapsing whitespace means re-spacing a description keeps its id. A reworded description still gets a new id (see `docs/debugging/parsers.md`). If the real export has a time column, it should join the key.

## Wealthsimple activities statements carry no proof

*Where:* `internal/parsers/wsactivities` · *Updated:* 2026-11-28

The parser declares `ProofNone` and leaves Opening and Closing nil. The TFSA and RRSP wallets open at 0, since the export starts with the accounts.

**Why:** the export prints no balances, and the wallets hold net contributed cash rather than market value, so there is nothing to reconcile against.

## Parser tests share `internal/parsers/parsertest`

*Where:* `internal/parsers/parsertest` · *Updated:* 2026-11-30

`parsertest` holds what every parser's tests repeated: `Date`, `PDF`/`PDFWith` (a PDF-looking `File` with scripted text per mode), `ParseOne`, `ClosingFromRows` (opening plus the rows' net, the closing the rows imply), and for real statements `Samples`, `MustParse` and `Chain`. `Samples` skips the test when `FINEX_PRIVATE_SAMPLES`, the files, or `pdftotext` with `FINEX_PDFTOTEXT` unset are missing, but fails it when `FINEX_PDFTOTEXT` is set to a path that doesn't exist, so a typo can't skip the PDF suite and still print ok. `MustParse` and `Chain` name a failing file and print nothing from it, since parse errors can quote statement lines. `Chain` sorts statements by period and checks them with `reconcile.Chain`; given two or more statements it also fails when no pair was comparable (overlapping periods or missing balances), because a parse that broke every period would otherwise pass having checked nothing. A real-sample test logs "ok" only while the test has not failed. Only `_test.go` files import the package, and it may import `reconcile` (see `docs/architecture.md`).

**Why:** eight real-statement loops and six sets of builders had drifted apart, and the privacy rule (file names only) had to be kept in each copy. A shared helper keeps it in one place. Checks that differ per format, such as what "reconciles" means, stay in each parser's test.
