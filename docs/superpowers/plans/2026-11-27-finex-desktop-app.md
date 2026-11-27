# finex desktop app Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A Windows desktop app over the plan 1 engine. With it a user can set up accounts and categories, drop statement files and commit them, see red statements and accept them with a note, export each wallet with Spendee's column mapping shown, and categorize in bulk with the side panel, labels and remembered rules.

**Architecture:** `cmd/finex` is Wails glue only: one bound method per page call, each calling `internal/appcore`. `appcore` has no Wails import. It holds the ledger, runs one operation at a time, keeps every preview and built export on the Go side, and sends the page view structs with amounts already formatted as text. The page sends back only IDs and the user's edits, and Go checks them again before it writes anything. `internal/categorize` holds rules and the match search. The page is plain JS modules with no build step: one DOM module and one pure `*-state.js` module per screen, and the state modules are tested with `node --test`. This is the split vid-to-gif uses (`cmd/vid2gif-app`, `internal/appcore`, `internal/debuglog`, `frontend/state.js`).

**Tech Stack:** Go 1.26.2, `github.com/wailsapp/wails/v2` v2.17.0 (WebView2), `modernc.org/sqlite` v1.60.1, plain HTML/CSS/JS (ES modules), Node 22+ for `node --test`.

**Spec:** `docs/superpowers/specs/2026-11-26-spendee-consolidator-design.md`. Layout and import direction are in `docs/architecture.md`. Both are binding.

**Plan series:** this is plan 2 of 6, as listed in `docs/superpowers/plans/2026-11-26-finex-core.md`. These are left to later plans: inactive accounts and the gaps view (plan 5), mirrored accounts and their mirror rules (plan 4), and packaging, the icon and the bundled `pdftotext` (plan 6). The setup screen therefore offers only kinds that have a parser.

## Global Constraints

