# Spendee consolidator: design

Date: 2026-11-26

## Intent

People's money is spread over many accounts at many institutions. They want all of it in Spendee, with every wallet balance in Spendee matching the institution **to the cent**. The first user's Spendee wallets carry manual balance overrides because hand entry drifted by a dollar or two and the typo was never found. This app replaces hand entry: drop in statement files, it parses them, proves each statement balances, pairs transfers, helps categorize, and writes one Spendee import CSV per wallet.

**It is a general tool, not built for one person.** Each supported institution has one parser per export format it offers (CSV, Excel, PDF, QBO). A new user picks their banks from the supported list, picks which formats they will upload for each account, and goes. A bank that isn't supported simply isn't available until a parser for it is added. The first user's setup (16 wallets, six institutions; see "The first user's setup" below) is the first real test case, not the design.

Two modes of use:

1. **Backfill**: statements from roughly 2021 to now, imported into freshly created (empty) Spendee wallets, created next to the old hand-kept ones so the user can compare before deleting the old. The app never talks to Spendee.
2. **Monthly**: once a month, drop in the new statements, categorize, export only what is new.

## Goals

- Read every source listed below, identifying account and period from file **contents first, filename second, manual entry last**.
- Remember every file ingested (content fingerprint, so renamed copies are caught) and every transaction exported, across sessions.
- Prove every statement balances; pinpoint the failing statement, not just the failing account.
- Never export a transaction twice; never silently drop or merge one.
- Pair transfers between the user's own wallets so both sides carry the Transfer category and balances still match.
- Fast bulk categorization (see the categorize screen below).
- Produce per-wallet import CSVs for an online budgeting app. Spendee is the v1 target; the export side is a registered target like the parsers, so other apps (with their own CSV layouts) can be added the same way.
- A setup screen: any user can add their accounts from the supported banks and formats, and build their own category list, with no hand-editing.
- Adding a bank or format = writing one parser and registering it; nothing else in the app names a bank.

## Non-goals (v1)

