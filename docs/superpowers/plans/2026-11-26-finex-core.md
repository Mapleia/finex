# finex core engine Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A headless, tested Go engine that takes statement files (RBC Visa PDF and Wise balance CSV first), identifies their wallet and period, records them in a SQLite ledger with exact dedupe, proves each statement balances, and writes a Spendee import CSV per wallet.

**Architecture:** Domain types and the parser contract live in `internal/statement`; parsers are listed explicitly in `internal/parsers`. Layout and import rules: `docs/architecture.md`. Nothing outside `internal/parsers/*` names an institution. `ingest` runs detect → parse → match account → reconcile and produces a preview, and committing that preview writes the ledger. `export` reads the ledger, refuses wallets with unaccepted red statements, adds the one-time opening-balance row and hands rows to the Spendee writer. Everything here is plain Go with no Wails, so it builds and tests on any OS. The desktop app (plan 2) is a thin layer over it, the same split vid-to-gif uses with `internal/appcore`.

**Tech Stack:** Go 1.26.2, `modernc.org/sqlite` (pure Go), stdlib `encoding/csv`, xpdf `pdftotext` 4.06 as an external exe.

**Spec:** `docs/superpowers/specs/2026-11-26-spendee-consolidator-design.md`

**Plan series** (each one produces working, tested software; later plans get written when their turn comes):

1. **Core engine** (this plan): money, registry, RBC Visa PDF + Wise CSV parsers, ledger (with accounts), ingest, reconciliation, Spendee export.
2. Desktop app: Wails shell, setup screen, drop zone / files list, wallets overview (red statements, accept-with-note, export + column mapping shown), categorize side panel with labels and rules.
3. Remaining v1 parsers: RBC QBO (final-balance check), Simplii chequing/savings and Visa, Amex xlsx and PDF (`-table`), EQ savings and card (totals + $0 final), Tangerine, Wealthsimple chequing PDF and activities CSV (multi-wallet), Wise card FX fields.
4. Transfers: Wise conversion pairing by `BALANCE-` id, amount/opposite-sign pairing within 5 days on either date, transfers-to-confirm list, mirror rules for no-statement wallets.
5. Backfill guide and missing-statement checklist, gaps view, inactive wallets ($0.00 final), manual entry for investment wallets.
6. Packaging: pinned `pdftotext` in `deps.json`, `release.ps1`, WiX MSI.

## Global Constraints

- Go 1.26.2; module path `finex`; no cgo. The only new dependency in this plan is `modernc.org/sqlite` (same version as vid-to-gif: v1.60.1).
- **Dependency policy (user: security is a concern; use only well-known, high-visibility packages).** The whole project may use only: the Go standard library, `golang.org/x/*`, `modernc.org/sqlite` (the standard pure-Go SQLite driver), and `github.com/wailsapp/wails/v2` (plan 2). These are the same set vid-to-gif already ships. xlsx (plan 3) is read with stdlib `archive/zip` + `encoding/xml`, not a library. The one external tool, xpdf `pdftotext` 4.06, comes from the official xpdfreader.com download and is pinned by sha256. Adding anything else needs the user's approval in chat first, naming the package and why. Versions are pinned in `go.sum`, and `go mod verify` passes before every commit that touches `go.mod`.
- "Money is stored as integer minor units per currency (JPY has 0 decimals; CAD/USD/MYR 2). No floats anywhere on the money path."
- "Any network access at runtime" is an anti-goal. Nothing in this plan opens a socket.
- "Statement data, account numbers or the ledger ending up in the git repo" is an anti-goal. Every `testdata/` file is synthetic, with made-up merchants, amounts and account numbers.
- Real statements live outside the repo in the folder named by `FINEX_PRIVATE_SAMPLES` (one subfolder per parser package: `rbcvisa/`, `wise/`). Tests that need them `t.Skip` when it is unset.
- PDF text comes from xpdf `pdftotext` 4.06, run as `pdftotext -enc UTF-8 -eol unix <mode> <file.pdf> -`. Parsers must not assume ASCII.
- Sign convention inside the engine: a positive amount is money **into** the wallet. Card balances are stored the same way, so an owed balance of $187.56 is `-18756`. Every proof is then `opening + Σ amounts = closing`.
- **Readable by humans:** every package has a doc comment saying what it is for, and every exported identifier has a doc comment. Code is `gofmt`ed and `go vet ./...` is clean. Names follow Effective Go (no stutter like `ledger.LedgerAccount`; no `util`/`common`). Prefer plain loops and early returns over clever code. Layout and import direction follow `docs/architecture.md`.
- **Changelog:** each task's commit includes new or rewritten entries in `docs/changelog/<area>.md`, written to the rules in `docs/changelog/README.md` (standalone entries that describe what's true now). Diagnosed problems go in `docs/debugging/<area>.md`.
- Spendee CSV header is exactly `Date,Type,Category,Amount,Labels,Note`, with dates as `YYYY/MM/DD` (import test 2026-11-27, "Year/Month/Day").