- **Dependencies:** only the Go standard library, `golang.org/x/*`, `modernc.org/sqlite` and `github.com/wailsapp/wails/v2` **v2.17.0** (vid-to-gif's version). Wails' own transitive modules come with it. Anything else needs the user's approval in chat first. `go mod verify` passes before every commit that touches `go.mod`.
- **Readable code:** every package and exported name has a doc comment. Code is `gofmt`ed and `go vet ./...` is clean. Naming follows Effective Go. There are no `util` or `common` packages. Imports point only downward in `docs/architecture.md`'s layer list, and `internal/appcore` never imports Wails (Task 6 checks this).
- **Changelog:** each task's commit adds or rewrites entries in the `docs/changelog/<area>.md` file named in that task, following `docs/changelog/README.md`.
- **TDD:** write the test, run it, and paste the RED output (the failing lines) into the task report before you implement. Then run it GREEN.
- **No real personal or financial values** anywhere: fixtures, tests, docs, comments, commit messages. Use made-up merchants, amounts and account numbers, such as `4321`, `SHOP`, `PAYROLL ACME` and the existing `testdata/` files.
- **Defect checklist** (every task):
  1. No check passes when nothing was checked. An empty list, zero rows or zero matches is an error or an explicit "nothing", never a silent pass.
  2. No empty field or ID matches everything. A blank search text, rule pattern, account ID or selection is refused.
  3. Never trust state from across the page boundary. The page sends IDs and edits only, and Go re-reads the ledger and re-checks before it writes.
- **Debug log:** off by default. A `debuglog.Printf` argument is never a `ledger.Txn`/`statement.Txn` field, an account `Match`, a file name or a wallet name. Logging is an allow-list: `Printf` masks every argument as `…` unless it is wrapped in `debuglog.Safe`, which takes only text and integers (step names, parser IDs, statement indexes, counts). An error argument logs as its Go type only. Never pass error text or a file path to `Safe`. The format string is a program constant. Tasks 6 to 10 wrap their step names, parser IDs and counts in `debuglog.Safe` and nothing else (Task 4).
- **Money on the page:** amounts cross the boundary only as text from `money.Format`. The page never does arithmetic on money.
- **Concurrency:** `appcore` holds one mutex around every operation. Inside `AddFiles` at most **4** files are prepared at once (`maxExtract = 4`), because `pdftotext` is the slow step. Commits run one at a time.
- **Data folder:** `%LOCALAPPDATA%\finex\` holds `finex.db`, `backups\`, `logs\` and `webview\`.
- **Build:** `go build -trimpath -tags desktop,production -ldflags "-H windowsgui -s -w" -o dist/finex.exe ./cmd/finex`. No `wails` CLI. Page tests: `node --test "cmd/finex/frontend/*.test.js"`.
- **Comments:** concise and plain. After its feature commit, each task trims wordy comments in the packages it owns, as a separate commit `docs: trim comments in <package>`: T1 `ledger` and `money`, T2 `ingest`, T3 `export` and `export/spendee`, T4 `debuglog`, T5 `categorize`, T6 `appcore.go` and `cmd/finex`, T7 to T10 only their own new files. A package no task owns stays untouched.
- **Parallel tasks** run in separate git worktrees. Tasks in the same wave share no file, including changelog files (see Waves).

## Review Focus

1. **Stale or forged page state:** IDs from an old search, a preview edited to an account that no longer fits, a file saved and then recategorized before Confirm. Expected: Go refuses and writes nothing. Tests: `TestApplyRejectsIDsOutsideSearch` (Task 5), `TestEditFileWrongAccountIsRefused` (Task 8), `TestConfirmExportRefusesChangedLedger` (Task 9).
2. **Blank or whitespace-only search text, rule pattern or selection.** Expected: an error, never "matches every transaction". Tests: `TestSearchBlankText`, `TestApplyEmptySelection` (Task 5), `TestAddRuleRejectsBlank` (Task 1).
3. **The same file twice in one drop, or a renamed copy of one already pending.** Expected: the second is shown as a duplicate and can't be committed. Test: `TestAddFilesSameContentTwice` (Task 8).
4. **Removing an account that has ingested but unexported statements, then dropping the same file again.** Expected: the account, its ingested statements and rows, and now-empty file records go together, and the re-drop is accepted. An exported account can't be removed. Tests: `TestRemoveAccountFreesFiles`, `TestRemoveAccountAfterExport` (Task 1), `TestAddFilesRedropAfterRemoval` (Task 8).
5. **Recategorizing a transaction that has already been exported.** Expected: the change is applied in the ledger, and the result counts it and tells the user to edit it in Spendee too. The spec says v1 warns. Test: `TestApplyCountsExported` (Task 5).
6. **A row dated before the account's `Start`.** `Start` is only a backfill hint, never a cutoff. Expected: the row is exported, listed in the queue and found by the search, and the opening row is the balance before the first stored row (the earliest printed Opening less the stored rows whose Posted date, or Date when Posted is zero, is before that statement's `From`), omitted when zero. Tests: `TestBuildExportsRowsBeforeStart`, `TestBuildOpeningWithOverlap`, `TestBuildOpeningBeforeEarliestPrinted` (Task 3), `TestQueueIncludesRowsBeforeStart` (Task 5).
7. **Labels.** Expected: the panel and rules only ever add labels, and v1 removes none. Test: `TestApplyAddsLabelsKeepsOthers` (Task 5).

---

## Waves

```
Wave 1 (parallel):  T1 ledger+money   T2 ingest   T3 export   T4 debuglog
                        │    │            │           │          │
Wave 2 (parallel):  T5 categorize◄─T1     │           │          │
                    T6 shell+appcore◄─T1, T4 ─────────┼──────────┘
                        │                 │           │
Wave 3 (parallel):  T7 setup◄─T6   T8 files◄─T2,T5,T6   T9 wallets◄─T3,T6   T10 categorize panel◄─T5,T6
```

Who owns which shared files:

| File | Owner |
|---|---|
| `go.mod`, `go.sum`, `cmd/finex/main.go`, `cmd/finex/frontend/index.html`, `app.js`, `styles.css`, `package.json`, `internal/appcore/appcore.go`, `internal/appcore/appcore_test.go` | T6 creates them, except `go.mod` and `go.sum`, which it modifies. In wave 3 only T8 edits `main.go` and `app.go`, to add file drop. |
| `docs/architecture.md`, `docs/changelog/architecture.md`, `.gitignore` | T6 only. T4 and T5 don't touch them. |
| `amountText`, `appendCategories` (in `appcore.go`), `addTestAccount`, `ingestFixture` (in `appcore_test.go`) | T6 defines each once. Wave-3 tasks call them and add no other package-level helper unless its name starts with its own file's stem (`setup`, `files`, `wallets`, `categorize`). |
| screen stubs `cmd/finex/frontend/{setup,files,wallets,categorize}.js` and `.css` | T6 creates them, and each wave-3 task fills only its own pair |
| changelog | T1 `ledger.md` · T2 `ingest.md` · T3 `export.md` · T4 `foundations.md` · T5 `categorization.md` · T6 `app.md` + `build.md` + `architecture.md` · T7 `app.md`, which it shares with no one in wave 3 · T8 `ingest.md` · T9 `reconciliation.md` + `export.md` · T10 `categorization.md` |

---

### Task 1: Ledger: rules, settings, per-row categorizing, account removal, deferred minors

Engine change. Plan 2 needs a rules table (the spec's "Rules: match (contains / exact on description) → category"), one setting (debug log on or off; the project has no JSON config), a write that gives each row its own labels in one SQL transaction (labels are added per row, see Task 5), and account removal from the spec's setup section (an unexported account is removed together with its ingested statements and rows; an exported account can't be removed). It relaxes the `Start` lock on `UpdateAccount`: `Start` is only a backfill hint, so it can change after an export. It also picks up the deferred ledger minors from `2026-11-26-finex-core-followups.md`: Task 5 Kind/duplicate formats, Task 7 M1, M5 and M6.

**Files:**
- Modify: `internal/ledger/ledger.go` (migration 3), `internal/ledger/accounts.go`, `internal/ledger/records.go`, `internal/money/money.go`
- Create: `internal/ledger/rules.go`, `internal/ledger/rules_test.go`
- Test: `internal/ledger/accounts_test.go`, `internal/ledger/records_test.go`, `internal/money/money_test.go`
- Changelog: `docs/changelog/ledger.md`

**Interfaces:**
- Produces:

```go
// money
func Currencies() []string // every supported code, sorted

// ledger
type MatchMode string
const (
	Contains MatchMode = "contains" // case-insensitive substring of the description
	Exact    MatchMode = "exact"    // case-insensitive, whole description, surrounding spaces ignored
)
type Rule struct {
	ID       int64
	Mode     MatchMode
	Pattern  string   // trimmed, never empty
	Category string   // "" = leave the category alone
	Labels   []string // added to a row's labels
}
func (l *Ledger) AddRule(r Rule) (int64, error) // rejects blank Pattern, unknown Mode, no Category and no Labels, a label containing ','
func (l *Ledger) Rules() ([]Rule, error)        // by ID, oldest first: the first match wins
func (l *Ledger) RemoveRule(id int64) error     // unknown id is an error

type CategoryChange struct {
	ID       int64
	Category string
	Labels   []string
}
func (l *Ledger) SetCategoryEach(changes []CategoryChange) error // writes each Category and Labels verbatim, like SetCategory ("" blanks the category); one SQL transaction; empty list or unknown id = error, nothing written

func (l *Ledger) RemoveAccount(id string) error // an exported account (HasBatch) is refused; otherwise deletes its ingested txns and statements, then file rows left with no statement, then the account, in one SQL transaction

func (l *Ledger) Setting(key string) (string, error) // "" when unset
func (l *Ledger) SetSetting(key, value string) error
```

- Migration 3 (append to `migrations`; never edit 1 or 2):

```sql
CREATE TABLE rules (
	id       INTEGER PRIMARY KEY,
	mode     TEXT NOT NULL CHECK (mode IN ('contains', 'exact')),
	pattern  TEXT NOT NULL CHECK (pattern <> ''),
	category TEXT NOT NULL,
	labels   TEXT NOT NULL -- JSON array
);
CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
```

- `UpdateAccount` after an export (`HasBatch`) refuses only a change to `Currency`. `Start` can be set, changed or cleared, because it changes no exported data. The `ID` never changes, since the account is found by it. The doc comments in `accounts.go` that say rows before `Start` are never exported and that `Currency` and `Start` are fixed are rewritten: `Start` is a backfill hint, and only `Currency` is locked once an export exists.
- `Account.validate` also refuses: a `Kind` that is not one of the seven `statement` kinds, a parser ID listed twice in `Formats` (the error names `Formats`), and a format whose parser's `Institution` differs from `a.Institution` (the error names `Institution`). The setup screen relies on that last check (Task 7).
- `Ingest` refuses a `StatementRecord` whose `IDMethod` is not `content`, `filename` or `manual`, and writes nothing. It checks the errors from `LastInsertId`/`RowsAffected` everywhere in `records.go` instead of discarding them.

- [ ] **Step 1: Write failing tests.**
  - `TestCurrenciesSorted`: `Currencies()` contains `"CAD"` and `"JPY"`, is sorted, and has `len == 17`.
  - `TestRulesRoundTrip`: add the keyed literals `Rule{Mode: Contains, Pattern: "  shop ", Category: "Food & Drink"}` and `Rule{Mode: Exact, Pattern: "PAYROLL ACME", Category: "Salary", Labels: []string{"Acme"}}` (`ID` is the first field). `Rules()` returns both in that order, with the pattern stored as `"shop"`. `RemoveRule` on the first leaves one. `RemoveRule(999)` errors.
  - `TestAddRuleRejectsBlank`: Pattern `""` and `"   "`, Mode `"regex"`, Category `""` with nil Labels, and Labels `{"a,b"}` each error, and `Rules()` stays empty.
  - `TestSetCategoryEach`: two rows get different labels in one call and read back. A change with `Category ""` blanks that row's category (the write is verbatim). A list holding one unknown id changes neither row. An empty list errors.
  - `TestRemoveAccountFreesFiles`: ingest a file for account `a`, then `RemoveAccount("a")`. `Statements("a")` and `Txns("a")` are empty, `FileBySHA` reports false, and the same `Ingest` call succeeds again after re-adding the account.
  - `TestRemoveAccountAfterExport`: after `ConfirmBatch`, `RemoveAccount` errors and nothing is deleted. `RemoveAccount("")` and `RemoveAccount("nope")` error.
  - `TestUpdateAccountStartAfterExport`: this replaces the two `Start` rows of the existing `TestUpdateAccountAfterExport`, which keeps its `Currency` row and its wallet rename. After `ConfirmBatch`, setting `Start` to another date and then clearing it both succeed and read back. Changing `Currency` still errors, naming the field and "exported".
  - `TestRemoveAccountKeepsSharedFile`: one file with statements for accounts `a` and `b`. Removing `a` keeps the file record and `b`'s rows.
  - `TestSettings`: an unset key reads `""`. Set, then read back. Set again, and the value is overwritten.
  - `TestAddAccountValidation` gets new cases. The test registry holds only `stub-pdf` (Institution `Stub`), so each new case must get past the parser lookup: Formats `{"stub-pdf","stub-pdf"}` errors with text containing `Formats`, and Institution `"Other"` with `stub-pdf` errors with text containing `Institution`. Each case asserts the error text, not just `err != nil`. Kind `"cheque"` already errors today (the existing `Kinds` check), so it is a regression test and is labelled so: a check that passes before it is implemented proves nothing.
  - `TestIngestRejectsBlankIDMethod`: an `IDMethod` of `""` errors, and `FileBySHA` reports false.
  - `TestIngestAllAlreadyKnown`: a second file whose every SourceID is already stored gives `IngestResult{New: 0, AlreadyKnown: n}`, and the statement is stored.
- [ ] **Step 2: Run** `go test ./internal/ledger/ ./internal/money/`. Expected: FAIL, with undefined `Currencies`, `AddRule`, `SetCategoryEach`, `RemoveAccount` and `Setting`, and `TestUpdateAccountStartAfterExport` failing on the `Start` refusal, and the two new `TestAddAccountValidation` cases failing (the `cheque` case already passes). Paste the output.
- [ ] **Step 3: Implement** the interfaces above. In `UpdateAccount`, delete the `Start` branch of the after-export check and keep the `Currency` one. `RemoveAccount` deletes files with `DELETE FROM files WHERE sha NOT IN (SELECT file_sha FROM statements)`, scoped to the SHAs the account's statements used. Rewrite the two `accounts.go` comments named above.
- [ ] **Step 4: Run** `go test ./internal/ledger/ ./internal/money/ && go vet ./...`. Expected: PASS. Also run `go test ./...`, which shows that ingest and export still pass.
- [ ] **Step 5: Changelog** `ledger.md`. Add entries for: rules (first match wins; a blank pattern is impossible, through both a CHECK and Go); the settings table (why it exists and that there's still no JSON config); account removal (an unexported account is removed together with its ingested statements and rows; refused once exported); the stricter account and ingest validation, with `money.Currencies` named in the account-validation entry (money's own changelog home, `foundations.md`, is Task 4's, so it stays untouched here). Rewrite the Accounts entry so it says `Start` is only a backfill hint that can change after an export, and only `Currency` is locked. Then **commit** `feat(ledger): rules, settings, per-row categorizing, account removal`. Then trim comments in `internal/ledger` and `internal/money` in a second commit.

---

### Task 2: Ingest: Revise after edits, deferred minors

Engine change. The files screen lets the user pick an account and set a period. It has to show the refusal and problems for the edited preview before Commit, so this pulls in followup Task 8 M4. It also covers M5 (the plural message), M3 (the changelog wording) and the "(next entry)" changelog fix.

**Files:**
- Modify: `internal/ingest/ingest.go`, `internal/ingest/ingest_test.go`
- Changelog: `docs/changelog/ingest.md`

**Interfaces:**
- Produces: `func Revise(reg *statement.Registry, led *ledger.Ledger, p Preview) Preview`. It returns a copy of `p` with each statement's `Candidates`, `Problems` and `Refused` worked out again from `p.Statements[i].St` and `AccountID`. `Refused` is `""` when `AccountID == ""` (that's the needs-account state, not a refusal). It is `"this file doesn't fit account %q"` when `AccountID` is not among the candidates, and otherwise `refusal(...)`. `AccountID`, `St` and `NeedsPeriod` are not changed. A Preview with `Duplicate`, `Unsupported` or `Err` set comes back unchanged, and a ledger error sets `Err`. Commit's own checks stay as they are.
- Message plurals: with a count of 1 the whole message is singular. `"1 new row is dated before …"` ends `… already includes it, so adding it now would count it twice.`, and `"1 row without a transaction id looks already imported …"` ends `Adding it again would count it twice.` A count above 1 keeps the plural.

- [ ] **Step 1: Write failing tests.**
  - `TestReviseAfterPickingAccount`: an ambiguous preview (two candidates, `AccountID ""`). Set `AccountID` to the account that is already exported past the fixture's dates. `Revise` sets `Refused` to the before-first-export sentence.
  - `TestReviseWrongAccount`: set `AccountID` to an account that takes another currency. `Refused` contains `doesn't fit account`.
  - `TestReviseRerunsProblems`: edit `St.Closing` in the copy, and `Revise` gives a non-empty `Problems`.
  - `TestRefusalSingular`: exactly one row is before the first export, and the message starts `1 new row is` and ends `count it twice.`.
- [ ] **Step 2: Run** `go test ./internal/ingest/`. Expected: FAIL, undefined `Revise`. Paste the output.
- [ ] **Step 3: Implement** `Revise` with the `match` and `refusal` helpers already in the file. Fix the two plurals.
- [ ] **Step 4: Run** `go test ./internal/ingest/ && go vet ./...`. Expected: PASS.
- [ ] **Step 5: Changelog** `ingest.md`. Add an entry for Revise (why Commit still re-checks). Make the "Rows older than the first export" entry standalone. Reword the overlap claim to "rows with a SourceID" (M3). Then **commit** `feat(ingest): Revise an edited preview`. Then trim comments in `internal/ingest` in a second commit.

---

### Task 3: Export: Blockers, new categories, every row, opening balance

Engine change. The wallets overview has to name each red statement by ID so the user can open and accept it. It has to use the same rule `Build` uses, not a second copy of it in appcore. The spec's "flags any name not seen before at export time" needs the file's categories that aren't in the list. The spec also makes `Start` a backfill hint and not an export cutoff, so `Build` exports every unexported row and the opening row is the balance before the first stored row.

**Files:**
- Modify: `internal/export/export.go`, `internal/export/export_test.go`
- Changelog: `docs/changelog/export.md`

**Interfaces:**
- Produces:

```go
type Blocker struct {
	StatementID int64
	Reason      string // the same sentence BlockedError carries
}
func Blockers(led *ledger.Ledger, accountID string) ([]Blocker, error) // unaccepted problems, then unaccepted chain breaks (on the later statement)
// File gains:
NewCategories []string // categories written in the file (including "Opening balance" when the row is there) not in led.Categories(); sorted, each once
```

`Build` calls `Blockers` and builds `BlockedError.Reasons` from it, so the two can't drift apart.

Row selection and opening change as follows. `Build` no longer reads `acct.Start`.

- The rows are every unexported transaction of the account, whatever its date.
- On a first export (`!HasBatch`) the opening row's amount is `O_e − Σ(stored rows dated before e.From)`, where `e` is the account's earliest statement by `From` that has a non-nil `Opening` and `O_e` is that Opening. That is the exact balance before the first stored row, even when an earlier statement prints no Opening. The row is dated the first exported row's date, and it is omitted when the amount is zero. With no statement that has an Opening, `Build` still fails with the "no opening balance" error.
- `Build`'s doc comment no longer says rows are dated on or after `acct.Start`.

- [ ] **Step 1: Write failing tests.**
  - `TestBlockersNameStatement`: a red statement gives one Blocker whose `StatementID` is that statement's ID. After `Accept`, `Blockers` is empty.
  - `TestBlockersChainBreak`: two statements that don't chain. The Blocker is on the later statement's ID.
  - `TestBuildNewCategories`: the category list is `{"Food & Drink"}` and the rows are categorized `Food & Drink` and `Salary` on a first export with an opening row. `NewCategories` is `{"Opening balance", "Salary"}`.
  - `TestBuildExportsRowsBeforeStart`: new. Account `Start` is 2024-02-01 and the January fixture is ingested. Every row is in the file, including those dated before `Start`, and `len(TxnIDs)` equals the number of stored rows.
  - `TestBuildFirstExportHasOpening`: rewrite the existing test. With `Start` 2024-01-02, all four January rows are in the file, including `TRANSFER-1`, which is dated before `Start`. The January fixture opens at 0, so there is no opening row and `f.Opening` is nil.
  - `TestBuildOpeningWithOverlap`: rewrite the existing test. `Start` is irrelevant. Change `file-a`'s opening to 5000 and its closing to 12000. The file holds all three rows once each (T1, T2, T3), the opening row is `2024/01/03,Income,Opening balance,50.00,,Opening balance` (the first exported row's date), and `f.Opening` is 5000. It must not use `file-b`'s opening of 10000. No stored row precedes the earliest statement here, so nothing is subtracted.
  - `TestBuildOpeningIsEarliestStatement`: new. Store a February statement (Opening 2000) before a January statement (Opening 500). `f.Opening` is 500, taken by `From` and not by the order they were stored.
  - `TestBuildOpeningBeforeEarliestPrinted`: new. Store a January statement with no Opening and rows totalling 3000 (30.00), then a February statement with Opening 20000. `f.Opening` is 17000, and the opening row is dated the first exported row's date. The earliest statement is not the earliest printed Opening, so the rows before it lower the opening.
  - `TestBuildNoOpeningKnown` stays as it is.