- Importing from unsupported banks. No generic "map your CSV columns" importer: a user whose bank isn't supported waits until a parser is added. (Rationale, from the user: someone whose bank already gives them a usable CSV can edit that file into the budgeting app's format themselves; the app's value is in the banks that don't, like PDF-only cards, and in reconciliation across many accounts.)
- Export targets other than Spendee in v1 (the structure allows them; none are built).
- Multiple people in one install. One install serves one person.
- Using the banks' own categories (Simplii, Amex, Wise supply some) as suggestions.
- Market value, gains, dividends or trades inside investment accounts.
- Month-by-month reconciliation of RBC chequing (its QBO only carries today's balance; see below).
- Reading anything from Spendee, or downloading from banks.
- macOS / Linux. Windows only, like vid-to-gif's desktop app.

## Anti-goals (failure even if it "works")

- A wallet in Spendee that is off by any amount from the institution.
- A transaction silently dropped, merged as a duplicate, or exported twice.
- Any network access at runtime. "No web apps" meant: no browser, no internet dependency. The only internet involved is the user downloading statements themselves.
- Statement data, account numbers or the ledger ending up in the git repo. Test fixtures must be synthetic or redacted.

## Constraints

- Go (1.26), Wails v2 desktop app on Windows, modelled on the user's existing project `%USERPROFILE%\Documents\Code\vid-to-gif` (Wails v2, vanilla JS frontend, `modernc.org/sqlite`, `internal/appcore` boundary between Go and page, `internal/proc` to hide console windows of child tools, `release.ps1` + WiX MSI). Reuse its patterns and, where they fit, copy its packages.
- Fully offline. xpdf's `pdftotext` 4.06 (a single exe; every PDF finding below was checked with it, not with Poppler) is **bundled** with the app (pinned version, sha256 checked at build time, as vid-to-gif pins ffmpeg), not downloaded at first launch.
- Money is stored as integer minor units per currency (JPY has 0 decimals; CAD/USD/MYR 2). No floats anywhere on the money path.

## Approaches considered

| Option | Trade-off | Outcome |
|---|---|---|
| Go + Fyne | Best stock widgets in Go, but needs a C compiler on Windows (none installed) and table + checkbox UI is hand-assembled | Dropped |
| Go + Gio | Pure Go, but very low-level; roughly double the UI code | Dropped |
| C# + WPF | Best built-in data grid, pure-.NET PDF parsing | Strong, but user wants Go |
| Python + Qt | Best PDF table library; clunky packaging, loose typing on money | Dropped |
| C++ + Qt | GUI as strong as WPF; heaviest setup, slowest iteration | Dropped |
| **Go + Wails (chosen)** | Native window over WebView2, no browser, no internet; HTML table makes the match panel trivial; no C compiler; reuses vid-to-gif | **Picked by the user** |

## Parser registry

Each parser is registered under (institution, account kind, format), e.g. *RBC · credit card · PDF*, *Amex · credit card · PDF*, *Wise · multi-currency · CSV*. It declares:

- **Detect**: given a file (bytes + name), does it recognize it, and with what confidence? Content signature first, filename pattern second.
- **Identify**: the account identifier it can read (card last four, account number, Wise balance id + currency) and the period covered. Either may be missing; the user fills gaps.
- **Parse**: normalized transactions (date(s), signed amount in minor units with the app's sign convention, description, optional source id, optional foreign amount/rate) plus whatever balance facts the file has.
- **Proof level**: what the file can prove, which drives reconciliation generically: *running balance per row*, *opening + closing per statement*, *final balance only*, *totals only* (rows must sum to printed totals; not built yet, it comes with the EQ Bank Card parser), or *none*.
- **Dedupe key**: source id if the format has one, else a declared fallback (e.g. statement + position, or a field tuple).
- **Multi-wallet files**: a parser may yield rows for several wallets (Wealthsimple's one export covering TFSA and RRSP; Wise if a combined export were ever supported), routed by an identifier column.

Sign conventions, date formats, year inference, section-based signs etc. are each parser's private business. Nothing outside the parsers names an institution. Kinds: chequing/savings, credit card, prepaid card, multi-currency, investment (net contributed), and **no-statement (mirrored)**, which has no parser and gets its rows as the counterparts of transfers from tracked accounts (see Transfers).

## Setup screen (v1)

Add an account: pick institution (supported list only) → account kind (only kinds that institution has a parser for) → one or more accepted formats (only registered ones) → currency → Spendee wallet name → matching hint (e.g. last four digits) → start date (optional; see "Backfill start and opening balances"). A mirrored account is only marked as such (institution as free text, no formats, no matching hint); it has no statements. Accounts can be edited, marked inactive (with a last-activity month), or removed. Removing an account that hasn't been exported also deletes its ingested statements and rows; an exported account can't be removed. Accounts and the category list are stored in the ledger database (in the data folder, never the repo), so one file holds everything; nothing is hand-edited.

**Categories are the user's own.** Categories differ per person, so the app ships no default list and seeds nothing. Setup and onboarding has a step where the user builds their own category list, which starts empty. Everything that offers a category (the categorize panel, rules) uses that list.

## The first user's setup (verified test case)

| Wallet | Source file | Balance check |
|---|---|---|
| RBC Chequing (CAD) | `.qbo` (OFX SGML) | final balance only |
| RBC Visa (CAD) | monthly PDF | per statement + chain |
| Simplii Chequing (CAD) | monthly PDF | per row (running balance) + chain |
| Simplii High Interest Savings (CAD) | monthly PDF (from Jul 2024; same parser as Simplii Chequing) | per row (running balance) + chain |
| Simplii Visa (CAD) | monthly PDF | per statement + chain |
| Amex Cobalt (CAD) | monthly PDF (Apr 2023+) | per statement + chain |
| Wise CAD, USD, MYR, JPY | Wise balance statement CSV, one per currency | per row (running balance) |
| EQ Bank Savings `…0001` (CAD) | monthly PDF (Apr 2023 – ~Jan 2024) | per row (running balance) + chain |
| EQ Bank "fixed expenses" `…0002` (CAD) | monthly PDF (Jun 2023 – inactive) | per row (running balance) + chain |
| EQ Bank Card `…0003` (CAD) | monthly PDF | row totals + final balance $0.00 |
| Tangerine Chequing (CAD) | monthly PDF (from Aug 2024) | per row (running balance) + chain |
| Wealthsimple Chequing ("Wealthsimple Cash", CAD) | monthly PDF (from Dec 2023) | per row (running balance) + chain |
| Wealthsimple TFSA, Wealthsimple RRSP | Wealthsimple activities CSV (MoneyMovement rows only) | none (net contributed) |
| RBC TFSA (GIC), RBC Direct Investing | none: **mirrored** | none (net contributed) |

Not imported. The user will import into **new** wallets alongside the old ones, compare, and only then **delete every old Spendee wallet except TNG eWallet and Grab** (including the old Cash, BANK Cash, Laundry, Tuition and Employer TFSA/RRSP wallets). **TNG eWallet** and **Grab** (MYR e-wallets) stay as manual Spendee wallets; top-ups to them from Wise are ordinary expenses via category rules, not transfers. ATM withdrawals are expenses in a "Cash" category (the user holds little cash). The **Employer TFSA / RRSP** (Maple Life group plan) are not tracked: contributions came off payroll, so Wealthsimple's transfers in from them get category "Investment transfer in" + label "Acme". Campus laundry-card loads are expenses on whatever paid for them.

Wise also has an empty IDR balance; skip balances with no transactions (or mark it ignored in setup).

## Source formats: the v1 parser set (verified against real samples)

v1 ships these parsers, one per (institution, format) below. All findings come from the first user's actual files, checked with throwaway scripts during design. Rules specific to one user's history (start dates, which transfers came from where) belong in that user's setup, not in a parser.

**RBC Chequing, QBO.** One file can span years (sample: 2020-01-06 to 2026-11-20, 1,187 transactions). Each `<STMTTRN>` has `DTPOSTED`, `TRNAMT` (signed), a unique `FITID`, `NAME`, optional `MEMO`. Only one balance: `<LEDGERBAL>` as of the download date. So: the opening balance at the backfill start is derived (ledger balance minus all later transactions), and the only check is "final balance = what RBC shows today". Later QBO downloads overlap earlier ones; `FITID` makes that dedupe exact. The note should combine NAME and MEMO (e.g. "Interac purchase - 0005 / CAMPUS BOOKSTORE").

**RBC Visa, PDF.** Use `pdftotext -raw` (the `-layout` mode scrambles columns on this PDF). Transactions appear as: a line `MMM DD MMM DD <description>`, a 23-digit reference line (unique per transaction), an optional `Foreign Currency-XXX n Exchange rate-r` line, then an amount line like `$3.42` or `-$41.27` (negative = payment/credit). The header holds `STATEMENT FROM MMM DD[, YYYY] TO MMM DD, YYYY`, `PREVIOUS ACCOUNT BALANCE`, `NEW BALANCE`. A throwaway parser of exactly this shape reconciled **all 11 sample statements to the cent**, and each NEW BALANCE equalled the next PREVIOUS BALANCE. Transaction lines carry no year; take it from the statement period, handling a Dec→Jan period (none in the sample). Filenames look like `Visa Statement-4321 2022-03-05.pdf` (account suffix + statement end date). Card balances are amounts owed: a purchase raises the owed balance and is an expense (negative) in Spendee.

**Simplii Chequing, PDF** (`onlineStatement-N.pdf`, meaningless name). Text holds `statement period: <Month D, YYYY> - <Month D, YYYY>` and `account number: <n>`. Rows: trans date, eff. date, description, funds out / funds in, running balance; starts with `BALANCE FORWARD`, ends with totals and `closing balance`. In `-raw` mode the amount and balance order can come out swapped; derive direction from the running-balance delta, which also checks every row. No transaction ids. The sample had one transaction on one page; a multi-page month has not been seen yet. The **Simplii High Interest Savings** statement (`onlineStatement-12.pdf`, title "Your high interest savings account estatement", 2 pages) has the identical layout and is handled by the same parser, registered for both account kinds; the account kind comes from the first line ("your no fee chequing account" vs "your high interest savings account"). In that sample `-raw` printed amount then balance on one line (`TRANSFER IN 1,750.00 1,750.00`), while the chequing sample split them, which confirms: rely on the running-balance delta, not on token order. Rows seen: TRANSFER IN, INTEREST.

**Simplii Visa, PDF** (also `onlineStatement-N.pdf`). Use `-raw`. Card number `4500 XXXX XXXX <last4>`, period `<Month> D to <Month> D, YYYY`, `Previous balance`, payments section ("Your payments") and charges section ("Your new charges and credits"); both print **positive** amounts, so the section decides the sign. Charges may carry a leading marker glyph (cash-back multiplier) and a spend-category column (ignore in v1). Sample reconciled: 362.18 − 362.18 + 187.56 = 187.56. No transaction ids. Credits/refunds inside the charges section have not been seen, so the parser refuses a charges row whose amount is not a plain positive number (a minus sign, `CR`, parentheses) with a parse error, until a real one has been seen and its form confirmed by the user.

**Amex Cobalt, PDF** (monthly statements named by closing date, sample `2023-05-13.pdf`). In `-raw` mode descriptions and amounts come out as separate blocks, but xpdf's `-table` mode prints each row as `Mon D  Mon D  <description>  <amount>` on one line (checked on the sample), so the parser uses `-table`. Each statement prints a previous and a new balance, so it is proven per statement (previous balance + rows = new balance) and chained to the next. Amex signs are reversed: charges positive, payments negative; flip them. The PDF prints no transaction reference, so rows are keyed by (statement file, position), as for Simplii; Amex statements do not overlap. The foreign amount and rate are kept only if the PDF prints them (not yet verified on a sample). Amex Cobalt history starts with the Apr 14 – May 13, 2023 statement (previous balance $0.00; the user confirmed it is the oldest). **Every Amex month, past and ongoing, is read from the PDF.**

**Amex xlsx: a possible later format, not in v1.** Amex also offers `activity.xlsx` (meaningless name): sheet 1 cell B1 holds card and period (`American Express Cobalt® Card / 14 Oct 2026 to 13 Nov 2026`), header row 7 holds Date, Date Processed, Description, Amount, Foreign Spend Amount, Commission, Exchange Rate, …, Reference (unique), and sheet 2 a summary. A per-billing-period export has a previous balance; a custom date-range export has totals only. The download reaches back only about 3 years.

**EQ Bank Savings, PDF.** Filename `<account> YYYY-MM Statement.pdf` (e.g. `…0001 2023-04 Statement.pdf`) gives account and month; the text repeats them (`Account # …-001`, `April 1, 2023 to April 30, 2023`). `-raw` gives clean rows: `Mon D <description> [- ]$amount $balance`, withdrawals prefixed `- `, a running balance on every row. Summary: opening balance, total deposits, total withdrawals, closing balance. First statement Apr 2023 opens at $0.00; by early 2024 it was emptied. All three EQ accounts are **inactive but open, each at $0.00** today. Rows seen: Interac e-Transfers to/from the user (pair with the other bank as Transfer), "International Transfer <n>", "Interest received", "Interest earned on EQ Card", "Card Load" (money to the EQ Card) and "Transfer from …0002 to …0001". **`…0002` is a second EQ savings account** (nicknamed "fixed expenses", opened Jun 2023, same statement format, sample `…0002 2023-06 Statement.pdf`; paid campus housing from it). EQ-to-EQ transfers name both account numbers in the description, so they pair exactly as Transfer.

**EQ Bank Card, PDF** (prepaid card linked to EQ savings). Filename `<id> YYYY-MM Statement.pdf` (sample `…0004 2023-12 Statement.pdf`, "EQ Bank Card - Ending in 0003", linked to savings `****0001`). `-raw` rows: `Mon D <description> -$amount` or `$amount`, newest first. Summary has **only total deposits, total withdrawals, cash back: no opening or closing balance**. Rows seen: purchases, "Unloading funds to Linked account ****0001", "Cashback". Purchases seem to pull funds from savings automatically ("Card Load" rows on the savings side, possibly in a later month than the purchase). Checks available: rows sum to the printed totals; loads/unloads pair with the savings side as Transfer; and the card's computed final balance must be $0.00 (the user confirmed it is at $0.00).

**Tangerine Chequing, PDF.** Filename `Tangerine-Chequing_<Mon><YY>.pdf` (sample `Tangerine-Chequing_Aug24.pdf`) gives account type and month. Text: `<Month DD, YYYY> To <Month DD, YYYY>`, "Account Number" (10 digits), "Tangerine Chequing Account". In `-raw` mode each row comes out as four lines in **reverse column order**: balance, amount, description, date (`DD Mon YYYY`); rows run from "Opening Balance" to "Closing Balance". Amounts in the sample are all deposits (positive); derive direction from the running-balance delta, which also checks every row. First statement Aug 2024 opens at $0.00. Deposits seen: "EFT Deposit from Acme-OS" (payroll split; label Acme). No transaction ids.

**Wealthsimple Chequing ("Cash"), PDF.** Filename `Chequing-monthly-statement-<accountId>CAD-YYYY-MM-v_0.pdf` gives account id, currency and month; text: "Wealthsimple Cash monthly statement", `Mon D - Mon D, YYYY`, `<MON D> BALANCE` opening and closing. `-raw` rows: `YYYY-MM-DD <description> [-]$amount $balance`; a description can wrap onto a second line (`account 66 (executed at …)`), with the amount and balance then on the following line. Running balance on every row. Text contains non-ASCII glyphs (e.g. `Interac e-Transfer®` comes out as a replacement character), so the parser must not assume ASCII; it removes the replacement character (U+FFFD) from descriptions. First statement Dec 2023 opens at $0.00. This account is **not** in the Wealthsimple activities export (which only had TFSA/RRSP), hence its own parser.

**Wise, balance statement CSV.** Filename `statement_<balanceId>_<CUR>_<from>_<to>.csv` fully identifies wallet and range (the one source where the filename is as good as content). Columns include `TransferWise ID`, `Date` (DD-MM-YYYY), `Date Time`, `Amount` (signed, after fees), `Currency`, `Description`, `Running Balance`, `Exchange From/To`, `Exchange Rate`, `Total fees`, `Exchange To Amount`, `Transaction Type`, `Transaction Details Type`. Rows are newest first. Fees are their own rows (`FEE-BALANCE-…`) and are already in the running balance. In the samples, every running balance chained with zero breaks across 312 rows, and all 21 currency conversions share one id (`BALANCE-…`) between the two currency files. Wise history starts in 2023. A different Wise export ("transaction history", one file for all currencies, no balances) must be rejected with a hint to use balance statements.

## Ledger

SQLite (pure-Go `modernc.org/sqlite`, as in vid-to-gif) in the app's data folder. It holds:

- **Files**: sha256 of content, original name, detected wallet, period, how it was identified (content / filename / manual), when ingested, reconciliation result.
- **Transactions**: wallet, date, amount (minor units), description/note, source id if the institution provides one, source file, category, transfer pair id, exported-in-batch id.
- **Accounts and categories**: what the setup screen records.
- **Rules**: match (contains / exact on description) → category; pair rules (account + description pattern → the other wallet of the transfer).
- **Export batches**: when, which wallet, which transactions.

Dedupe: by source id where one exists (QBO FITID, RBC Visa reference, Wise ID, a Wealthsimple activities tuple). Simplii, Amex PDF and Wealthsimple Cash statements do not overlap each other, so for them the key is (statement file, position); such a transaction that looks identical to one in a *different* file goes to the user. Re-dropping a file already ingested (same sha256) is refused with a note naming the earlier ingest.

## Identification

For each dropped file: try content-based detection per format (above); if that fails, try the filename; if both fail, ask the user for wallet and period in a small form. Detected values are shown and editable before the file is committed.

## Reconciliation

Driven by each parser's declared proof level, never by institution:

- **Per statement**: opening + transactions = closing, to the minor unit. Formats with a running balance additionally check every row; *totals only* formats will check rows against printed totals once such a parser exists.
- **Chain**: each statement's closing equals the next statement's opening for that wallet. A break means a missing or duplicated statement.
- **Coverage / gaps view**: per wallet, which months are covered and which are missing (e.g. "RBC Visa: missing Mar 2022").
- **Final balance**: for every wallet whose statements print a closing balance (RBC chequing's QBO, Wise, RBC Visa and the rest), the earliest opening plus every stored row up to the latest statement's end must equal that statement's closing balance. For RBC chequing this is the only check (final balance vs. the QBO ledger balance); for range exports that overlap, it catches a row stored twice. A mismatch blocks export like a red statement.
- **Inactive wallets** (all three EQ accounts): setup marks them inactive with a last-activity month; the gaps view stops expecting statements after it, and the wallet's final balance must be $0.00. Empty statements EQ may keep issuing can be dropped in or ignored.
- **Investment wallets** (Wealthsimple and mirrored): no check; their balance in Spendee means "net contributed", not market value, and they open at $0.00.
- A failing statement is shown red with its parsed rows next to its printed totals, and **blocks export of that wallet** until fixed or explicitly accepted (accept requires a note, stored in the ledger).

## Backfill guide ("keep going back")

Per wallet, the Wallets overview shows the next statement to fetch, so backfill is a guided loop instead of guesswork: *"RBC Visa: earliest so far covers Feb 6 – Mar 5, 2022. Add the statement before it (ending about Feb 5, 2022)."* The prompt advances each time an earlier statement is added and chains (its closing = the later statement's opening).

It stops when one of these is true:

- **An opening balance of $0.00 that the user confirms is the account's first statement.** A $0.00 opening is not proof by itself: a credit card paid in full, or an emptied savings account (the first user's EQ accounts), often opens a month at $0.00. So the app asks: *"Opening balance is $0.00. Is this the first statement since the account opened?" [Yes, this is the start] [No, keep going back]*.
- **The account's start date is reached** (optional per account; see the next section).
- **The user says the bank has no older statements** (banks keep a limited history). Then the earliest statement's opening balance becomes the wallet's opening-balance transaction.

**Missing-statement checklist.** The user doesn't have to go in order. Dropping in, say, the oldest and the newest statement is enough: the app infers the wallet's statement cadence from the periods it has seen (e.g. RBC Visa closes around the 5th of each month; EQ is calendar months) and lists **every expected statement in between that is missing**, plus any from the newest one up to today. When the account has a start date, the checklist begins there. Each entry shows the expected period and, where the parser knows its naming, the filename to look for (*"Visa Statement-4321 2023-07-05.pdf"*). The list is stored in the ledger and shrinks as files arrive; a chain break between two statements also lands on it. If the bank truly can't supply one, the user marks it unavailable; the chain break across it then needs an accept-with-note like any red statement, so the gap is visible and never silent.

For range-based formats (QBO, Wise CSV, Wealthsimple CSV) the prompt asks for an earlier date range instead of "the previous month". The guide works off each parser's identify/period output and proof level, so it is institution-neutral.

## Backfill start and opening balances

A start date **per account**, set in setup (the first user: around 2021-01-01; their Wise starts 2023, RBC Visa Jan 2022, Amex Apr 2023). It is **not an export cutoff**, and Spendee has no such field. It only tells this app how far back the backfill guide expects statements: it is where the "keep going back" prompt stops and where the missing-statement checklist starts. A stored row dated before the start date is a hint that earlier statements may exist, and the app may say so.

**Every ingested row is exported.** No row is excluded for being dated before the start date, and the review queue and the match search include all rows.

finex exports no opening-balance transaction. It shows each wallet's Spendee starting amount, which the user sets in the wallet's settings in Spendee before the first import. The amount is the Opening of the account's earliest statement (by From) that prints one, less the stored rows posted before it. (Card wallets opened in the window start at 0 and need none.)

The start date can be changed at any time, also after an export, because it changes no exported data. An account's currency can't be changed after an export.

## Transfers

Category **Transfer** on both sides; both sides are kept, so balances match.

- **Wise conversions**: paired by shared `BALANCE-…` id; their fee rows are categorized as fees, not transfers. Only a format that declares such a shared id pairs by it, within the same ~5-day window; the two sides' amounts may differ, since they are in different currencies. An id pair replaces an automatic amount pair holding one of its rows, unless that amount pair has an exported side.
- **Between banks / cards** (card payments, Wise top-ups): pair candidates by equal amount, opposite sign, within a few days (window is the builder's call; ~5 days). Unambiguous pairs are auto-applied; ambiguous ones go to the user to confirm.
- *First user:* **Wealthsimple TFSA / RRSP** are read from Wealthsimple's activities export (`activities-export-YYYY-MM-DD.csv`, all accounts in one file; columns `effective_date, account_type, activity_type, activity_sub_type, description, currency, net_cash_amount, …`). Keep only `activity_type = MoneyMovement` (EFT deposits, institution TRANSFERs, withdrawals); ignore Trade, Dividend, Interest. Wallet chosen by `account_type`. History starts Jan 2025; both wallets open at $0.00. EFT deposits pair with the bank-side debit as Transfer. The two institution transfers in on 2026-05-14 (TFSA $11,842.60, RRSP $3,956.10) came from a **Maple Life group plan** the app doesn't track: categorize as an incoming "Investment transfer in" category, no pair. (Both confirmed by the user.) The export is cumulative, so re-dropping a newer one dedupes by (account, date, time, amount, description); there are no ids.
- **Mirrored (no-statement) wallets**, generic; *first user:* RBC TFSA, RBC Direct Investing: no statements are read. A mirrored wallet is a pairing target. On the Transfers screen the user can pick any unpaired row of a tracked account that is uncategorized or categorized Transfer and send it to one of their mirrored wallets in the same currency. That generates the counterpart in the mirrored wallet (+500 in RBC TFSA for −500 from chequing: opposite sign, same date, same description), pairs the two, and tags both Transfer. Withdrawals mirror the other way. The choice is remembered as a pair rule (the row's account and a description pattern → the mirrored wallet), so later rows like it are paired automatically under the same rule as other unambiguous pairs. Unpairing a mirrored pair deletes the generated row, unless that row has been exported, in which case unpairing is refused. RBC TFSA was opened recently (a GIC, for a rebate), RBC Direct Investing has only two contributions (Jun 2024, $40 + $5), so both start at $0 and need no pre-backfill opening amount. If a contribution came from an untracked source, it goes in via manual entry.
- Pairing owns only uncategorized and Transfer rows. Giving one side of an automatic amount pair another category undoes that pair, and the other side goes back to uncategorized; a pair the user confirmed, a mirrored pair and an id pair stay.
- Pairing never changes a row already in Spendee, nor one in a saved export file the user hasn't confirmed yet.
- A GIC that matures and pays out more than was contributed leaves the wallet negative by the interest. v1 does nothing special; the user adds a matching "Investment income" entry with the manual form if they want it at $0.
- *First user:* ESOP sale proceeds landed in Wise; they are ordinary Wise income, not mirrored.

## Categorization

Rules are applied first. Everything left lands in a review queue. The categorize screen is the layout the user approved (mockup "side panel, v2"):

```
Review queue (N left) │ Category: [Groceries      ]
▶ LOBLAWS #0042 −84.12│ Similar:  [LOBLAWS] contains▾  ☐ only uncategorized
  TAKEOUT CO   −27.40 │ 23 matches · 20 uncategorized · 3 categorized · ☑ all
  TRANSIT PAY   −3.35 │ ┌ ☑ date │ account │ description │ amount │ current ┐
  …                   │ │ … every match listed, scrollable, none hidden … │
                      │ └ already-categorized rows dimmed + unticked     ┘
                      │ ☑ Remember as rule for future imports
                      │ [Apply "Groceries" to 16 selected]
```

- Picking a queue item fills "Similar" with its description; the user edits the search and the match mode (contains / exact).
- **All** matches are listed, including already-categorized ones (dimmed, unticked, overridable). "Only uncategorized" hides them.
- Select all / per-row checkboxes; the button shows the selected count.
- "Remember as rule" saves the search as a rule for future imports.
- The panel also has a **Labels** field next to Category, applied the same way (bulk, per selected row, rememberable as part of the rule). A rule can set a category, labels, or both. Labels from the panel or a rule are only ever added to a row's labels; v1 removes none.
- The panel accepts only categories in the user's own list. A name that isn't in the list shows an **"Add to list"** button; that is the only way a new category enters the list from here. The list lives in the ledger and starts empty.

## Labels

A transaction has one category and any number of labels (app-neutral; each export target decides how to write them). Main use: **telling income apart by source**. The first user has had several jobs, severance and EI, and wants each deposit labelled by job, e.g. category "Salary" + label "Acme", category "Severance" + label "Acme", category "Government benefits" + label "EI". Payroll and EI deposits usually carry the payer in the description, so rules handle most of them; the rest go through the match panel. The same mechanism covers the merchant labels the user already keeps in Spendee (e.g. "Corner Roasters").

The Spendee exporter writes labels to Spendee's **Labels** import field (see Export).

## Export (v1 target: Spendee import format)

The exporter is chosen per install (v1: Spendee only). Everything before export (ledger, reconciliation, transfers, categories) is app-neutral; a target declares its file layout, sign convention, date format and whether it wants one file per wallet.

**Spendee's import** (reported by the user from Spendee's import screen): the user uploads a file, chooses the wallet, then maps each column to one of: *Category name, Labels, Amount, Amount (only expenses), Amount (only income), Date, Type (Expense/Income), Note, Don't import*. Options: for non-existing categories, **"Create a new Category"**; the imported file's date format (`Day-Month-Year`, `Month.Day.Year`, `Year/Month/Day`, …). There is **no currency, original-amount or rate field**, and no transfer type.

So the Spendee exporter writes **one CSV per wallet** (wallet chosen at upload), containing only transactions not yet exported, with columns in this order:

| Column | Maps to | Content |
|---|---|---|
| Date | Date | transaction date, year first (`YYYY/MM/DD` to match the "Year/Month/Day" option; builder confirms the exact separator in the test) |
| Type | Type (Expense/Income) | `Expense` for money out, `Income` for money in |
| Category | Category name | category name |
| Amount | Amount | signed, exact statement amount in the wallet currency (with Type present, the sign is belt-and-braces) |
| Labels | Labels | comma-separated, as Spendee's own export writes them (`Pizza,Burgers`) |
| Note | Note | bank description; plus original amount + rate for foreign-currency rows |

A wallet with a red (unaccepted) statement is not exported. After the user confirms the import, the batch is marked exported. The app shows the user which option to pick for each column and the date format, since Spendee asks every time.

**Categories:** Spendee can create missing categories on import, so the user doesn't have to pre-create "Severance" etc. To avoid typo categories (`Grocieries`), the app keeps the user's own category list (it starts empty) and flags any name in the file that isn't in the list at export time, for the user to confirm.

Changing the category of an already-exported transaction: v1 warns that Spendee already has it and must be edited there.

**Transfers in Spendee:** the import has no transfer type, so app-paired transfers arrive as an Expense on one wallet and an Income on the other, both in category "Transfer" (the import test confirmed one name works for both types). Balances match.

**Import test results** (run 2026-11-27 in a throwaway "Test" wallet, CAD):

- CSV is accepted (`.xls`, `.xlsx`, `.csv`). The header row is skipped by default ("Include first row" unticked).
- Date format list includes `Year-Month-Day` and `Year/Month/Day`; `2026/11/13` parsed as 13 Nov (no day/month swap). The exporter may use ISO `YYYY-MM-DD` with "Year-Month-Day".
- **Type wins over sign:** an `Expense` row with amount `7.00` imported as −7.00. Without a Type column mapped, a negative amount imports as an expense. The exporter writes both.
- Labels: `Maple Life,Coffee` became two labels; multi-word labels survive.
- "Create a new category" created `Zz Test New Category`; Spendee then shows a notice that new categories were created.
- "Transfer" as Expense and as Income both imported under the name "Transfer" (shown with two different icons, i.e. Spendee keeps an expense and an income category). One name in the app is enough.
- A second import into the same wallet **appended** (balance 912.40 → 906.85, earlier rows kept). Spendee does not appear to dedupe, so the app's export ledger is what prevents double imports.
- **The column mapping is not remembered** between imports; the user re-maps each time. The app shows the mapping to choose next to each exported file.
- Wallet balance after file 1: exactly the expected 912.40 (to the cent).

Evidence from the user's existing Spendee data (a 1,012-row export of their hand-entered Amex wallet): the export's `Currency` column is always the wallet currency (CAD) even for purchases entered in a foreign currency, and 36 of those rows hold **sub-cent CAD amounts** (e.g. `-52.1700238`, `-73.64000419`), i.e. Spendee stored its own conversion, not the statement's CAD figure. It also shows real transfer types (`Incoming Transfer` / `Outgoing Transfer`, 39 rows) that the import can't create.

**Foreign-currency transactions:** the ledger keeps original amount, original currency and rate wherever the source has them (RBC Visa, Amex, Wise card rows). Since the import has no currency fields, the Spendee export writes the exact wallet-currency amount and puts the original amount and rate in the note. (Entering foreign amounts in Spendee would let it convert with its own rate, which the evidence above shows drifts off the statement.)

**Dates** (design call): Spendee gets the **transaction date** (what the user remembers), not the posted/effective date. Transfer pairing compares against both dates of a transaction, so a card payment posted days after the chequing debit still pairs.

## Other screens

- **Drop zone / files list**: drop files or pick them; shows each file's detected wallet, period, identification method, status (balanced / red / duplicate / needs info).
- **Wallets overview**: per wallet, coverage, gaps, reconciliation state, unexported count, export button.
- **Transfers to confirm**: ambiguous pairs.
- **Manual transaction entry**: a small form to add a transaction no statement shows (safety valve). Design call: allowed **only in investment wallets**, since statement wallets are fully proven by their statements and a manual entry there could only break the match.

## Left to the builder

Parser interface details in Go; data folder (follow vid-to-gif's `paths.go`); transfer pairing window; page layout beyond the categorize screen; visual style; packaging (`release.ps1` / MSI like vid-to-gif); test strategy, with synthetic or redacted fixtures only in the repo.

**Real statements during development** (user approved): the builder may parse and test against the user's real statement files, kept **outside the repo** (design call: a folder named by an environment variable, e.g. `FINEX_PRIVATE_SAMPLES`; tests that need it skip when it's unset). Each parser is checked against the real files as it is written. Nothing from them is committed.

## Known unknowns

- RBC Visa Dec→Jan statement year handling (no sample).
- Simplii statements spanning pages; Simplii Visa credits/refunds (no sample; refused until seen).
- Whether Amex PDF statements print the foreign amount and rate (not yet checked).