## Review Focus

1. **A transaction id seen again with a different amount or date** (a re-downloaded, corrected statement). Expected: ingest fails loudly and writes nothing; it never keeps one and silently drops the other. Test: `TestIngestConflictingSourceID` (Task 7).
2. **An older statement added after the wallet's first export.** Its rows would be exported on top of an opening balance that already includes them. Expected: Prepare refuses rows dated before the first exported row. Test: `TestPrepareRefusesRowsBeforeFirstExport` (Task 8).
3. **Amount text in odd shapes**: `1,234.56`, `-$0.05`, `$ 5.00`, JPY `1,000`, CAD `12.345`. Expected: exact minor units, and an error when there are more decimals than the currency allows. Test: `TestParse` table (Task 1).
4. **An RBC Visa statement spanning Dec→Jan.** Expected: December rows get the previous year. Test: `TestParseDecJan` (Task 3).
5. **The same file renamed and dropped again, or a file whose account matches zero or several set-up accounts.** Expected: duplicate refused, naming the earlier ingest; an unmatched file can't be committed until the user picks the account. Tests: `TestPrepareDuplicateBySHA`, `TestPrepareAmbiguousAccount` (Task 8).

---

### Task 1: Module scaffold and money

**Files:**
- Create: `go.mod`, `internal/money/money.go`, `internal/money/money_test.go`

**Interfaces:**
- Produces: `type money.Minor int64`; `money.Parse(s string, decimals int) (Minor, error)`; `money.Format(m Minor, decimals int) string`; `money.Decimals(currency string) (int, bool)`.

- [ ] **Step 1: `go mod init finex`, then set `go 1.26.2` in `go.mod`.**

- [ ] **Step 2: Write the failing test**

```go
func TestParse(t *testing.T) {
	for _, c := range []struct{ in string; dec int; want Minor; err bool }{
		{"3.42", 2, 342, false}, {"$1,234.56", 2, 123456, false},
		{"-$41.27", 2, -4127, false}, {"- $5.00", 2, -500, false},
		{"$ 5.00", 2, 500, false}, {"-$0.05", 2, -5, false},
		{"1.5", 2, 150, false}, {"7", 2, 700, false},
		{"1,000", 0, 1000, false}, {"1000.00", 0, 1000, false},
		{"12.345", 2, 0, true}, {"", 2, 0, true}, {"1.2.3", 2, 0, true}, {"abc", 2, 0, true},
	} {
		got, err := Parse(c.in, c.dec)
		if (err != nil) != c.err || got != c.want { t.Errorf("Parse(%q,%d) = %d,%v", c.in, c.dec, got, err) }
	}
}

func TestFormat(t *testing.T) {
	cases := map[string]string{Format(-4127, 2): "-41.27", Format(5, 2): "0.05", Format(-5, 2): "-0.05", Format(1000, 0): "1000", Format(0, 2): "0.00"}
	for got, want := range cases { if got != want { t.Errorf("got %q want %q", got, want) } }
}

func TestDecimals(t *testing.T) {
	if d, ok := Decimals("JPY"); !ok || d != 0 { t.Fatal("JPY") }
	if d, ok := Decimals("CAD"); !ok || d != 2 { t.Fatal("CAD") }
	if _, ok := Decimals("XXX"); ok { t.Fatal("unknown currency accepted") }
}
```

- [ ] **Step 3: Run `go test ./internal/money/`.** Expected: FAIL, undefined `Parse`.

- [ ] **Step 4: Implement `internal/money/money.go`.** `Parse` removes spaces, `$` and `,`, takes one leading `-`, and requires digits with at most one `.`. Extra decimal digits are allowed only when they are zeros (so JPY `1000.00` is fine). Build the value with integer arithmetic. Never call `strconv.ParseFloat`. `Decimals` is a fixed map: `CAD, USD, MYR, IDR → 2`, `JPY → 0`. Unknown currencies return `ok=false`.

- [ ] **Step 5: Run `go test ./internal/money/`.** Expected: PASS.

- [ ] **Step 6: Commit** `feat: money minor units`.

---

### Task 2: Statement types, registry, pdftotext runner, proc