- [ ] **Step 2: Run** `go test ./internal/export/`. Expected: FAIL, undefined `Blockers`, and the `Start` and opening tests failing (rows missing, opening 7000 instead of 5000, opening not lowered by the earlier rows). Paste the output.
- [ ] **Step 3: Implement.** Turn `blockers(sts)` into `Blockers` returning `[]Blocker`. In `Build`, drop the `Start` comparison from the row filter, and make `openingBalance` return the earliest-by-`From` non-nil `Opening` less the sum of stored rows dated before that statement's `From`. Rewrite `Build`'s doc comment.
- [ ] **Step 4: Run** `go test ./internal/export/ && go vet ./...`. Expected: PASS.
- [ ] **Step 5: Changelog** `export.md`: one entry for Blockers as the single red-statement rule, and one for NewCategories (the typo guard; confirming adds the names to the list, see Task 9). Rewrite the "What Build exports" entry (every unexported row; `Start` is not a cutoff) and the "opening-balance row" entry and its Why (the earliest printed Opening less the stored rows dated before that statement, dated the first exported row's date, omitted when zero), and update their *Updated* lines. Then **commit** `feat(export): Blockers, new-category flag, every row exported`. Then trim comments in `internal/export` and `internal/export/spendee` in a second commit.

---

### Task 4: Debug log, redacted

**Files:**
- Create: `internal/debuglog/debuglog.go`, `internal/debuglog/debuglog_test.go`. Copy vid-to-gif's `internal/debuglog/debuglog.go` and replace its URL redaction.
- Changelog: `docs/changelog/foundations.md`

**Interfaces:**
- Produces: `type Log` (a nil `*Log` is valid and does nothing); `func New(dir string, enabled bool) *Log`; `func (l *Log) SetEnabled(on bool)`; `func (l *Log) Enabled() bool`; `func (l *Log) Dir() string`; `func (l *Log) Printf(format string, args ...any)`; `func Redact(s string) string`. Files are named `finex-YYYYMMDD-HHMMSS.log`, and the 4 old files plus the current one are kept. vid-to-gif's lazy `fileWriter` is kept, so nothing touches the disk until the first line while the log is enabled.
- Redaction rules:
  - The format string is code and passes through as written.
  - Arguments of type `int` and `bool` pass through, so counts and indexes stay readable.
  - Every other argument becomes `Redact(fmt.Sprint(arg))`. That includes strings, errors, `int64`, `money.Minor` and `time.Time`.
  - `Redact` replaces every double-quoted segment, with `\"` escapes allowed inside (`"(?:[^"\\]|\\.)*"`), by `"…"`.
  - After quoted segments and ISO dates `YYYY-MM-DD` are shielded, it replaces each match of `[-−$]*\d+(?:[.,]\d+)*` by `#`. Punctuation after a number stays: `92.58,` becomes `#,`. ISO dates are kept.

- [ ] **Step 1: Write failing tests.**
  - `TestRedact`, a table: `opening 47.30 + rows 45.28 = 92.58, statement says 92.58` → `opening # + rows # = #, statement says #`; `On 2021-04-12, "SHOP 0042": the balance after this row should be 12.00` → `On 2021-04-12, "…": the balance after this row should be #`; `file "Visa Statement-4321 2021-05-06.pdf": statement 2 has no account` → `file "…": statement # has no account`; `id "TRANSFER-123" is stored as -1.00 on 2024-01-02` → `id "…" is stored as # on 2024-01-02`; `card …0001` → `card …#`.
  - `TestPrintfKeepsIntsRedactsRest`: `Printf("commit %s: %d new, step %s", errors.New(`file "x.pdf" -5.00`), 3, "parse")` writes a line that contains `3 new` and does not contain `x.pdf` or `5.00`.
  - `TestDisabledWritesNothing`: with the log disabled, `Printf` leaves the folder absent. `TestNilLog`: methods on a nil `*Log` don't panic.
  - `TestPrune`: 6 old files leave 4 on disk after `New`.
- [ ] **Step 2: Run** `go test ./internal/debuglog/`. Expected: FAIL. Paste the output.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./internal/debuglog/ && go vet ./...`. Expected: PASS.
- [ ] **Step 5: Changelog** `foundations.md`: one entry for what the log never holds and the argument-type rule (why not URL rules: finex has no URLs; why it's type-based: amounts are numbers). Then **commit** `feat: redacted debug log`. Then trim comments in `internal/debuglog` in a second commit.

---

### Task 5: `internal/categorize`: rules and the match search

**Files:**
- Create: `internal/categorize/categorize.go`, `internal/categorize/categorize_test.go`
- Changelog: `docs/changelog/categorization.md`

**Interfaces:**
- Consumes: `ledger.Rule`, `ledger.MatchMode`, `Contains`, `Exact`, `AddRule`, `Rules`, `SetCategoryEach`, `Accounts`, `Txns`, `Categories` (Task 1).
- Produces:

```go
type Query struct {
	Text string
	Mode ledger.MatchMode
}
type Match struct {
	Txn              ledger.Txn
	Wallet, Currency string // from the account
}
func Search(led *ledger.Ledger, q Query) ([]Match, error) // every match in every account, newest first; blank Text or unknown Mode = error
func Queue(led *ledger.Ledger) ([]Match, error)            // rows with no category and no batch, newest first
type Change struct {
	Category string   // "" = keep each row's category; else must be in led.Categories()
	Labels   []string // added to each row's labels, trimmed, blanks dropped, each once; ',' is an error
}
type Result struct {
	Changed, Exported int // Exported: how many changed rows were already in Spendee
	RuleID            int64 // 0 unless remember
}
func Apply(led *ledger.Ledger, q Query, ids []int64, c Change, remember bool) (Result, error)
func ApplyRules(led *ledger.Ledger) (int, error) // rows changed
```

- Rules for both:
  - Every row appears, whatever its date. An account's `Start` is a backfill hint and not a cutoff, so a row dated before it is in the queue and the search like any other.
  - `Apply` refuses: an empty or repeated `ids`; any id not in `Search(led, q)` now (one stale id refuses the whole call); a `Change` with no category and no labels after cleaning; and a category not in the list. It writes all its rows with one `SetCategoryEach`. With `remember`, it saves `ledger.Rule{Mode: q.Mode, Pattern: q.Text, Category: c.Category, Labels: c.Labels}`.
  - Labels are only ever added. Neither `Apply` nor a rule removes a label, and v1 has no way to.
  - `SetCategoryEach` writes verbatim, so `Apply` and `ApplyRules` pass each row's current category when the change or rule has none, and the row's labels merged with the added ones. A labels-only `Apply` keeps every row's category.
  - `Apply` checks the rule it would save (non-blank text and a known mode, as `Search` does) before it writes any row, so a rule failure never leaves rows changed alongside an error.
  - `ApplyRules` looks at rows with no category and no batch. For each, the category comes from the first matching rule (by ID) that has one. A rule counts as having one only when its category is still in `led.Categories()`: a rule whose category has left the list adds its labels only. The labels added are the union of every matching rule's labels. A row counts only if something changed, so a labels-only rule run twice counts once.

- [ ] **Step 1: Write failing tests.** Build the ledger directly: two accounts using the Wise fixtures, then `Ingest`. A fresh ledger's category list is empty, so each `Apply` test sets the list first with `SetCategories`.
  - `TestSearchContainsAndExact`: the two accounts are the CAD fixture `statement_11111111_…` and the CAD fixture `statement_33333333_…`, set up as two accounts. `contains "sample cafe"` finds rows in both accounts (`CARD-2`, `CARD-9`), newest first. `exact "  Refund from Sample Cafe "` matches one row. `exact "Sample Cafe"` matches nothing, and that gives an empty result, not an error.
  - `TestSearchBlankText`: `""` and `"  "` error. Mode `"regex"` errors.
  - `TestSearchListsCategorized`: an already-categorized row is in the result with its Category set.
  - `TestQueueSkipsCategorizedAndExported`.
  - `TestQueueIncludesRowsBeforeStart`: an account whose `Start` is after some of its rows. Those rows are in `Queue` and in `Search`.
  - `TestApplyRejectsIDsOutsideSearch`: one id from another search makes the call error, and no row changed.
  - `TestApplyEmptySelection`: nil ids error. An empty Change errors. `"Grocieries"`, which is not in the list, errors.
  - `TestApplyAddsLabelsKeepsOthers`: a row with labels `{"Corner Roasters"}` given `{"Acme"," ","Acme"}` ends with `{"Corner Roasters","Acme"}`.
  - `TestApplyCountsExported`: after `ConfirmBatch`, applying to that row gives `Exported == 1` and changes it.
  - `TestApplyRemember`: `RuleID != 0`, and the rule reads back with the query's mode and text.
  - `TestApplyLabelsOnlyKeepsCategories`: a labels-only `Apply` over one categorized and one uncategorized row leaves the categorized row's category as it was.
  - `TestApplyRulesFirstMatchWins`: two category rules hit the same row and the older one's category is used. A second run returns 0.
  - `TestApplyRulesLabelsRuleFirst`: an older labels-only rule (`Acme`) and a newer category rule (`Salary`) both match one row. The row gets `Salary` and the label `Acme`.
  - `TestApplyRulesStaleCategory`: a rule's category is no longer in the list. The matching row gets the rule's labels and stays uncategorized.
- [ ] **Step 2: Run** `go test ./internal/categorize/`. Expected: FAIL (package has no Go files / undefined). Paste the output.
- [ ] **Step 3: Implement.** One unexported `matches(mode, pattern, description string) bool` is shared by Search and ApplyRules.
- [ ] **Step 4: Run** `go test ./internal/categorize/ && go vet ./...`. Expected: PASS.
- [ ] **Step 5: Changelog** `categorization.md` (create it): the match modes; why labels are only ever added, never replaced or removed (no data loss; removing a label is not in v1); every row is listed, including rows dated before `Start`, because `Start` is only a backfill hint; the stale-id refusal; the category comes from the first matching rule that has one, the labels from every matching rule, and a rule whose category left the list adds labels only. Then **commit** `feat: categorize rules and match search`. Then trim comments in `internal/categorize` in a second commit.

---

### Task 6: Wails shell, `internal/appcore` core, page skeleton

**Files:**
- Create: `cmd/finex/main.go`, `cmd/finex/app.go`, `cmd/finex/paths.go` (all `//go:build windows`, modelled on vid-to-gif's `cmd/vid2gif-app`)
- Create: `internal/appcore/appcore.go`, `internal/appcore/appcore_test.go`
- Create: `cmd/finex/frontend/index.html`, `app.js`, `styles.css`, `package.json` (`{"private":true,"type":"module"}`), stubs `setup.js`, `files.js`, `wallets.js`, `categorize.js`, `setup.css`, `files.css`, `wallets.css`, `categorize.css`
- Create: `docs/building.md`
- Modify: `go.mod`, `go.sum`, `.gitignore` (add `dist/`), `docs/architecture.md`
- Changelog: `docs/changelog/app.md` (create), `docs/changelog/build.md`, `docs/changelog/architecture.md`

**Interfaces:**
- Consumes: `ledger.Open`, `Setting`, `SetSetting` (Task 1); `debuglog` (Task 4); `parsers.Registry()`; `pdftext.Find`/`Extract`.
- Produces, in `appcore` (later tasks add methods to `*Core` in their own files):

```go
type Emit func(name string, data any) // must not block
type Config struct {
	DataDir string                                  // holds finex.db, backups\, logs\
	PDF     func(data []byte, mode string) (string, error) // nil = no pdftotext found
	Header  []string                                // first debug-log lines (version, Windows)
	Now     func() time.Time
}
type Core struct { Log *debuglog.Log /* unexported: mu sync.Mutex, emit, cfg, reg, led *ledger.Ledger */ }
func New(emit Emit, log *debuglog.Log, reg *statement.Registry, cfg Config) *Core
type BootState struct {
	Error     string // the ledger couldn't open; every screen is disabled
	PDFReader bool   // false: PDFs will fail; the page says how to fix it
	DebugLog  bool
	LogDir    string
}
func (c *Core) Boot() BootState // opens DataDir\finex.db once; reads setting "debug_log"; seeds nothing
func (c *Core) SetDebugLog(on bool) error // stores "on"/"" and calls Log.SetEnabled; writes Header when turned on
func (c *Core) Close() error
func sentence(err error) error // the error the page sees: first letter capitalised, ends with "."; logs through `Log.Printf` with the step name wrapped in `debuglog.Safe` and the error as its type only, never its text or a path

// shared helpers, each defined once here and used by Tasks 7 to 10
func amountText(m money.Minor, currency string) (string, error) // money.Format with the currency's decimals (money.Decimals); an unknown currency is an error
func (c *Core) appendCategories(names ...string) error          // trims, drops blanks and names already in the list, appends the rest in order, writes with SetCategories; the caller holds c.mu
```

View structs (`BootState` and every `...View`, `Choice` and `StatementDetail` after it) carry no `json` tags, so the page reads their fields by Go name, in PascalCase (`state.Error`, `view.StatementID`). Every `*-state.js` module follows this.

Every later method locks `c.mu`, and when Boot failed it returns `errors.New(BootState.Error)`.

- `internal/appcore/appcore_test.go` provides `newTestCore(t *testing.T, opts ...func(*Config)) (*Core, *recorder)`. By default the core has a temp `DataDir`, `parsers.Registry()`, a `PDF` fake that returns `internal/parsers/rbcvisa/testdata/apr.txt` for any input, and `Now` fixed at `2026-11-27T12:00:00Z`. Each `opts` function can change the `Config` before `New`, for example to swap in another `PDF` fake or set it to nil. It calls `Boot` and fails the test when `Error != ""`. The `recorder` collects emitted events, as vid-to-gif's does.
- The same file defines `addTestAccount(t *testing.T, c *Core, a ledger.Account)`, which adds the account to `c.led` and fails the test on error, and `ingestFixture(t *testing.T, c *Core, path string)`, which reads the file at `path`, builds it with `statement.NewFile`, runs `ingest.Prepare` and `ingest.Commit` on `c.led` and `c.reg`, and fails the test on error. Later tasks use these helpers and don't edit this file.
- No category list is seeded. Categories differ per person, so the list starts empty and the user builds it in the setup screen (Task 7).
- `cmd/finex/app.go`: `type App struct{ ctx context.Context; core *appcore.Core }` with `startup`, `shutdown` (which calls `core.Close`), `Boot()`, `SetDebugLog(on bool) error` and `OpenLogs()` (explorer, copied from vid-to-gif). Each bound method is a single call into `core`. `main.go` sets up `options.App{Title: "finex", Width: 1200, Height: 760, MinWidth: 900, MinHeight: 560, AssetServer: &assetserver.Options{Assets: assets}, Bind: []any{app}, Windows: &windows.Options{WebviewUserDataPath: <root>\webview}}`. `paths.go` provides `dataRoot()` (`os.UserCacheDir()` + `finex`), `exeDir()` and `windowsVersion()`. `pdftext.Find(os.Getenv, exeDir())` failing leaves `Config.PDF` nil and logs the error.
- The page: `index.html` has a nav (Setup · Files · Categorize · Wallets), one `<section id="…">` per screen, a footer with a "Debug log" checkbox and "Open log folder", and a banner area for `BootState.Error` and `!PDFReader`. `app.js` waits for `window.go`, calls `Boot`, and calls `mount(section, window.go.main.App, window.runtime.EventsOn)` on each screen module, then `show()` whenever its tab is picked. Each stub module exports `mount` and `show` doing nothing.

- [ ] **Step 1: Add Wails.** Run `go get github.com/wailsapp/wails/v2@v2.17.0`, then `go mod tidy`, then `go mod verify`. Expected: `all modules verified`.
- [ ] **Step 2: Write failing tests.**
  - `TestBootLeavesCategoriesEmpty`: a fresh core's `led.Categories()` is empty after `Boot`.
  - `TestBootReportsNewerSchema`: set `PRAGMA user_version = 99` on the db file. `Boot().Error` is non-empty, and a later method returns that error. It calls `New` and `Boot` directly, because `newTestCore` fails the test on `Error != ""`.
  - `TestDebugLogSetting`: `SetDebugLog(true)`, then a new Core on the same DataDir gives `Boot().DebugLog == true`. It calls `New` and `Boot` directly too, since it needs two cores.
  - `TestAmountText`: `-1234` in `CAD` gives `-12.34`, `-1000` in `JPY` gives `-1000`, and an unknown currency errors.
  - `TestAppendCategories`: `appendCategories(" Food ", "", "Food", "Salary")` on a list holding `Salary` leaves `{"Salary","Food"}`.
  - `TestSentence`: `sentence(errors.New("statement 1 has no account; pick one"))` gives `"Statement 1 has no account; pick one."`.
- [ ] **Step 3: Run** `go test ./internal/appcore/`. Expected: FAIL. Paste the output.
- [ ] **Step 4: Implement** appcore, then `cmd/finex` and the page skeleton. Add `dist/` to `.gitignore`.
- [ ] **Step 5: Verify.**
  - `go test ./... && go vet ./... && go vet -tags desktop,production ./cmd/finex`. Expected: PASS.
  - `go list -deps ./internal/appcore | grep -c wailsapp`. Expected: `0`.
  - Build with the command in Global Constraints. Expected: `dist/finex.exe` exists. The window itself is checked in the smoke run after the last wave.
- [ ] **Step 6: `docs/building.md`.** Copy vid-to-gif's "The app" section, adapted: the build command, `node --test "cmd/finex/frontend/*.test.js"`, and `FINEX_PDFTOTEXT` for a dev machine. Say that packaging is plan 6.
- [ ] **Step 7: Architecture docs.** In `docs/architecture.md`: put `debuglog` in layer 7 (appcore imports it), drop "(planned)" and the dashed style from `cmd/finex`, `appcore` and `categorize` and their arrows, add `settings` to the ledger line, remove the sentence saying the `rules` table isn't in a migration yet (migration 3 adds `rules` and `settings`), and change "Nothing imports `pdftext` yet" to name `appcore`. Record the same in `docs/changelog/architecture.md`.
- [ ] **Step 8: Changelog.** `app.md`: entries for the appcore boundary (the page sends IDs and edits, Go keeps previews and exports and re-checks), one mutex, the data folder, and the category list (nothing is seeded; categories differ per person, so the list starts empty and the user builds it in setup). `build.md`: Wails v2.17.0 added, built without the CLI. Then **commit** `feat: desktop shell and appcore core`. Then trim comments in `internal/appcore/appcore.go` and `cmd/finex` in a second commit.

---

### Task 7: Setup screen

**Files:**
- Create: `internal/appcore/setup.go`, `internal/appcore/setup_test.go`, `cmd/finex/setup.go`, `cmd/finex/frontend/setup-state.js`, `cmd/finex/frontend/setup-state.test.js`
- Modify (stubs from Task 6): `cmd/finex/frontend/setup.js`, `setup.css`
- Changelog: `docs/changelog/app.md`

**Interfaces:**
- Consumes: `newTestCore`, `addTestAccount`, `ingestFixture`, `sentence` (Task 6); `AddAccount`, `UpdateAccount`, `RemoveAccount`, `Accounts`, `HasBatch`, `Statements`, `Categories`, `SetCategories`, `money.Currencies` (Task 1).
- Produces:

```go
type FormatChoice struct{ ParserID, Format string }
type KindChoice struct {
	Kind    statement.Kind
	Formats []FormatChoice
}
type InstitutionChoice struct {
	Name  string
	Kinds []KindChoice
}
type SetupOptions struct {
	Institutions []InstitutionChoice // from reg.All(), in registration order; an institution or kind appears only once
	Currencies   []string
}
type AccountForm struct {
	ID          string // "" = new
	Institution string
	Kind        statement.Kind
	Formats     []string
	Currency, Wallet, Match string
	Start       string // "YYYY-MM-DD" or "": how far back the backfill guide expects statements. Not an export cutoff.
}
type AccountView struct {
	AccountForm
	Exported   bool // Currency is fixed and Remove is refused; Start can still change
	Statements int
}
func (c *Core) SetupOptions() SetupOptions
func (c *Core) Accounts() ([]AccountView, error)
func (c *Core) SaveAccount(f AccountForm) (AccountView, error) // new: ID is a slug of Wallet (lower case, runs of non-alphanumerics → "-", "-2", "-3"… when taken; an empty slug is an error)
func (c *Core) RemoveAccount(id string) error // an unexported account goes with its ingested statements and rows; an exported one is refused
func (c *Core) Categories() ([]string, error) // starts empty: nothing is seeded
func (c *Core) SaveCategories(names []string) error // the user's own list, trimmed and de-duplicated; an empty list is allowed
```

  `cmd/finex/setup.go` binds the six methods one-to-one.
- `setup-state.js` exports `kindsFor(options, institution)`, `formatsFor(options, institution, kind)`, `blankForm()`, `formFromAccount(view)`, `lockedFields(view)` (gives `["currency"]` when exported), `canRemove(view)`, `categoriesFromText(text)` (one per line, trimmed, blanks and repeats dropped), `categoriesToText(list)` and `onboardingStep(accounts, categories)` (`"accounts"` when there are no accounts, `"categories"` when there are accounts but no categories, otherwise `"done"`).
- The screen has an accounts table (wallet, institution, kind, formats, currency, match, start, Edit and Remove buttons) and a form with dependent selects: institution, then kind, then format checkboxes. Remove asks for confirmation first, and for an account that has statements it says they and their rows will be deleted. The start-date field says it only sets how far back the backfill guide looks. Errors show beside the form.
- Onboarding: the screen is two steps, Accounts and Categories, and it opens on `onboardingStep`. The categories step is where the user builds their own list (a textarea, one name per line, with a Save button). The list starts empty, and the step says so: "No categories yet. Add the ones you use. The Categorize screen only offers these." Nothing is pre-filled. The user can come back to the step at any time.

- [ ] **Step 1: Write failing Go tests.**
  - `TestSetupOptionsFromRegistry`: there is one institution entry per distinct `Institution`, and Wise's kinds include `multicurrency` with format `wise-balance-csv`.
  - `TestSaveAccountSlug`: Wallet `"RBC Visa"` gets ID `rbc-visa`. A second `"RBC  Visa!"` gets `rbc-visa-2`. Wallet `"!!!"` errors.
  - `TestSaveAccountEdit` changes Match and keeps the ID. Editing Currency on an exported account returns the ledger's sentence. Editing Start on an exported account succeeds.
  - `TestSaveAccountBadStart`: `"2021-13-01"` errors and nothing is stored.
  - `TestRemoveAccountExported`: the call errors and the account is still listed.
  - `TestRemoveAccountUnexportedDeletesRows`: with `addTestAccount` and `ingestFixture`, ingest a file for an account, remove it, and `Accounts()` is empty. Adding the account again shows zero statements.
  - `TestCategoriesStartEmpty`: on a fresh core `Categories()` is empty, not an error.
  - `TestSaveCategoriesTrimsAndDedupes`: `{" Food ", "", "Food", "Salary"}` stores `{"Food","Salary"}`. Saving `{}` clears the list.
- [ ] **Step 2: Write failing JS tests** in `setup-state.test.js`. They cover `kindsFor`/`formatsFor` on a two-institution options object, `lockedFields` for an exported view (`["currency"]`), `categoriesFromText("Food & Drink\n\n Salary \nSalary")` giving `["Food & Drink","Salary"]`, and `onboardingStep` for the three cases.
- [ ] **Step 3: Run** `go test ./internal/appcore/ -run 'Setup|SaveAccount|RemoveAccount|SaveCategories'` and `node --test cmd/finex/frontend/setup-state.test.js`. Expected: FAIL. Paste the output.
- [ ] **Step 4: Implement** Go, the bindings, `setup-state.js` and `setup.js`.
- [ ] **Step 5: Run** both commands again, then `go vet ./...`. Expected: PASS. Build the exe with the command in Global Constraints. Expected: PASS and `dist/finex.exe` builds.
- [ ] **Step 6: Changelog** `app.md`: account IDs are slugs of the wallet name and never change; the institution must match the formats (Go checks it); `Start` is a backfill hint and can change after an export, while `Currency` is locked; removing an unexported account deletes its statements and rows, and an exported account can't be removed; onboarding has a category step and the list starts empty (no default list, because categories differ per person). Then **commit** `feat: setup screen`. Then trim comments in this task's new files in a second commit.

---

### Task 8: Drop zone and files list

**Files:**
- Create: `internal/appcore/files.go`, `internal/appcore/files_test.go`, `cmd/finex/files.go`, `cmd/finex/frontend/files-state.js`, `cmd/finex/frontend/files-state.test.js`
- Modify: `cmd/finex/main.go` (`DragAndDrop: &options.DragAndDrop{EnableFileDrop: true, DisableWebViewDrop: true}`), `cmd/finex/app.go` (`startup` calls `runtime.OnFileDrop(ctx, func(_, _ int, paths []string) { a.core.AddFiles(paths) })`), and the stubs `files.js` and `files.css`
- Changelog: `docs/changelog/ingest.md`

**Interfaces:**
- Consumes: `ingest.Prepare`, `Commit`, `Revise` (Task 2); `categorize.ApplyRules` (Task 5); `ledger.Accounts`; `newTestCore`, `addTestAccount`, `ingestFixture`, `amountText` (Task 6).
- Produces:

```go
const maxExtract = 4
type Choice struct{ ID, Wallet string }
type StatementView struct {
	Index                     int
	Account                   string // identifier read from the file
	AccountID                 string
	Candidates                []Choice // built from Planned.Candidates, each ID looked up in led.Accounts()
	From, To                  string // YYYY-MM-DD or ""
	IDMethod                  string
	Rows                      int
	Opening, Closing          string // amountText, "" when not printed
	Problems                  []string
	Refused                   string
	NeedsPeriod               bool
}
type FileView struct {
	SHA, Name, Parser string // Parser: "<Institution> <Format>"
	Status            string // duplicate | unsupported | error | needs-account | needs-period | refused | red | balanced | committed
	Message           string
	Statements        []StatementView
	New, AlreadyKnown, Categorized int // set when committed
}
type StatementEdit struct {
	Index              int
	AccountID, From, To string
}
func (c *Core) AddFiles(paths []string) []FileView // emits "file:prepared" FileView as each finishes; result in drop order
func (c *Core) EditFile(sha string, edits []StatementEdit) (FileView, error)
func (c *Core) CommitFile(sha string) (FileView, error)
func (c *Core) DiscardFile(sha string) error
func (c *Core) PendingFiles() []FileView
```

- Rules:
  - The previews are stored in `c` by SHA and never come from the page.
  - `AddFiles` reads each path. A folder or unreadable file gives `error`. It builds `statement.NewFile(filepath.Base(p), data, c.cfg.PDF)` and runs `ingest.Prepare` in a pool of `maxExtract` goroutines.
  - A SHA already pending, or one repeated in the same drop, gives `duplicate` with the Message `"The same file is already in the list, as %q."`. That name is the user's own file name, shown on the page and never logged. A `committed` entry doesn't count as pending: re-dropping that file replaces the entry and `ingest.Prepare` decides, because the ledger is the authority on what was ingested. When the ledger already has the file (`Preview.Duplicate`), the status is `duplicate` and the Message is `"This file is already in the ledger, as %q."`, with the name it was ingested under.
  - The status is the first that applies, in this order: Duplicate → `duplicate`, Unsupported → `unsupported`, Err → `error`, any `AccountID == ""` → `needs-account`, any zero From/To → `needs-period`, any `Refused` → `refused`, any `Problems` → `red`, otherwise `balanced`. A file with zero statements is `balanced`, with the Message `"No transactions in this file."`.
  - `EditFile` refuses an unknown SHA, an index out of range, and a file whose status is `committed`, `duplicate`, `unsupported` or `error`. It parses dates with `time.DateOnly`, applies the edits to the stored copy and stores `ingest.Revise` of it.
  - `CommitFile` refuses unless the status is `red` or `balanced`. It calls `ingest.Commit` on the stored copy and then `categorize.ApplyRules`. It keeps the file in the list as `committed`, with the Message `"New rows: %d, already stored: %d, categorized by rules: %d."`. The categorized count is ledger-wide: `ApplyRules` also changes rows from earlier files.
  - `files.css` sets `--wails-drop-target: drop` on the drop zone element. Wails fires `OnFileDrop` only for drops on an element with that CSS property (check against the v2.17.0 docs).
  - `cmd/finex/files.go` binds the four methods. `PickFiles() []FileView` opens `runtime.OpenMultipleFilesDialog` with the filter `*.pdf;*.csv;*.qbo;*.xlsx` and passes the result to `AddFiles`.
- `files-state.js` exports `upsertFile(list, view)` (replaces by SHA, appends a new one), `canCommit(view)`, `statusText(status)`, `needsInput(view)` and `editsFromForm(view, formValues)`.
- The screen has a drop zone with "or pick files" and a list with one card per file: name, parser, status pill, Message, and per statement the account select (when there are several candidates), dates (when the period is needed), rows, opening and closing, and the problems and refusal. Commit and Discard buttons follow. The page listens to `file:prepared`.

- [ ] **Step 1: Write failing Go tests.** Write made-up PDF files to `t.TempDir()`. The `PDF` fake returns `apr.txt`, so make each file's bytes unique, for example `%PDF-fake-1`. Set up an account matching card `4321`, CAD, format `rbc-visa-pdf`, with `addTestAccount`.
  - `TestAddFilesBalanced`: one file gives status `balanced`, and the account is matched by content.
  - `TestAddFilesExtractsAtMostFour`: use 8 files and a `PDF` fake that counts active calls and blocks on a channel. Wait (2 s deadline) until 4 are active, check that a 5th doesn't start within 100 ms, then release. Assert the peak is exactly 4 and all 8 views come back.
  - `TestAddFilesSameContentTwice`: two paths with the same bytes (one renamed) give `balanced` and then `duplicate`. `PendingFiles` holds one entry for that SHA, whose status is `balanced`, so the duplicate never replaces the original.
  - `TestAddFilesRedropAfterRemoval`: commit a file, remove its account (it is unexported), add the account again and drop the same bytes. The status is `balanced`, and `PendingFiles` holds one entry for that SHA.
  - `TestAddFilesLedgerDuplicate`: commit a file, then drop the same bytes with the account still there. The status is `duplicate` and the Message contains `already in the ledger`.
  - `TestEditFileRefusesCommitted`: `EditFile` on a committed file errors, and the file's status stays `committed`.
  - `TestAddFilesWithoutPDFReader`: with `cfg.PDF` nil, a `.pdf` gives `unsupported` or `error`, and the status is never `balanced`.
  - `TestEditFileWrongAccountIsRefused`: with two candidate accounts, picking a third account ID (another currency) gives status `refused`, and `CommitFile` errors.
  - `TestCommitFileRunsRules`: add the rule `contains "<a fixture description>"` → `Food & Drink`, commit, and check that `Categorized >= 1` and the status is `committed`. Committing again errors.
  - `TestCommitNeedsAccount`: a needs-account file can't be committed.
- [ ] **Step 2: Write failing JS tests** for `upsertFile`, `canCommit` (true only for red or balanced), and `editsFromForm`.
- [ ] **Step 3: Run** `go test ./internal/appcore/ -run 'AddFiles|EditFile|Commit'` and `node --test cmd/finex/frontend/files-state.test.js`. Expected: FAIL. Paste the output.
- [ ] **Step 4: Implement.**
- [ ] **Step 5: Run** the tests again, add `-race` to the Go run, then run `go vet ./...` and `go vet -tags desktop,production ./cmd/finex`. Expected: PASS. Build the exe with the command in Global Constraints. Expected: PASS and `dist/finex.exe` builds.
- [ ] **Step 6: Changelog** `ingest.md`: previews stay in Go and the page sends edits only; at most 4 files are prepared at once; how a file's status is chosen; a re-drop of a committed file is decided by the ledger, which names the earlier ingest. Then **commit** `feat: drop zone and files list`. Then trim comments in this task's new files in a second commit.

---

### Task 9: Wallets overview: red statements, accept with note, export

**Files:**
- Create: `internal/appcore/wallets.go`, `internal/appcore/wallets_test.go`, `cmd/finex/wallets.go`, `cmd/finex/frontend/wallets-state.js`, `cmd/finex/frontend/wallets-state.test.js`
- Modify (stubs): `cmd/finex/frontend/wallets.js`, `wallets.css`
- Changelog: `docs/changelog/reconciliation.md`, `docs/changelog/export.md`

**Interfaces:**
- Consumes: `export.Blockers`, `File.NewCategories` (Task 3); `export.Build`, `export.Confirm`, `spendee.Mapping`; `ledger.Accept`; `newTestCore`, `addTestAccount`, `ingestFixture`, `amountText`, `appendCategories` (Task 6).
- Produces:

```go
type BlockerView struct {
	StatementID int64
	Reason      string
}
type WalletView struct {
	AccountID, Wallet, Institution, Currency string
	Statements                               int
	From, To                                 string // earliest From, latest To; "" when none
	Blockers                                 []BlockerView
	Unexported, Uncategorized                int    // every row not yet exported, whatever its date
	Exported                                 bool
}
type RowView struct{ Date, Description, Amount, Category string }
type StatementDetail struct {
	ID                                   int64
	From, To, Opening, Closing, RowsSum string // RowsSum: Opening + Σ rows, "" without Opening
	Problems                             []string
	AcceptNote                           string
	Rows                                 []RowView
}
type ExportView struct {
	AccountID, Wallet, Name string
	Rows            int // including the opening row
	Opening         string
	Mapping         []string // spendee.Mapping
	NewCategories   []string
	Saved           bool
}
func (c *Core) Wallets() ([]WalletView, error)
func (c *Core) StatementDetail(accountID string, id int64) (StatementDetail, error) // the id must belong to the account
func (c *Core) AcceptStatement(accountID string, id int64, note string) error       // same check, then ledger.Accept
func (c *Core) BuildExport(accountID string) (ExportView, error)                    // stores the export.File in c
func (c *Core) SaveExport(accountID string, newCategoriesOK bool, pick func(defaultName string) string) (bool, error)
func (c *Core) ConfirmExport(accountID string) error
```

- Export rules (defect checklist 3). Each step rebuilds with `export.Build` and compares against what it stored, so nothing is trusted from the page or from an earlier step:
  - `SaveExport`: if the rebuild's `CSV` or `TxnIDs` differ from the stored build, refuse with `"The ledger changed since this export was built. Build it again."`. If `NewCategories` is non-empty and `!newCategoriesOK`, refuse. If `pick` returns `""`, return `(false, nil)`. Otherwise write the CSV with `os.WriteFile` and mark the build as saved.
  - `ConfirmExport`: refuse unless the build is saved and the rebuild's CSV still equals the saved CSV. Then call `export.Confirm(led, DataDir\backups, f, Now())`, append `NewCategories` with `appendCategories`, and forget the build.
  - `BuildExport` and `StatementDetail` refuse an unknown or blank account ID.
  - `BlockedError`, `ErrUncategorized` and `ErrNothing` reach the page as their sentences.
- `cmd/finex/wallets.go` binds these. Its `SaveExport(accountID string, newCategoriesOK bool) (bool, error)` passes a `pick` that opens `runtime.SaveFileDialog` with `DefaultFilename` and a `*.csv` filter.
- `wallets-state.js` exports `blockersByStatement(w)` (one entry per `StatementID` with its reasons in order, so a statement that is both a problem and a chain break shows once, and one Accept clears both), `walletState(w)` (`"red"` when there are blockers, `"uncategorized"`, `"nothing new"` when `Unexported == 0`, otherwise `"ready"`), `canExport(w)`, `canAccept(note)` (non-blank after trimming) and `exportSteps(view)`. `exportSteps` gives the ordered list of what to do in Spendee: upload the file, pick wallet `<Wallet>`, leave "Include first row" unticked, map each column as in `Mapping`, choose "Create a new Category" when `NewCategories` is non-empty, then confirm the import here.
- The screen has one row per wallet: name, coverage, state pill, unexported and uncategorized counts, and Export. Clicking a red reason opens the statement detail: its rows next to the printed opening and closing and the row sum, the problems, and a note box with "Accept". The detail says that rows already stored under an earlier statement are shown with that one, so its row sum can differ from the printed problems. The export panel shows the file name, row count, the `exportSteps` list, the new-categories warning with an "These names are right" checkbox, "Save file…", and, once saved, "I imported it into Spendee".

- [ ] **Step 1: Write failing Go tests.** Task 8 is built in the same wave, so don't use `AddFiles`. Add accounts with `addTestAccount`, ingest the Wise fixtures with `ingestFixture`, and categorize with `c.led.SetCategory`. For a red statement, call `ingest.Prepare` yourself and edit `St.Closing` in the Preview before `ingest.Commit` (Commit re-checks, so the problem is stored).
  - `TestWalletsShowsBlocker`: a red statement's `BlockerView.StatementID` opens with `StatementDetail`. `RowsSum` differs from `Closing`.
  - `TestAcceptStatementWrongAccount`: account B with a statement ID of account A errors and nothing is accepted. A blank note errors.
  - `TestExportRoundTrip`: Build, Save (with `pick` returning a temp path), and Confirm. The file on disk equals the built CSV, one backup file exists, and `Wallets()` shows `Unexported == 0`.
  - `TestConfirmExportRefusesChangedLedger`: Build, then Save, then recategorize one row with `ledger.SetCategory`. Confirm errors and `HasBatch` is false.
  - `TestSaveExportNeedsNewCategoryOK`: both Wise fixtures open at 0, so they give no opening row. Store a handcrafted statement with a non-zero Opening through `c.led.Ingest` (as `export_test.go`'s `store` helper does), with one row in `"Severance"`, which is not in the list. Save with `false` errors. Save with `true` works. After Confirm, `Categories()` includes `"Severance"` and `"Opening balance"`.
  - `TestBuildExportUnknownAccount`: `BuildExport("")` and `BuildExport("nope")` error, and so does `StatementDetail` with an unknown account.
  - `TestSaveExportCancelled`: `pick` returns `""`, the result is `(false, nil)`, and Confirm errors because nothing was saved.
- [ ] **Step 2: Write failing JS tests** for `walletState`, `canAccept("  ")` (false), `blockersByStatement` (two blockers on one `StatementID` give one entry with both reasons), and `exportSteps` with and without new categories.
- [ ] **Step 3: Run** `go test ./internal/appcore/ -run 'Wallets|Accept|Export'` and `node --test cmd/finex/frontend/wallets-state.test.js`. Expected: FAIL. Paste the output.
- [ ] **Step 4: Implement.**
- [ ] **Step 5: Run** the tests again, then `go vet ./...` and `go vet -tags desktop,production ./cmd/finex`. Expected: PASS. Build the exe with the command in Global Constraints. Expected: PASS and `dist/finex.exe` builds.
- [ ] **Step 6: Changelog.** `reconciliation.md`: accepting a red statement from the overview (checked against the account; a note is required). `export.md`: save-then-confirm with a rebuild compared at each step; new categories need a tick and join the list on confirm. Then **commit** `feat: wallets overview and export`. Then trim comments in this task's new files in a second commit.

---

### Task 10: Categorize side panel

**Files:**
- Create: `internal/appcore/categorize.go`, `internal/appcore/categorize_test.go`, `cmd/finex/categorize.go`, `cmd/finex/frontend/categorize-state.js`, `cmd/finex/frontend/categorize-state.test.js`
- Modify (stubs): `cmd/finex/frontend/categorize.js`, `categorize.css`
- Changelog: `docs/changelog/categorization.md`

**Interfaces:**
- Consumes: `categorize.Search`, `Queue`, `Apply` (Task 5); `ledger.Rules`, `RemoveRule`, `Categories`, `SetCategories`; `newTestCore`, `addTestAccount`, `ingestFixture`, `amountText`, `appendCategories` (Task 6).
- Produces:

```go
type MatchView struct {
	ID                                       int64
	Date, Wallet, Description, Amount, Category string
	Labels                                   []string
	Exported                                 bool
}
type ApplyRequest struct {
	Text, Mode string
	IDs        []int64
	Category   string
	Labels     []string
	Remember   bool
}
type ApplyView struct {
	Changed, Exported int
	RuleSaved         bool
	Message           string
}
type RuleView struct {
	ID                      int64
	Mode, Pattern, Category string
	Labels                  []string
}
func (c *Core) Queue() ([]MatchView, error)
func (c *Core) Search(text, mode string) ([]MatchView, error)
func (c *Core) Apply(r ApplyRequest) (ApplyView, error)
func (c *Core) Rules() ([]RuleView, error)
func (c *Core) RemoveRule(id int64) error
func (c *Core) AddCategory(name string) error // refuses a blank or repeated name, then appends the trimmed name with appendCategories
```

  `Apply`'s Message is `"Rows changed: %d."`. When `Exported > 0` it adds `" %d of them are already in Spendee; change them there too."`. Tests check only the `already in Spendee` part. `cmd/finex/categorize.go` binds all six.
- `categorize-state.js` exports:
  - `initialSelection(matches)`: a Set of the IDs whose Category is `""`.
  - `visible(matches, onlyUncategorized)`.
  - `counts(matches)`, which gives `{total, uncategorized, categorized}`.
  - `toggleAll(selection, visibleMatches, on)`.
  - `selectedVisible(selection, visibleMatches)`: only ticked rows that are visible count.
  - `parseLabels(text)`: split on `,`, trim, drop blanks and repeats.
  - `applyButtonText(category, labels, n)`, e.g. `Apply "Groceries" to 16 selected`. Labels only: `Apply labels "Acme" to 3 selected`. When `n == 0` the button is disabled.
- The layout is written out below. It follows the approved mockup "side panel, v2" at `<main checkout>/.superpowers/brainstorm/6082-1795733293/content/categorize-v2.html`. That folder is gitignored, so a worktree doesn't have it: read it by its absolute path in the main checkout.
  - Left: the review queue with "N left", newest first. Picking an item fills Similar with its description and runs Search.
  - Right: a Category input with a `<datalist>` of the user's own categories (the list starts empty). Apply accepts only a name in the list. When the typed name isn't in it, an "Add to list" button appears, and that is the only way a new name gets in from here.
  - Right: a Labels input (comma-separated; these labels are added to the rows' existing ones, and the panel has no way to remove one), the Similar input, and the contains/exact select. Search runs about 200 ms after typing stops. Then an "only uncategorized" checkbox.
  - Right: the counts line with "select all", then a scrollable table of every match (tick, date, wallet, description, amount, current). Categorized rows are dimmed and unticked, and exported rows carry an "in Spendee" mark.
  - Right: "Remember as rule for future imports" and the Apply button.
  - Below: a collapsible rules list with Remove.
  - After Apply, the queue and the search refresh from Go.

- [ ] **Step 1: Write failing Go tests.** Add accounts with `addTestAccount` and ingest the Wise fixtures with `ingestFixture`, not through `AddFiles`.
  - `TestCoreSearchFormatsAmounts`: `CARD-2` reads `-12.34` and `TRANSFER-1` reads `100.00`.
  - `TestCoreApplyMessageWarnsExported`: an exported row in the selection makes the Message contain `already in Spendee`.
  - `TestCoreApplyUnknownMode`: Mode `""` errors, and so does Mode `"regex"`.
  - `TestAddCategory`: `"  Severance "` is appended as `Severance`. A repeat or a blank errors.
- [ ] **Step 2: Write failing JS tests** using the mockup's counts. Build 23 matches, 3 of them categorized. `counts` gives `{23, 20, 3}`, `initialSelection` has 20 IDs, and with `onlyUncategorized` on, `selectedVisible` is 20. Untick 4 and the button reads `Apply "Groceries" to 16 selected`. `parseLabels(" Acme, ,Maple Life,Acme")` gives `["Acme","Maple Life"]`.
- [ ] **Step 3: Run** `go test ./internal/appcore/ -run 'CoreSearch|CoreApply|AddCategory'` and `node --test cmd/finex/frontend/categorize-state.test.js`. Expected: FAIL. Paste the output.
- [ ] **Step 4: Implement.**
- [ ] **Step 5: Run** the tests again, then `go vet ./...` and `go vet -tags desktop,production ./cmd/finex`. Expected: PASS. Build the exe with the command in Global Constraints. Expected: PASS and `dist/finex.exe` builds.
- [ ] **Step 6: Changelog** `categorization.md`: what the panel sends (query, IDs and change; Go re-runs the search); the exported-row warning; "Add to list" as the only way to use a new category from the panel. Then **commit** `feat: categorize side panel`. Then trim comments in this task's new files in a second commit.

---

## After the last wave

- [ ] Run `go test -race ./... && go vet ./... && node --test "cmd/finex/frontend/*.test.js" && go mod verify` on main after the merges. Expected: all PASS.
- [ ] Do a whole-app smoke run for the user, with synthetic fixtures only. Agents can't drive the window, so this is the one place the GUI is checked. Build `dist/finex.exe` first, then work through the list:
  - Start it with `FINEX_PDFTOTEXT` unset and no `pdftotext` on PATH. Expected: four tabs and the PDF-reader banner. (Task 6)
  - Tick "Debug log", restart, and click "Open log folder". Expected: the box is still ticked, and Explorer opens `%LOCALAPPDATA%\finex\logs` holding a log that starts with the version line. (Task 6)
  - Start it against a copy of `finex.db` with `PRAGMA user_version = 99`. Expected: the error banner, and the tabs and debug-log box disabled. (Task 6)
  - Setup: add a made-up account, edit it, remove it. Expected: the table updates each time, and the categories step starts empty. (Task 7)
  - Files: drop the Wise fixtures and commit one. Expected: the card turns `committed`. Drop the same file again after removing and re-adding its account. Expected: it is accepted. (Task 8)
  - Wallets: accept a red statement with a note, then export a categorized wallet and save the file. Expected: the steps list and mapping are shown, and confirming clears the unexported count. (Task 9)
  - Categorize: categorize rows with "remember", then drop the next fixture. Expected: the rule categorized the new rows. (Task 10)