**Files:**
- Create: `internal/statement/statement.go`, `internal/statement/registry.go`, `internal/statement/registry_test.go`, `internal/pdftext/pdftext.go`, `internal/pdftext/pdftext_test.go`
- Copy unchanged from `%USERPROFILE%\Documents\Code\vid-to-gif`: `internal/proc/proc_windows.go`, `internal/proc/proc_other.go` (change only the package doc comment's "vid2gif" mention)

**Interfaces:**
- Produces, in `statement`:

```go
type Kind string // "chequing", "savings", "credit", "prepaid", "multicurrency", "investment", "mirrored"
type Proof int    // ProofNone, ProofTotals, ProofFinal, ProofStatement, ProofRunning
type Confidence int // None=0, Name=1, Content=2

type File struct {
	Name string
	Data []byte
	Text func(mode string) (string, error) // PDF text; memoized by NewFile
}
func NewFile(name string, data []byte, pdf func(data []byte, mode string) (string, error)) File

type Txn struct {
	Date, Posted    time.Time   // civil dates, UTC midnight; Posted may be zero
	Amount          money.Minor // + = into the wallet
	Description     string
	SourceID        string      // "" = no id; ledger keys by (statement, position)
	ForeignAmount   money.Minor // 0 when not foreign
	ForeignCurrency string
	Rate            string      // as printed, leading "." normalized to "0."
	Balance         *money.Minor // running balance after this row, if printed
}

type Statement struct {
	Account          string // identifier read: card last four, balance id, account number
	Currency         string
	Kind             Kind
	From, To         time.Time
	Opening, Closing *money.Minor
	TotalIn, TotalOut *money.Minor // totals-only formats; TotalOut positive
	IDMethod         string        // "content" | "filename" | "" (user must supply)
	Txns             []Txn         // in statement order, oldest first
}

type Parser struct {
	ID, Institution, Format string // e.g. "rbc-visa-pdf", "RBC", "PDF"
	Kinds  []Kind
	Proof  Proof
	Detect func(File) Confidence
	Parse  func(File) ([]Statement, error)
	Reject func(File) string // optional: hint when the file is this institution's wrong export
}

type UnsupportedError struct{ Hint string }
var ErrAmbiguous = errors.New("more than one parser claims this file")

type Registry struct{ /* unexported */ }
func (r *Registry) Add(p Parser)                       // panics on duplicate ID
func (r *Registry) ByID(id string) (Parser, bool)
func (r *Registry) All() []Parser                      // registration order
func (r *Registry) Detect(f File) (Parser, Confidence, error)
```

- Produces, in `pdftext`: `pdftext.Find(getenv func(string) string, exeDir string) (string, error)` (order: `FINEX_PDFTOTEXT`, `<exeDir>\bin\pdftotext.exe`, `PATH`); `pdftext.Extract(exe string) func(data []byte, mode string) (string, error)`.

- [ ] **Step 1: Write failing registry tests** in `registry_test.go`, using two stub parsers:
  - `TestDetectPicksHighest`: stub A returns `Name`, stub B returns `Content`, so Detect returns B with `Content`.
  - `TestDetectTieIsAmbiguous`: both return `Content`, so `errors.Is(err, ErrAmbiguous)`.
  - `TestDetectNoneUsesRejectHint`: neither claims the file and one `Reject` returns `"use balance statements"`. The result is `*UnsupportedError` with that `Hint`.
  - `TestNewFileMemoizesText`: the pdf func counts calls. Calling `Text("-raw")` twice makes one call; `Text("-table")` makes a second.

- [ ] **Step 2: Run `go test ./internal/statement/`.** Expected: FAIL, undefined.

- [ ] **Step 3: Implement `statement.go` (types) and `registry.go`.** A nil `pdf` func makes `Text` return an error.

- [ ] **Step 4: Write `TestExtractRealPDF`** in `pdftext_test.go`. It skips unless `FINEX_PRIVATE_SAMPLES` is set and `Find` succeeds. It extracts the first `rbcvisa/*.pdf` with `-raw` and asserts the text contains `STATEMENT FROM`.

- [ ] **Step 5: Implement `pdftext.go`.** Write the data to a temp `.pdf` (deleted afterwards). Run `exec.Command(exe, "-enc", "UTF-8", "-eol", "unix", mode, tmp, "-")` with `proc.Hide`. A non-zero exit becomes an error carrying stderr.

- [ ] **Step 6: Run `go test ./internal/statement/ ./internal/pdftext/ ./internal/proc/`.** Expected: PASS (the real-PDF test skips without samples).

- [ ] **Step 7: Commit** `feat: parser registry and pdftotext runner`.

---

### Task 3: RBC Visa PDF parser

**Files:**
- Create: `internal/parsers/rbcvisa/rbcvisa.go`, `internal/parsers/rbcvisa/rbcvisa_test.go`, `internal/parsers/rbcvisa/testdata/feb.txt`, `internal/parsers/rbcvisa/testdata/decjan.txt`

**Interfaces:**
- Consumes: `statement.*`, `money.Parse`.
- Produces: `rbcvisa.Parser() statement.Parser` with `ID "rbc-visa-pdf"`, `Institution "RBC"`, `Format "PDF"`, `Kinds {credit}`, `Proof ProofStatement`.

Raw text shape, verified on 11 real statements (write the fixtures in this shape with made-up values):

```
RBC Rewards+TM VisaJ
JANE DOE 1234 56** **** 4321
STATEMENT FROM FEB 06 TO MAR 05, 2022
...
NEW BALANCE $91.15
PREVIOUS ACCOUNT BALANCE $41.27
FEB 04 FEB 08 SOME BOOKSTORE SPRINGFIELD ON
55134220034000000000001
$3.42
FEB 09 FEB 10 SOME SHOP SHELBYVILLE
55134220034000000000002
Foreign Currency-MYR 20.00 Exchange rate-.357500
$7.15
FEB 10 FEB 10 PAYMENT - THANK YOU / PAIEMENT - MERCI
55134220034000000000003
-$41.27
```

`NEW BALANCE MINIMUM PAYMENT ...` (the payment-slip header) also appears. Take the `NEW BALANCE $x` line, the one followed directly by an amount.

- [ ] **Step 1: Write `testdata/feb.txt`** in the shape above with 4 rows (one foreign, one payment). Previous $41.27; rows +3.42, +7.15, −41.27, +80.58; new balance $91.15.

- [ ] **Step 2: Write the failing tests**

```go
func TestParseFeb(t *testing.T) {
	st := parseFixture(t, "feb.txt", "Visa Statement-4321 2022-03-05.pdf")
	if st.Account != "4321" || st.Currency != "CAD" || st.IDMethod != "content" { t.Fatalf("%+v", st) }
	if !st.From.Equal(date(2022, 2, 6)) || !st.To.Equal(date(2022, 3, 5)) { t.Fatal("period") }
	if *st.Opening != -4127 || *st.Closing != -9115 { t.Fatal("balances must be wallet-signed") }
	if len(st.Txns) != 4 { t.Fatal(len(st.Txns)) }
	t0, t1, t2 := st.Txns[0], st.Txns[1], st.Txns[2]
	if t0.Amount != -342 || !t0.Date.Equal(date(2022, 2, 4)) || !t0.Posted.Equal(date(2022, 2, 8)) { t.Fatalf("%+v", t0) }
	if t0.SourceID != "55134220034000000000001" { t.Fatal(t0.SourceID) }
	if t1.ForeignCurrency != "MYR" || t1.ForeignAmount != 2000 || t1.Rate != "0.357500" { t.Fatalf("%+v", t1) }
	if t2.Amount != 4127 { t.Fatal("payment must be positive") }
}

func TestParseDecJan(t *testing.T) { // STATEMENT FROM DEC 07, 2022 TO JAN 06, 2023
	st := parseFixture(t, "decjan.txt", "x.pdf")
	if !st.From.Equal(date(2022, 12, 7)) || !st.Txns[0].Date.Equal(date(2022, 12, 20)) || !st.Txns[1].Date.Equal(date(2023, 1, 2)) { t.Fatal("year inference") }
}

func TestDetect(t *testing.T) {
	// content fixture → Content; empty text + name "Visa Statement-4321 2022-03-05.pdf" → Name; other → None
}

func TestRealStatementsReconcileAndChain(t *testing.T) {
	// skip unless FINEX_PRIVATE_SAMPLES; for every rbcvisa/*.pdf: opening + Σ = closing,
	// and sorted by From, each Closing == next Opening. Reports file names only, never amounts.
}
```

`parseFixture` builds a `statement.File` whose `Text` returns the fixture for `-raw`. `date` is a test helper for a UTC midnight.

- [ ] **Step 3: Run `go test ./internal/parsers/rbcvisa/`.** Expected: FAIL.

- [ ] **Step 4: Implement `rbcvisa.go`.** Detect is Content when the `-raw` text has `RBC`, `Visa` and `STATEMENT FROM`. It is Name when the filename matches `^Visa Statement-(\d{4}) \d{4}-\d{2}-\d{2}\.pdf$`.
  - Last four come from `\d{4} \d{2}\*\* \*\*\*\* (\d{4})`, with the filename as fallback (`IDMethod "filename"`).
  - The period comes from `STATEMENT FROM ([A-Z]{3}) (\d{2})(?:, (\d{4}))? TO ([A-Z]{3}) (\d{2}), (\d{4})`. A missing from-year is the to-year, minus one when the from-month is after the to-month.
  - A row's year is the to-year, minus one when the row's month is after the to-month.
  - Row loop: a line matching `^([A-Z]{3}) (\d{2}) ([A-Z]{3}) (\d{2}) (.+)$` starts a row. Inside it, a 23-digit line is the `SourceID` and `Foreign Currency-(\w{3}) ([\d,.]+) Exchange rate-([\d.]+)` sets the FX fields. The first line matching `^-?\$[\d,]+\.\d{2}$` ends the row.
  - Every printed amount is negated, and so are `Opening` and `Closing`.
  - Currency is always `CAD`.

- [ ] **Step 5: Run the tests, then run them again with `FINEX_PRIVATE_SAMPLES` set.** Expected: PASS. The real-file test reports all 11 statements reconciled and chained.

- [ ] **Step 6: Commit** `feat: RBC Visa PDF parser`.

---

### Task 4: Wise balance-statement CSV parser

**Files:**
- Create: `internal/parsers/wise/wise.go`, `internal/parsers/wise/wise_test.go`, `internal/parsers/wise/testdata/statement_11111111_CAD_2024-01-01_2024-01-31.csv`, `internal/parsers/wise/testdata/statement_22222222_IDR_2024-01-01_2024-01-31.csv` (header only), `internal/parsers/wise/testdata/transaction-history.csv` (header only)

**Interfaces:**
- Produces: `wise.Parser() statement.Parser` with `ID "wise-balance-csv"`, `Institution "Wise"`, `Format "CSV"`, `Kinds {multicurrency}`, `Proof ProofRunning`.

The real header (copy it into the fixture exactly):
`"TransferWise ID",Date,"Date Time",Amount,Currency,Description,"Payment Reference","Running Balance","Exchange From","Exchange To","Exchange Rate","Payer Name","Payee Name","Payee Account Number",Merchant,"Card Last Four Digits","Card Holder Full Name",Attachment,Note,"Total fees","Exchange To Amount","Transaction Type","Transaction Details Type"`

The transaction-history header starts with `ID,Status,Direction,"Created on"`.

- [ ] **Step 1: Write the CAD fixture**, newest first, UTF-8 with a BOM, 4 rows:
  - `TRANSFER-1` +100.00 → 100.00
  - `CARD-2` −12.34 → 87.66
  - `FEE-BALANCE-3` −0.50 → 87.16
  - `BALANCE-4` −50.00 → 37.16
  - Dates use DD-MM-YYYY: `TRANSFER-1` on 01-01-2024, `CARD-2` and `FEE-BALANCE-3` on 05-01-2024, `BALANCE-4` on 10-01-2024.

- [ ] **Step 2: Write the failing tests**
  - `TestParseCAD`:
    - Account is `"11111111"` from the filename, Currency `"CAD"` from the content, period 2024-01-01..2024-01-31, `IDMethod "content"`.
    - Txns are **oldest first**. `Txns[0].SourceID == "TRANSFER-1"`, `Opening == 0`, `Closing == 3716`, and every `Balance` is set.
    - The Description is kept.
  - `TestEmptyBalanceYieldsNoStatement`: the IDR header-only file returns zero statements and no error.
  - `TestRejectsTransactionHistory`: Detect returns None. Reject's hint mentions "balance statement".
  - `TestRealStatements`: skips without samples. Each `wise/*.csv` parses, and each row's `Balance` equals the previous balance plus its amount.

- [ ] **Step 3: Run the tests.** Expected: FAIL.

- [ ] **Step 4: Implement `wise.go`.**
  - Strip the BOM and map columns by header name.
  - Detect is Content when the header has both `TransferWise ID` and `Running Balance`.
  - The filename regex `^statement_(\d+)_([A-Z]{3})_(\d{4}-\d{2}-\d{2})_(\d{4}-\d{2}-\d{2})\.csv$` gives the balance id and period. Content without a matching name leaves `Account ""` for the user to pick.
  - Amounts use `money.Parse` with `money.Decimals(Currency)`. Reverse the rows to oldest first.
  - `Opening = oldest.Balance − oldest.Amount`.
  - Card FX fields are left empty (plan 3).

- [ ] **Step 5: Run `go test ./internal/parsers/wise/` with and without samples. Expected: PASS.

- [ ] **Step 6: Commit** `feat: Wise balance statement parser`.

---

### Task 5: Ledger foundation: open, migrations, accounts, categories, backup

**Files:**
- Create: `internal/ledger/ledger.go` (Open, Close, migrations), `internal/ledger/accounts.go`, `internal/ledger/backup.go`, `internal/ledger/ledger_test.go`, `internal/ledger/accounts_test.go`
- Modify: `go.mod` (add `modernc.org/sqlite v1.60.1`; run `go mod verify`)

**Interfaces:**
- Consumes: `statement.Kind`, `statement.Registry.ByID`, `money.Decimals`.
- Produces:

```go
func Open(path string) (*Ledger, error) // runs pending migrations; WAL; foreign_keys=ON
func (l *Ledger) Close() error

type Account struct {
	ID          string         // stable slug, e.g. "rbc-visa"
	Institution string
	Kind        statement.Kind
	Formats     []string       // parser IDs
	Currency    string
	Wallet      string         // Spendee wallet name
	Match       string         // identifier suffix, e.g. "4321" or a Wise balance id
	Start       time.Time      // zero = no start date; rows before it are never exported
}
func (l *Ledger) AddAccount(reg *statement.Registry, a Account) error
func (l *Ledger) UpdateAccount(reg *statement.Registry, a Account) error
func (l *Ledger) Accounts() ([]Account, error) // by ID
func (l *Ledger) Account(id string) (Account, bool, error)

func (l *Ledger) SetCategories(names []string) error // replaces the list; trims, drops empties and duplicates
func (l *Ledger) Categories() ([]string, error)      // in the order given

func (l *Ledger) Backup(dir string, now time.Time) (string, error) // VACUUM INTO dir/finex-YYYYMMDD-HHMMSS.db; keeps newest 20
```

Decisions:
- Migrations are a `[]func(*sql.Tx) error` slice, as in vid-to-gif's `internal/shelf/migrate.go`. `PRAGMA user_version` records how many have run, and each one runs in its own SQL transaction. A shipped migration is never edited.
- The first migration creates `accounts` and `categories`. `accounts.formats` is a JSON array.
- `AddAccount` and `UpdateAccount` reject a duplicate or empty ID, an empty `Wallet`, a currency `money.Decimals` doesn't know, empty `Formats`, and a format ID that `reg.ByID` doesn't know or whose parser doesn't list `Kind`. Each rejection is an error naming the field.

- [ ] **Step 1: Write failing tests**
  - `TestOpenMigratesOnce`: Open, Close, Open again on the same path. `user_version` equals `len(migrations)` and no error occurs.
  - `TestOpenNewerSchemaRefuses`: a db with a `user_version` above `len(migrations)` gives an error saying the app is older than the data.
  - `TestAddAccountValidation`: a table of the rejects above, plus one valid account that round-trips through `Account()` with every field equal (including `Start`).
  - `TestCategoriesRoundTrip`: `[" Groceries", "Groceries", "", "Salary"]` reads back as `["Groceries", "Salary"]`.
  - `TestBackup`: after 22 backups with distinct `now` values, 20 files remain, the oldest two are gone, and the newest opens with `Open` and lists the same accounts.

- [ ] **Step 2: Run `go test ./internal/ledger/`.** Expected: FAIL.

- [ ] **Step 3: Implement.** Expected: PASS.

- [ ] **Step 4: Commit** `feat: ledger foundation with accounts and backups`.

---

### Task 6: Reconciliation

**Files:**
- Create: `internal/reconcile/reconcile.go`, `internal/reconcile/reconcile_test.go`

**Interfaces:**
- Produces:

```go
func Check(st statement.Statement, proof statement.Proof) []string // problems as plain sentences; nil = balanced
type Link struct{ From, To time.Time; Opening, Closing *money.Minor }
type Break struct{ Index int; Want, Got money.Minor } // Links[Index].Opening != Links[Index-1].Closing
func Chain(links []Link) []Break // links sorted by From
```

- [ ] **Step 1: Write failing tests**
  - `ProofStatement`: a balanced statement gives nil. One cent off gives one problem naming both figures, formatted with `money.Format` (e.g. `"opening 41.27 + rows -54.45 = -13.18, statement says -13.19"` (ASCII minus, from `money.Format`)). A missing Opening or Closing gives a problem.
  - `ProofRunning`: a row whose `Balance` disagrees gives a problem naming the row's date and description. With a nil Opening, the first row seeds the balance.
  - `ProofTotals`: credits ≠ TotalIn gives a problem, and debits ≠ TotalOut gives a problem.
  - `ProofFinal`, `ProofNone`: always nil.
  - `Chain`: a break at index 2 reports Want/Got. Overlapping periods (`links[i].From <= links[i-1].To`, as with range exports like Wise) are skipped. Links with a nil balance are skipped.

- [ ] **Step 2: Run, implement, run.** Expected: FAIL, then PASS.

- [ ] **Step 3: Commit** `feat: statement and chain reconciliation`.

---

### Task 7: Ledger records: files, statements, transactions, batches

**Files:**
- Create: `internal/ledger/records.go`, `internal/ledger/records_test.go`
- Modify: `internal/ledger/ledger.go` (append migration 2: `files`, `statements`, `txns`, `batches`)

**Interfaces:**
- Consumes: Task 5's `Ledger`, `Account`; `statement.Statement`, `statement.Txn`, `money.Minor`.
- Produces:

```go
type FileRecord struct{ SHA, Name, ParserID string; IngestedAt time.Time }
type StatementRecord struct {
	AccountID string
	IDMethod  string // content | filename | manual
	St        statement.Statement
	Problems  []string
}
type IngestResult struct{ New, AlreadyKnown int }
var ErrConflict = errors.New("ledger: same transaction id with different details")
func (l *Ledger) Ingest(f FileRecord, sts []StatementRecord) (IngestResult, error) // one SQL transaction; any error → nothing written
func (l *Ledger) FileBySHA(sha string) (FileRecord, bool, error)

type Statement struct {
	ID int64; FileSHA, AccountID string; From, To time.Time
	Opening, Closing *money.Minor; Problems []string; AcceptNote string
}
func (l *Ledger) Statements(accountID string) ([]Statement, error) // by From
func (l *Ledger) Accept(statementID int64, note string) error      // empty note → error

type Txn struct {
	ID, StatementID int64; AccountID string; Position int
	Date, Posted time.Time; Amount money.Minor; Description, SourceID string
	ForeignAmount money.Minor; ForeignCurrency, Rate string
	Category string; Labels []string; BatchID int64 // 0 = not exported
}
func (l *Ledger) Txns(accountID string) ([]Txn, error) // by Date, StatementID, Position
func (l *Ledger) SetCategory(ids []int64, category string, labels []string) error
func (l *Ledger) FirstExportedDate(accountID string) (time.Time, bool, error)
func (l *Ledger) HasBatch(accountID string) (bool, error)
func (l *Ledger) ConfirmBatch(accountID string, txnIDs []int64, opening *money.Minor, at time.Time) (int64, error)
```

Schema (the decisions; columns follow the structs):
- `files(sha PRIMARY KEY, ...)`, `statements(id, file_sha REFERENCES files, ...)`, `txns(id, statement_id REFERENCES statements, ...)`, `batches(id, account_id, opening, confirmed_at)`. Every `account_id` column `REFERENCES accounts(id)`.
- Dates are stored as `TEXT 'YYYY-MM-DD'`, money as `INTEGER`, labels as a JSON array.
- `CREATE UNIQUE INDEX txn_source ON txns(account_id, source_id) WHERE source_id <> ''`.
- `CREATE UNIQUE INDEX txn_pos ON txns(statement_id, position)`.

- [ ] **Step 1: Write failing tests** (ledger at `t.TempDir()/finex.db` with one or two accounts added)
  - `TestIngestAndReadBack`: one file, one statement, three txns. `Txns` returns them in order with every field intact, including FX. (The running `Balance` is checked at ingest and not stored.)
  - `TestIngestOverlapCountsKnown`: a second file repeats 2 of the txn ids, identical, plus 1 new, giving `New 1, AlreadyKnown 2`.
  - `TestIngestConflictingSourceID`: the same id with a different amount gives `errors.Is(err, ErrConflict)`. `FileBySHA` for the second file is false (rolled back).
  - `TestRowsWithoutIDKeyByPosition`: two txns with empty `SourceID` and identical fields in one statement both get stored.
  - `TestAcceptNeedsNote`
  - `TestConfirmBatch`:
    - After confirming, those txns have `BatchID != 0`, `HasBatch` is true and `FirstExportedDate` is the earliest.
    - Confirming the same id again errors and writes nothing.
    - Confirming an id from another account errors.
  - `TestSetCategory`: labels round-trip as a slice.

- [ ] **Step 2: Run.** Expected: FAIL.

- [ ] **Step 3: Implement.** In `Ingest`, first look up each `SourceID` for the account. A row with the same date, amount and description counts as `AlreadyKnown`. Any difference returns `ErrConflict` naming the id and both amounts, and rolls back.

- [ ] **Step 4: Run.** Expected: PASS.

- [ ] **Step 5: Commit** `feat: ledger records with exact dedupe`.

---

### Task 8: Ingest (prepare and commit)

**Files:**
- Create: `internal/parsers/parsers.go`, `internal/ingest/ingest.go`, `internal/ingest/ingest_test.go`

**Interfaces:**
- Consumes: `statement.Registry.Detect`, `ledger.Accounts`, `ledger.*`, `reconcile.Check`.
- Produces:

`parsers.Registry() *statement.Registry`: a doc-commented literal list adding `rbcvisa.Parser()` then `wise.Parser()`. It's the only place parsers are listed.

```go
type Planned struct {
	St         statement.Statement
	AccountID  string   // "" until matched or picked
	Candidates []string // account IDs that fit; the user picks when len != 1
	Problems   []string // from reconcile.Check
	Refused    string   // non-empty → this statement can't be committed (see Review Focus 2)
}
type Preview struct {
	SHA, Name, ParserID string
	Duplicate *ledger.FileRecord // already ingested under this content
	Unsupported string           // no parser; carries the Reject hint if any
	Err string                   // parser failed
	Statements []Planned
}
func Prepare(reg *statement.Registry, led *ledger.Ledger, f statement.File) Preview // accounts come from led.Accounts()
func Commit(led *ledger.Ledger, p Preview, now time.Time) (ledger.IngestResult, error)
```

- Account matching: an account fits when `Formats` contains the parser ID, `Currency` equals `St.Currency`, and `St.Account` ends with `Match`. An empty `St.Account` fits every account with the right format and currency, so the user picks.
- The user edits `AccountID`, `St.From` and `St.To` on the Preview before `Commit`. Commit sets `IDMethod "manual"` for any statement whose AccountID wasn't the single auto-match, or whose period was empty.
- `Commit` errors when there's a Duplicate, a statement has an empty AccountID or zero period, or a statement is Refused. It never commits part of a file.

- [ ] **Step 1: Write failing tests**, using `parsers.Registry()`, the Wise CAD fixture, and a ledger with two accounts (Wise CAD `Match "11111111"`, Wise USD):
  - `TestPrepareMatchesAccount`: `AccountID == "wise-cad"` and no Problems.
  - `TestPrepareDuplicateBySHA`: commit, then prepare the same bytes under another name. `Duplicate.Name` is the first name and `Commit` errors.
  - `TestPrepareAmbiguousAccount`: rename the fixture to `export.csv`. `AccountID == ""`, `Candidates == ["wise-cad"]`, and Commit errors until AccountID and the period are set. It then succeeds and the record shows `IDMethod "manual"`.
  - `TestPrepareUnsupported`: random bytes give a non-empty `Unsupported`. `transaction-history.csv` gives the Wise hint.
  - `TestPrepareRefusesRowsBeforeFirstExport`:
    - Commit, then `ConfirmBatch` all rows.
    - Prepare a fixture whose new ids are dated before the first exported date. `Refused` names the count and the date.
    - A fixture with only later new rows isn't refused.
  - `TestPrepareKeepsRedStatements`: a fixture with a broken running balance still commits, with Problems stored, so red is visible and never dropped.

- [ ] **Step 2: Run, implement, run.** Expected: FAIL, then PASS.

- [ ] **Step 3: Commit** `feat: ingest preview and commit`.

---

### Task 9: Spendee export

**Files:**
- Create: `internal/export/spendee/spendee.go`, `internal/export/spendee/spendee_test.go`, `internal/export/export.go`, `internal/export/export_test.go`

**Interfaces:**
- Produces, in `spendee`:

```go
type Row struct{ Date time.Time; Amount money.Minor; Category string; Labels []string; Note string }
func Write(w io.Writer, rows []Row, decimals int) error // error if a label contains ','
var Mapping = []string{"Date → Date (format Year/Month/Day)", "Type → Type", "Category → Category name (non-existing: Create a new Category)", "Amount → Amount", "Labels → Labels", "Note → Note"}
```

- Produces, in `export`:

```go
type File struct {
	AccountID, Wallet, Name string // Name: "<Wallet> YYYY-MM-DD.csv", unsafe filename chars replaced by "_"
	CSV     []byte
	TxnIDs  []int64
	Opening *money.Minor // non-nil when this file carries the opening-balance row
}
type BlockedError struct{ Reasons []string }
var ErrUncategorized = errors.New("export: uncategorized transactions")
var ErrNothing = errors.New("export: nothing new")
func Build(led *ledger.Ledger, acct ledger.Account, today time.Time) (File, error)
func Confirm(led *ledger.Ledger, backupDir string, f File, now time.Time) error // led.Backup first, then led.ConfirmBatch; a failed backup confirms nothing
```

Build's rules, in order:
1. Blocked when any statement for the account has Problems and no AcceptNote. Also blocked by a `reconcile.Chain` break whose later statement has no AcceptNote. Reasons name the statement period.
2. Rows are the unexported txns dated on or after `acct.Start` (when non-zero).
3. Any of those with an empty Category gives `ErrUncategorized` (with the count wrapped in).
4. If `!HasBatch`, prepend the opening row. Its amount is the first row's statement Opening plus the amounts of the earlier rows in that statement (those before Start). It is dated the first row's date, with category `"Opening balance"` and note `"Opening balance"`, and is omitted when the amount is zero.
5. The note is the description. A foreign row appends ` (MYR 20.00 @ 0.357500)` (currency, amount formatted with that currency's decimals, then the rate).

- [ ] **Step 1: Write failing writer tests**
  - `TestWriteExact`: two rows give exactly:

```
Date,Type,Category,Amount,Labels,Note
2026/11/02,Income,Salary,1000.00,Acme,PAYROLL ACME
2026/11/05,Expense,Food & Drink,-1.23,"Maple Life,Coffee",SHOP
```

  - `TestWriteJPY`: −1000 with 0 decimals gives `-1000`.
  - `TestWriteRejectsCommaLabel`

- [ ] **Step 2: Write failing Build tests.** Build the ledger state directly: parse `internal/parsers/wise/testdata/` fixtures with `wise.Parser()`, run `reconcile.Check` for Problems, and call `ledger.Ingest` and `SetCategory`. Don't import `internal/ingest`, which is built in parallel.
  - `TestBuildFirstExportHasOpening`: Start 2024-01-02 drops `TRANSFER-1`. The opening row is +100.00 and the file holds 3 rows plus the opening.
  - `TestBuildSecondExportOnlyNew`: Confirm, ingest a later fixture, Build. Only the new rows appear and there's no opening.
  - `TestBuildBlockedByRedStatement`, then `Accept` with a note, then Build succeeds.
  - `TestBuildUncategorized`
  - `TestBuildNothingNew`
  - `TestConfirmBacksUpFirst`: Confirm with a `backupDir` that's a regular file (so the backup can't be written) errors, and `HasBatch` stays false. With a real dir, one backup file appears and the batch is recorded.

- [ ] **Step 3: Run, implement, run** `go test ./...`. Expected: all PASS. With `FINEX_PRIVATE_SAMPLES` set, the real-file tests pass too.

- [ ] **Step 4: Commit** `feat: Spendee CSV export`.
