# finex parsers Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Read the rest of the first user's v1 sources: RBC Chequing QBO, Simplii chequing and savings PDF, Simplii Visa PDF, Amex PDF, Wealthsimple Cash PDF and the Wealthsimple activities CSV, and make the engine prove what each format can prove.

**Architecture:** One package per (institution, format) under `internal/parsers/`, each meeting the existing `statement.Parser` contract, which needs no change. Three engine gaps come first: `reconcile.Check` passes `ProofFinal` without checking anything, export never compares stored rows against the latest printed balance (the only real check for overlapping QBO downloads, and applied to every account whose statements print a closing balance, Wise and RBC Visa included), and export can't open an investment wallet that prints no balance. Ingest also starts matching on the statement's kind, since Simplii chequing and savings share one parser. Parser tasks share no files: each writes its changelog entries to a staging file, and the last wave registers the parsers and merges the docs.

**Tech Stack:** Go 1.26.2, stdlib only for the parsers (`encoding/csv`, `regexp`, `strings`), xpdf `pdftotext` 4.06 in `-raw` and `-table` modes through the existing `statement.File.Text`.

**Spec:** `docs/superpowers/specs/2026-11-26-spendee-consolidator-design.md`, sections "The first user's setup", "Source formats: the v1 parser set", "Reconciliation", "Transfers" (Wealthsimple activities) and "Known unknowns". Layout and import direction: `docs/architecture.md`. Both are binding.

**Plan series:** plan 3 of 6 (`2026-11-26-finex-core.md`). EQ Bank savings and card, Tangerine and the Wise card FX columns are in a later plan.

## Global Constraints

- **Dependencies:** only the Go standard library, `golang.org/x/*`, `modernc.org/sqlite`, `github.com/wailsapp/wails/v2`, xpdf `pdftotext` 4.06 (pinned by sha256), `github.com/tc-hib/go-winres` v0.3.3 (build-time, via `go run`, not in go.mod) and `typescript` (npm, dev-only). Anything else needs the user's approval in chat first. No task in this plan touches `go.mod`.
- **No real personal or financial values** anywhere: code, tests, fixtures, docs, comments, commit messages. Fixtures are synthetic and hand-written to the layout the spec describes. Don't copy the spec's sample amounts either; use the values in this plan.
- **Defect checklist** (every task, every review):
  1. Every check can fail. A check that passes when nothing was checked is a bug.
  2. An empty ID or field matches nothing. Reject it before it reaches a query or a comparison (an empty FITID, `account_type`, Reference or account number is an error or "no SourceID", never a key).
  3. Re-check in Go any state that crosses the page boundary. The page is untrusted.
  4. Real personal or financial values appear nowhere.
- **Unknown layouts are refused.** A parser returns an error when a label it needs is missing, a row-like line has an amount it can't read, or the rows admit more than one reading. It never guesses a sign, a year or an account. Error text may quote statement lines, so tests never print it for real files.
- **Unverified details are marked.** Details the spec does not pin (label wording, row date shape) are written in this plan as *(assumed)*. The parser keeps each one in a single named regexp or constant so the final review can correct it against real files in one place.
- **PDF parsers** read text only through `f.Text("-raw")` or `f.Text("-table")` (`internal/pdftext` already passes any mode to `pdftotext`, so `-table` needs no change). `Detect` returns `None` without calling `Text` when `f.Data` doesn't start with `%PDF-`, so CSV and QBO drops don't start `pdftotext` once per PDF parser. Tests build files with `statement.NewFile(name, []byte("%PDF-1.4 synthetic"), fake)`, where `fake` returns `testdata/<stem>.txt` for `-raw` and `testdata/<stem>.table.txt` for `-table` and an error for any other mode.
- **Sign convention:** positive = into the wallet. Card rows and card balances are negated, as in `rbcvisa`.
- **Dates:** civil dates at UTC midnight. A row or period printed without a year takes the closing date's year, minus one when its month is after the closing month (copy `rbcvisa.rowDate`'s rule; don't import it).
- **Fixing a failing real sample:** the fixing agent may read that file's extracted text locally. Its values (amounts, account numbers, names, descriptions) never appear in reports, commits, fixtures, comments or notes. A fixture for the case is synthetic, rebuilt to the same layout with made-up values.
- **Private-sample test:** every parser package has `TestRealStatements` reading `FINEX_PRIVATE_SAMPLES/<package>/`, skipped when the variable is unset or the folder is empty (PDF ones also skip when `pdftext.Find(os.Getenv, "")` fails). It checks Detect, Parse, the format's proof by hand and that each file yields at least one statement. It logs file names only and reports a failure as `"<file>: parse failed"` or `"<file>: does not reconcile"`, never the error or a value. Pattern: `internal/parsers/rbcvisa/rbcvisa_test.go` `TestRealStatementsReconcileAndChain`.
- **TDD:** write the test, run it, paste the RED lines into the task report, then implement and run GREEN. Each agent runs `go test ./<its packages>/...`, `go vet` and `gofmt -l` on its packages.
- **Readable code:** a doc comment on every package and exported identifier, Effective Go names, no `util`/`common` package. Comments are short and plain. Imports point downward only (`docs/architecture.md`); a parser imports only `statement`, `money` and the stdlib (tests may also import `pdftext`).
- **Changelog:** engine tasks edit their area file directly. Parser tasks write their entries to `docs/changelog/staging/<package>.md` (and diagnosed problems to `docs/debugging/staging/<package>.md`) in the `docs/changelog/README.md` entry format; Task 9 moves them into `parsers.md` and deletes `staging/`. Entries state what is true now.
- **Git:** each task commits on its own worktree branch; the main session merges. Commit messages end with the attribution line from the session.

## Review Focus

1. **An overlapping download counts a row twice** (an RBC QBO whose FITIDs changed between downloads). Per-statement checks pass and overlapping periods skip the chain. Expected: export is blocked on the account's latest statement until the rows add up to its closing balance. Tests: `TestBlockersFinalBalanceDoubleCount`, `TestBlockersFinalBalanceAccepted` (Task 1).
2. **Simplii prints amount and balance in either order, and some rows read both ways** (opening 300.00, tokens 100.00 and 200.00). Expected: later rows and the closing balance decide; a statement that still reads two ways is a parse error. Tests: `TestParseOrderResolvedByNextRow`, `TestParseTwoReadingsIsError` (Task 4).
3. **A statement that crosses New Year** (Simplii Visa `December 6 to January 5, 2024`, an Amex PDF closing in January, Wealthsimple Cash `Dec 15 - Jan 14, 2024`). Expected: December rows land in the earlier year. Tests: `TestParseDecJan` in Tasks 5 and 7, `TestPeriodAcrossYearEnd` (Task 6).
4. **The cumulative Wealthsimple export re-dropped, holding two identical deposits on one day.** Expected: both rows are kept on first ingest, and the re-drop adds only rows not seen before. Tests: `TestRepeatedRowsGetDistinctSourceIDs`, `TestCumulativeExportKeepsSourceIDs` (Task 8).
5. **A savings statement dropped while the user has a chequing and a savings account from the same parser with no Match.** Expected: only the savings account is offered. Test: `TestMatchFiltersByKind` (Task 2).

---

## Waves

```
Wave 1 (engine, parallel):   T1 reconcile+export   T2 ingest kind match
Wave 2 (parsers, parallel):  T3 rbcqbo   T4 simplii   T5 simpliivisa   T6 wscash
Wave 3 (parsers, parallel):  T7 amexpdf   T8 wsactivities
Wave 4:                      T9 registry, cross-detect test, docs merge
Final review
```

Parsers depend only on the unchanged `statement` contract, so waves 2 and 3 don't wait on wave 1's code; the order only keeps each reviewer's diff small. Wave 1 must merge before Task 9 and the final review, since the end-to-end checks need it.

| Model | Tasks | Wave reviewer |
|---|---|---|
| Most capable (opus) | T1, T3–T8 | waves 1–3: opus (money, ledger and parsers) |
| Standard (sonnet) | T2, T9 | wave 4: sonnet |

| Shared file | Owner |
|---|---|
| `internal/parsers/parsers.go`, `internal/parsers/parsers_test.go`, `README.md`, `docs/architecture.md`, `docs/changelog/parsers.md`, `docs/debugging/parsers.md` | T9 only |
| `docs/changelog/staging/<package>.md`, `docs/debugging/staging/<package>.md` | the task that owns `<package>` |
| `docs/changelog/reconciliation.md`, `docs/changelog/export.md` | T1 |
| `docs/changelog/ingest.md` | T2 |

---

### Task 1: Final-balance proof and investment openings (engine)

Model: most capable. `reconcile.Check` returns nil for `ProofFinal`, so a QBO statement passes having checked nothing. Within one QBO the parser derives the opening from the closing, so the only meaningful check is across files: the account's stored rows must add up to the latest printed closing balance ("final balance = what RBC shows today"). That check is institution-neutral and also catches any overlap that stored a row twice, so it applies to every account whose statements print a closing balance, Wise and RBC Visa included. Separately, `export.openingBalance` errors for an account no statement of which prints an opening, which is every Wealthsimple TFSA/RRSP wallet; the spec makes those "net contributed", starting at 0.

**Files:**
- Modify: `internal/reconcile/reconcile.go`, `internal/export/export.go`
- Test: `internal/reconcile/reconcile_test.go`, `internal/export/export_test.go`
- Changelog: `docs/changelog/reconciliation.md`, `docs/changelog/export.md`

**Interfaces:**
- Produces: `reconcile.Check(st, statement.ProofFinal)` behaves as for `ProofStatement` (needs Opening and Closing; opening + rows = closing). `export.Blockers` may return one more blocker per account, on the statement with the latest `To` that prints a `Closing`. `export.Build` for an account of kind `statement.Investment` opens at 0 when no statement prints an Opening.

- [ ] **Step 1: Write the failing tests**

```go
// reconcile
func TestCheckFinalNeedsBalances(t *testing.T)  // ProofFinal, Closing nil -> one problem containing "missing its opening or closing"
func TestCheckFinalSums(t *testing.T)           // Opening 61234, rows -1234, 250000, -10000, Closing 300000 -> nil; Closing 300001 -> one problem

// export (build ledgers with led.Ingest directly, as the existing tests do)
func TestBlockersFinalBalanceMatches(t *testing.T)
	// stmt A 2024-01-01..2024-01-31 opening 0 closing 10000, row +10000 id "a1";
	// stmt B 2024-01-01..2024-02-29 opening 0 closing 15000, rows +10000 id "a1" (AlreadyKnown), +5000 id "b2" -> no blocker
func TestBlockersFinalBalanceDoubleCount(t *testing.T)
	// as above, but B's first row has id "x1" (same date, amount, description): stored rows 10000+10000+5000
	// -> exactly one blocker, StatementID = B, Reason ==
	// "the rows stored for this account add up to 250.00 by 2024-02-29, but the statement for 2024-01-01 to 2024-02-29 closes at 150.00"
func TestBlockersFinalBalanceAccepted(t *testing.T) // same as DoubleCount, then led.Accept(B, "note") -> no blockers
func TestBuildInvestmentOpensAtZero(t *testing.T)
	// Investment account, two statements with nil Opening/Closing, rows +50000, +120000, categorized
	// -> Build succeeds, f.Opening == nil, f.Anchor == earliest From, CSV has 2 rows
```

`TestBuildNoOpeningKnown` (non-investment account) must keep failing with the "no opening balance is known" error.

- [ ] **Step 2: Run them and capture RED**

Run: `go test ./internal/reconcile ./internal/export -run "Final|Investment"`
Expected: FAIL (`TestCheckFinal*` get nil; the export tests get no blocker / "no opening balance is known").

- [ ] **Step 3: Implement**
  - `reconcile.Check`: `case statement.ProofStatement, statement.ProofFinal:` → `checkStatement`. Update `Check`'s doc comment.
  - `export.Blockers`: after the chain loop, call `finalBalance(sts, all)`; it needs `led.Txns(accountID)`. Pick the statement with the greatest `To` among those with `Closing != nil` (several tied: check each). Compute `opening, _, err := openingBalance(sts, all)`; on error skip the check (Build reports that error itself). Balance = opening + Σ amounts of stored rows whose day (Posted, else Date) is on or before that `To`. On mismatch and an empty `AcceptNote`, append `Blocker{ID, reason}` with the reason format in Step 1 (`money.Format` with the account currency's decimals; take the currency from the account, so `Blockers` looks the account up with `led.Account`).
  - `export.Build`: when `acct.Kind == statement.Investment` and no statement prints an Opening, use opening 0 and the earliest statement's `From` as the anchor.

- [ ] **Step 4: Run GREEN**

Run: `go test ./internal/reconcile ./internal/export ./internal/appcore`
Expected: PASS. If an existing fixture now trips the final-balance blocker, it was internally inconsistent: fix the fixture's numbers, not the check, and list each one in the report.

- [ ] **Step 5: Changelog and commit**

Rewrite the `reconciliation.md` entry on proof levels (ProofFinal now checks), add one entry "The latest closing balance must match the stored rows" (what, why: overlapping range downloads and QBO), and one `export.md` entry on investment wallets opening at 0.

```bash
git add internal/reconcile internal/export docs/changelog/reconciliation.md docs/changelog/export.md
git commit -m "feat: final-balance check across statements; investment wallets open at 0"
```

---

### Task 2: Ingest matches on the statement's kind

Model: standard. Simplii's one parser serves chequing and savings (`Kinds: [Chequing, Savings]`), so with an empty `Match` a savings statement would be offered to the chequing account. `match` should skip accounts whose `Kind` differs from a non-empty `st.Kind`. Existing parsers set `Kind` to the only kind they declare, and `ledger.Account.validate` already requires an account's kind to be one its formats declare, so no existing match changes.

**Files:**
- Modify: `internal/ingest/ingest.go` (`match`)
- Test: `internal/ingest/ingest_test.go`
- Changelog: `docs/changelog/ingest.md`

**Interfaces:**
- Consumes: `ledger.Account.Kind`, `statement.Statement.Kind`.
- Produces: unchanged signatures; `match` also requires `st.Kind == "" || st.Kind == a.Kind`.

- [ ] **Step 1: Write the failing test**

```go
func TestMatchFiltersByKind(t *testing.T)
	// registry with a test parser {ID "test-bank", Kinds [Chequing, Savings]};
	// accounts "chq" (Chequing) and "sav" (Savings), both Formats ["test-bank"], CAD, Match "".
	// st{Kind: Savings, Currency: "CAD"} -> Candidates == ["sav"], AccountID == ""
	// st{Kind: Savings, Account: "9999", Currency: "CAD"} with sav.Match "9999" and chq.Match "9999" -> AccountID == "sav"
```

- [ ] **Step 2: Run RED** — `go test ./internal/ingest -run TestMatchFiltersByKind`; expected FAIL: candidates `[chq sav]`.
- [ ] **Step 3: Implement** the one condition in `match` and update its doc comment.
- [ ] **Step 4: Run GREEN** — `go test ./internal/ingest ./internal/appcore`; expected PASS.
- [ ] **Step 5: Changelog and commit** — rewrite the `ingest.md` entry that describes account matching to include kind.

```bash
git add internal/ingest docs/changelog/ingest.md
git commit -m "feat: ingest matches accounts on statement kind"
```

---

### Task 3: RBC Chequing QBO (`internal/parsers/rbcqbo`)

Model: most capable.

**Files:**
- Create: `internal/parsers/rbcqbo/rbcqbo.go`, `rbcqbo_test.go`, `testdata/sample.qbo`
- Changelog: `docs/changelog/staging/rbcqbo.md`

**Interfaces:**
- Produces: `func Parser() statement.Parser` with `ID "rbc-chequing-qbo"`, `Institution "RBC"`, `Format "QBO"`, `Kinds [Chequing]`, `Proof ProofFinal`.

Format facts (spec): OFX SGML; leaf tags have no closing tag (`<TRNAMT>-12.34`), aggregates do (`</STMTTRN>`). Read with a small tokenizer: split on `<`, a token `TAG>value` gives the trimmed value up to the next `<`; `</TAG>` closes an aggregate. That also reads XML-style files with closing leaf tags. Per `<STMTTRN>`: `DTPOSTED` (first 8 digits `YYYYMMDD`; the rest is time and zone, ignored), `TRNAMT` (signed; a leading `+` is allowed), `FITID`, `NAME`, optional `MEMO`. Header: `<CURDEF>`, `<ACCTID>`, `<ACCTTYPE>`, `<DTSTART>`/`<DTEND>` in `<BANKTRANLIST>`, and `<LEDGERBAL><BALAMT>`. RBC marker: `<ORG>` contains `RBC` *(assumed)*.

Rules: `Account` = `ACCTID`, `IDMethod "content"`; `Currency` = `CURDEF` (must be known to `money.Decimals`); `From`/`To` = `DTSTART`/`DTEND` dates; `Closing` = `BALAMT`; `Opening` = Closing − Σ amounts; `SourceID` = `FITID`; `Description` = `NAME`, or `NAME + " / " + MEMO` when MEMO is non-empty; rows sorted oldest first (stable). One file gives one statement even when it spans years.

- [ ] **Step 1: Write `testdata/sample.qbo`** (SGML header `OFXHEADER:100`, `<ORG>RBC`, `<ACCTID>12345-5551234`, `<ACCTTYPE>CHECKING`, `<CURDEF>CAD`, `<DTSTART>20240101`, `<DTEND>20240331120000.000[-5:EST]`, transactions listed newest first, `<LEDGERBAL><BALAMT>3000.00`):

| DTPOSTED | TRNAMT | FITID | NAME | MEMO |
|---|---|---|---|---|
| 20240315 | -100.00 | 90000000003 | Online transfer | |
| 20240201 | 2500.00 | 90000000002 | Payroll deposit | ACME |
| 20240105 | -12.34 | 90000000001 | Interac purchase - 0005 | SAMPLE BOOKSTORE |

- [ ] **Step 2: Write the failing tests**

```go
func TestParseSample(t *testing.T)
	// Detect == Content; 1 statement; Account "12345-5551234", IDMethod "content", Kind Chequing, Currency "CAD"
	// From 2024-01-01, To 2024-03-31; Closing 300000; Opening 61234
	// Txns oldest first: amounts [-1234, 250000, -10000], SourceIDs ["90000000001","90000000002","90000000003"]
	// Descriptions ["Interac purchase - 0005 / SAMPLE BOOKSTORE", "Payroll deposit / ACME", "Online transfer"]
func TestParseErrors(t *testing.T) // table: no <LEDGERBAL> | <ACCTTYPE>SAVINGS | a STMTTRN with empty FITID | DTPOSTED "2024XX01" | TRNAMT "12.345" -> each a non-nil error
func TestDetect(t *testing.T)      // sample -> Content; same text with <ORG>OTHERBANK -> None; an OFX <CCSTMTRS> card file -> None; a CSV -> None
func TestRealStatements(t *testing.T) // FINEX_PRIVATE_SAMPLES/rbcqbo/*.qbo: Detect Content, Parse ok, Opening+Σ == Closing, no FITID repeats, >=1 txn
```

- [ ] **Step 3: Run RED** — `go test ./internal/parsers/rbcqbo`; expected FAIL: `undefined: Parser`.
- [ ] **Step 4: Implement** `Parser`, `detect`, `parse` and the tokenizer in `rbcqbo.go`.
- [ ] **Step 5: Run GREEN** — `go test ./internal/parsers/rbcqbo`; expected PASS (`TestRealStatements` skips).
- [ ] **Step 6: Staging changelog and commit** — entries: QBO read with a tokenizer (no XML parser, why), FITID dedupe across overlapping downloads, derived opening and the account-level final check (Task 1) as the real proof, note = NAME / MEMO.

```bash
git add internal/parsers/rbcqbo docs/changelog/staging/rbcqbo.md
git commit -m "feat: RBC chequing QBO parser"
```

- [ ] **Step 7 (final review): verify against real files** — run `TestRealStatements` with samples; confirm the RBC marker and `DTEND`/`DTASOF` shapes, fixing the named constants if needed.

---

### Task 4: Simplii chequing and savings PDF (`internal/parsers/simplii`)

Model: most capable.

**Files:**
- Create: `internal/parsers/simplii/simplii.go`, `simplii_test.go`, `testdata/chequing.txt`, `savings.txt`, `order.txt`, `tworeadings.txt`, `gap.txt`, `pages.txt`
- Changelog: `docs/changelog/staging/simplii.md`

**Interfaces:**
- Produces: `func Parser() statement.Parser`, `ID "simplii-bank-pdf"`, `Institution "Simplii"`, `Format "PDF"`, `Kinds [Chequing, Savings]`, `Proof ProofRunning`.

Format facts (spec, `-raw`): first line `your no fee chequing account` → Chequing, `your high interest savings account` → Savings, anything else → error. `statement period: <Month D, YYYY> - <Month D, YYYY>`, `account number: <n>`. Rows start with two dates `Mon DD Mon DD` *(assumed)* (transaction, effective → `Date`, `Posted`), then a description; the row's two money tokens (`1,234.56`) come on the dated line or the lines after it, in either order. The first row is `BALANCE FORWARD <amount>` (one token: the opening). The text ends with totals and `closing balance <amount>` *(assumed label case-insensitive)*. Lines that are neither a row start nor money tokens of an open row (page headers, `Page 2 of 2`, column titles) are skipped; a dropped row can't pass, because the balances would not chain.

Reading rows (the algorithm the tests don't determine): each row has two tokens {a, b}, giving up to four readings (amount ±a with balance b, amount ±b with balance a) of which only those where `previous balance + amount == balance` survive. Walk the rows keeping every surviving path (a set of states keyed by balance, each holding its chosen amounts). A row with other than two tokens (after `BALANCE FORWARD`) is an error. At the end keep only paths whose last balance equals `closing balance`. Exactly one path → use it; zero → error "rows don't follow the balances"; more than one → error "rows read more than one way". Each Txn gets `Balance`; `Opening`/`Closing` are set.

- [ ] **Step 1: Write the fixtures** (`chequing.txt`: opening 500.00; `Jan 05 Jan 05 SAMPLE PAYROLL` then lines `1,250.00` and `1,750.00`; `Jan 10 Jan 10 SAMPLE HYDRO 80.25 1,669.75`; `closing balance 1,669.75`; account number `555123456`; period `January 1, 2024 - January 31, 2024`). `savings.txt`: opening 0.00, `TRANSFER IN 1,250.00 1,250.00`, `INTEREST 1.04 1,251.04`, closing 1,251.04. `order.txt`: opening 300.00, row 1 tokens `100.00 200.00`, row 2 `SAMPLE DEPOSIT 50.00 250.00`, closing 250.00. `tworeadings.txt`: opening 300.00, row 1 `100.00 200.00`, row 2 `50.00 150.00`, closing 150.00. `gap.txt`: opening 100.00, row `SAMPLE 10.00 500.00`, closing 500.00. `pages.txt`: `chequing.txt` with a page break (`Page 1 of 2`, the period line and column titles repeated) between its two rows.

- [ ] **Step 2: Write the failing tests**

```go
func TestParseChequing(t *testing.T)
	// Detect Content; Account "555123456", IDMethod "content", Kind Chequing, Currency "CAD", From 2024-01-01, To 2024-01-31
	// Opening 50000, Closing 166975; amounts [125000, -8025]; balances [175000, 166975]
	// Txns[1].Date 2024-01-10, Descriptions ["SAMPLE PAYROLL", "SAMPLE HYDRO"]
func TestParseSavings(t *testing.T)         // Kind Savings; amounts [125000, 104]; Opening 0, Closing 125104
func TestParseOrderResolvedByNextRow(t *testing.T) // order.txt: amounts [-10000, 5000], balances [20000, 25000]
func TestParseTwoReadingsIsError(t *testing.T)     // tworeadings.txt -> error containing "more than one way"
func TestParseBalanceGapIsError(t *testing.T)      // gap.txt -> error containing "don't follow"
func TestParseIgnoresPageHeaders(t *testing.T)     // pages.txt gives the same Txns as chequing.txt
func TestParseUnknownFirstLine(t *testing.T)       // first line "your other account" -> error
func TestDetect(t *testing.T) // chequing/savings -> Content; Simplii Visa-like text -> None; Data without %PDF- -> None and fake never called
func TestRealStatements(t *testing.T) // FINEX_PRIVATE_SAMPLES/simplii/*.pdf: Content, parse ok, every row balance chains from Opening, last == Closing
```

- [ ] **Step 3: Run RED** — `go test ./internal/parsers/simplii`; expected FAIL: `undefined: Parser`.
- [ ] **Step 4: Implement** in `simplii.go`.
- [ ] **Step 5: Run GREEN** — `go test ./internal/parsers/simplii`; expected PASS.
- [ ] **Step 6: Staging changelog and commit** — entries: one parser two kinds (kind from the first line, ingest matches on kind), direction from the running balance with the path search and why token order is ignored, no SourceID (keyed by position), page headers skipped safely.

```bash
git add internal/parsers/simplii docs/changelog/staging/simplii.md
git commit -m "feat: Simplii chequing and savings PDF parser"
```

- [ ] **Step 7 (final review): verify against real files**, including a multi-page month if one exists (spec "Known unknowns"); correct the row-date and `closing balance` patterns if needed.

---

### Task 5: Simplii Visa PDF (`internal/parsers/simpliivisa`)

Model: most capable.

**Files:**
- Create: `internal/parsers/simpliivisa/simpliivisa.go`, `simpliivisa_test.go`, `testdata/visa.txt`, `decjan.txt`
- Changelog: `docs/changelog/staging/simpliivisa.md`

**Interfaces:**
- Produces: `func Parser() statement.Parser`, `ID "simplii-visa-pdf"`, `Institution "Simplii"`, `Format "PDF"`, `Kinds [Credit]`, `Proof ProofStatement`.

Format facts (spec, `-raw`): card `4500 XXXX XXXX <last4>`; period `<Month> D to <Month> D, YYYY`; `Previous balance $x`; closing `New balance $x` *(assumed)*; sections `Your payments` and `Your new charges and credits`, both printing **positive** amounts. Rows: `Mon DD Mon DD <description> <amount>` *(assumed)*. A charge may start with a marker glyph (a token with no letter or digit): drop it. The spend-category text is left in the description.

Rules: a row's sign comes from the section it is in: payments → `+`, charges → `−`; balances negated. A row before any section header is an error. In either section, an amount that is not a plain `\d[\d,]*\.\d\d` (a `-`, a `CR`, parentheses) is an error naming the line and saying credits in this section have not been seen: the spec has no sample, so the parser refuses rather than picks a sign. No SourceID.

- [ ] **Step 1: Write the fixtures.** `visa.txt`: card `4500 XXXX XXXX 9876`, `January 6 to February 5, 2024`, `Previous balance $250.00`, `Your payments` / `Jan 15 Jan 15 PAYMENT THANK YOU 250.00`, `Your new charges and credits` / `Jan 20 Jan 21 ◆ SAMPLE GROCERY 45.10` / `Jan 28 Jan 29 SAMPLE TRANSIT 3.35`, `New balance $48.45`. `decjan.txt`: `December 6 to January 5, 2024` with one `Dec 20 Dec 21` charge and one `Jan 02 Jan 03` charge.

- [ ] **Step 2: Write the failing tests**

```go
func TestParseVisa(t *testing.T)
	// Detect Content; Account "9876", IDMethod "content", Kind Credit, Currency "CAD"
	// From 2024-01-06, To 2024-02-05; Opening -25000, Closing -4845
	// amounts [25000, -4510, -335]; Descriptions ["PAYMENT THANK YOU", "SAMPLE GROCERY", "SAMPLE TRANSIT"]; Txns[1].Posted 2024-01-21
func TestParseDecJan(t *testing.T)            // From 2023-12-06; Dec row dated 2023-12-20, Jan row 2024-01-02
func TestChargesCreditFailsLoudly(t *testing.T) // charges row amount "-12.00", then "12.00 CR" -> each an error containing "credit"
func TestParseErrors(t *testing.T)            // no Previous balance | no New balance | no period | a row before any section -> errors
func TestDetect(t *testing.T)                 // visa.txt Content; Simplii chequing text None; non-%PDF- data None without calling Text
func TestRealStatements(t *testing.T)         // FINEX_PRIVATE_SAMPLES/simpliivisa/*.pdf: Content, parse ok, Opening+Σ == Closing
```

- [ ] **Step 3: Run RED** — `go test ./internal/parsers/simpliivisa`; expected FAIL: `undefined: Parser`.
- [ ] **Step 4: Implement** in `simpliivisa.go`.
- [ ] **Step 5: Run GREEN** — expected PASS.
- [ ] **Step 6: Staging changelog and commit** — entries: section decides sign, credits in charges refused (and the debugging note naming what to do when a real credit appears), marker glyph dropped.

```bash
git add internal/parsers/simpliivisa docs/changelog/staging/simpliivisa.md
git commit -m "feat: Simplii Visa PDF parser"
```

- [ ] **Step 7 (final review): verify against real files**; if a real statement holds a credit, record its printed form in `docs/debugging/parsers.md` and ask the user before accepting that form.

---

### Task 6: Wealthsimple Cash PDF (`internal/parsers/wscash`)

Model: most capable.

**Files:**
- Create: `internal/parsers/wscash/wscash.go`, `wscash_test.go`, `testdata/jan.txt`, `decjan.txt`
- Changelog: `docs/changelog/staging/wscash.md`

**Interfaces:**
- Produces: `func Parser() statement.Parser`, `ID "wealthsimple-cash-pdf"`, `Institution "Wealthsimple"`, `Format "PDF"`, `Kinds [Chequing]`, `Proof ProofRunning`.

Format facts (spec, `-raw`): title `Wealthsimple Cash monthly statement`; period `Mon D - Mon D, YYYY`; opening and closing lines `<MON D> BALANCE $x` (first is opening, last is closing). Rows: `YYYY-MM-DD <description> [-]$amount $balance`; a description may wrap onto following lines, and then the amount and balance come on a line of their own. Text holds non-ASCII glyphs, U+FFFD among them. File name `Chequing-monthly-statement-<accountId>CAD-YYYY-MM-v_<n>.pdf` (regexp `^Chequing-monthly-statement-([A-Za-z0-9]+)CAD-(\d{4})-(\d{2})-v_\d+\.pdf$`).

Rules: `Account` from the file name, `IDMethod "filename"`; no name match → `Account ""`, `IDMethod ""`. Currency `CAD`. Each Txn has `Balance`. Wrapped lines are joined with one space. U+FFFD is removed from descriptions and runs of spaces collapsed. A row start with no amount/balance before the next row start or a BALANCE line is an error. No SourceID.

- [ ] **Step 1: Write the fixtures.** `jan.txt`: title, `Jan 1 - Jan 31, 2024`, `JAN 1 BALANCE $100.00`, `2024-01-03 Interac e-Transfer� from SAMPLE PERSON $50.00 $150.00`, `2024-01-10 Sample transfer to` / `account 66 (executed at 2024-01-10)` / `-$20.00 $130.00`, `JAN 31 BALANCE $130.00`. `decjan.txt`: `Dec 15 - Jan 14, 2024` with one row `2023-12-20 ...`.

- [ ] **Step 2: Write the failing tests**

```go
func TestParseJan(t *testing.T)
	// file name "Chequing-monthly-statement-WK0000TEST1CAD-2024-01-v_0.pdf"
	// Detect Content; Account "WK0000TEST1", IDMethod "filename", Kind Chequing, Currency "CAD", From 2024-01-01, To 2024-01-31
	// Opening 10000, Closing 13000; amounts [5000, -2000]; balances [15000, 13000]
	// Descriptions ["Interac e-Transfer from SAMPLE PERSON", "Sample transfer to account 66 (executed at 2024-01-10)"]
func TestPeriodAcrossYearEnd(t *testing.T)   // decjan.txt: From 2023-12-15, To 2024-01-14
func TestNoFilenameLeavesAccountEmpty(t *testing.T) // name "statement.pdf": Account "", IDMethod "", Detect still Content
func TestParseErrors(t *testing.T)           // no BALANCE lines | a row never given an amount | no period -> errors
func TestDetect(t *testing.T)                // Content on title; Name on file name with unrelated text; non-%PDF- data None
func TestRealStatements(t *testing.T)        // FINEX_PRIVATE_SAMPLES/wscash/*.pdf: Content, rows chain from Opening, last == Closing
```

- [ ] **Step 3: Run RED** — `go test ./internal/parsers/wscash`; expected FAIL: `undefined: Parser`.
- [ ] **Step 4: Implement** in `wscash.go`. Regexps match runes, never ASCII-only classes in descriptions.
- [ ] **Step 5: Run GREEN** — expected PASS.
- [ ] **Step 6: Staging changelog and commit** — entries: account from the file name only, wrapped descriptions, U+FFFD removal and why (rules and the Spendee note see clean text).

```bash
git add internal/parsers/wscash docs/changelog/staging/wscash.md
git commit -m "feat: Wealthsimple Cash PDF parser"
```

- [ ] **Step 7 (final review): verify against real files.**

---

### Task 7: Amex PDF (`internal/parsers/amexpdf`)

Model: most capable.

**Files:**
- Create: `internal/parsers/amexpdf/amexpdf.go`, `amexpdf_test.go`, `testdata/may.table.txt`, `jun.table.txt`, `decjan.table.txt`
- Changelog: `docs/changelog/staging/amexpdf.md`

**Interfaces:**
- Produces: `func Parser() statement.Parser`, `ID "amex-pdf"`, `Institution "Amex"`, `Format "PDF"`, `Kinds [Credit]`, `Proof ProofStatement`.

Format facts (spec): use `-table`; each row is `Mon D  Mon D  <description>  <amount>` on one line (fields separated by two or more spaces; transaction date, posted date). Previous balance, new balance and the period are in the header *(assumed labels: `Previous Balance $x`, `New Balance $x`, `<Mon D, YYYY> to <Mon D, YYYY>`)*. Payments print negative *(assumed)*. File name is the closing date (`2023-05-13.pdf`), too generic to claim the file by name.

Rules: negate rows and balances. Year from the closing date's year by the shared rule. `Account` = digits after the masked account number *(assumed pattern, one regexp)*, `IDMethod "content"`; none found → `""`. Lines that aren't rows are skipped (a missed row fails the statement proof). A line that matches the row's dates but not a readable amount is an error. No SourceID: the PDF prints no reference, so the ledger keys rows by (statement, position), as for Simplii. A foreign-detail line right after a row *(assumed shape `<amount> <CUR> @ <rate>`)* fills `ForeignAmount`, `ForeignCurrency` and `Rate`; without one they stay empty. Detect: Content when the `-table` text has `American Express` and both balance labels; never Name. Every Amex statement is read from this PDF, so statements chain month to month from the oldest (Apr 14 – May 13, 2023, opening $0.00).

- [ ] **Step 1: Write the fixtures.** `may.table.txt`: `American Express Cobalt Card`, a masked account line ending `99999`, `Apr 14, 2023 to May 13, 2023`, `Previous Balance $0.00`, `New Balance $61.28`, rows `Apr 20  Apr 21  SAMPLE COFFEE  4.50`, `Apr 25  Apr 26  SAMPLE US STORE  156.78` followed by `115.00 USD @ 1.3633`, `May 01  May 01  PAYMENT RECEIVED - THANK YOU  -100.00`, and a page footer between rows. `jun.table.txt`: `May 14, 2023 to Jun 13, 2023`, `Previous Balance $61.28`, one payment `-61.28` and one charge `10.00`, `New Balance $10.00`. `decjan.table.txt`: `Dec 14, 2023 to Jan 13, 2024` with one `Dec 20` and one `Jan 05` row.
- [ ] **Step 2: Write the failing tests**

```go
func TestParseMay(t *testing.T)
	// Detect Content; Account "99999"; From 2023-04-14, To 2023-05-13; Opening 0, Closing -6128
	// amounts [-450, -15678, 10000]; Txns[0].Posted 2023-04-21; Descriptions trimmed; all SourceIDs ""
	// Txns[1]: ForeignAmount 11500, ForeignCurrency "USD", Rate "1.3633"; Txns[0] has no foreign fields
func TestMayChainsToJun(t *testing.T) // may Closing == jun Opening (-6128); jun Opening + Σ == Closing (-1000)
func TestParseDecJan(t *testing.T)   // Dec row 2023-12-20, Jan row 2024-01-05
func TestParseErrors(t *testing.T)   // no Previous Balance | no New Balance | no period | dated row with amount "4,50" -> errors
func TestDetect(t *testing.T)        // Content; RBC Visa-like text None; non-%PDF- data None; Text called with "-table" only
func TestRealStatements(t *testing.T) // FINEX_PRIVATE_SAMPLES/amexpdf/*.pdf: Content, Opening+Σ == Closing, chain in From order
```

- [ ] **Step 3: Run RED** — `go test ./internal/parsers/amexpdf`; expected FAIL: `undefined: Parser`.
- [ ] **Step 4: Implement** in `amexpdf.go`.
- [ ] **Step 5: Run GREEN** — expected PASS.
- [ ] **Step 6: Staging changelog and commit** — entries: `-table` mode and why (`-raw` splits descriptions from amounts), signs, no SourceID (keyed by position; statements don't overlap), foreign line read only when printed.

```bash
git add internal/parsers/amexpdf docs/changelog/staging/amexpdf.md
git commit -m "feat: Amex PDF parser"
```

- [ ] **Step 7 (final review): verify against real files** (the oldest statement opens at $0.00) and correct the assumed labels.

---

### Task 8: Wealthsimple activities CSV (`internal/parsers/wsactivities`)

Model: most capable.

**Files:**
- Create: `internal/parsers/wsactivities/wsactivities.go`, `wsactivities_test.go`, `testdata/activities-export-2025-03-01.csv`, `testdata/activities-export-2025-04-01.csv`
- Changelog: `docs/changelog/staging/wsactivities.md`

**Interfaces:**
- Produces: `func Parser() statement.Parser`, `ID "wealthsimple-activities-csv"`, `Institution "Wealthsimple"`, `Format "CSV"`, `Kinds [Investment]`, `Proof ProofNone`.

Format facts (spec): one file for all accounts; columns `effective_date, account_type, activity_type, activity_sub_type, description, currency, net_cash_amount, …`, found by header name (accept a UTF-8 BOM). Keep only `activity_type = MoneyMovement`. The export is cumulative and has no ids. File name `activities-export-YYYY-MM-DD.csv`.

Rules: one statement per (`account_type`, `currency`), sorted by account then currency; `Account` = `account_type`, `IDMethod "content"`, `Kind Investment`, `From`/`To` = first and last kept row date, Opening/Closing nil. `Amount` = `net_cash_amount` as signed *(assumed: positive = into the account)*. An empty `account_type` or unknown currency on a kept row is an error. A file with no MoneyMovement rows gives no statements and no error. `SourceID` = `account|date|amountMinor|description#n`, where n counts identical tuples within the file from 1, so `ledger.Ingest` stores a re-dropped row once (AlreadyKnown); if the real export has a time column it joins the tuple. Detect: Content when the header has `account_type`, `activity_type` and `net_cash_amount`; Name on the file name.

- [ ] **Step 1: Write the fixtures.** March file rows (oldest first): `2025-01-15,TFSA,MoneyMovement,EFT,Deposit from SAMPLE BANK,CAD,500.00`; `2025-01-20,TFSA,Trade,BUY,SAMPLE FUND,CAD,-480.00`; `2025-02-01,RRSP,MoneyMovement,TRANSFER,Institutional transfer from SAMPLE PLAN,CAD,1200.00`; `2025-02-10,TFSA,Dividend,,SAMPLE FUND,CAD,1.23`; two identical `2025-02-15,TFSA,MoneyMovement,EFT,Deposit from SAMPLE BANK,CAD,500.00`. April file: the same rows plus `2025-03-10,TFSA,MoneyMovement,WITHDRAWAL,Withdrawal to SAMPLE BANK,CAD,-200.00`.
- [ ] **Step 2: Write the failing tests**

```go
func TestParseMarch(t *testing.T)
	// Detect Content; 2 statements: [0] Account "RRSP" amounts [120000]; [1] Account "TFSA" amounts [50000, 50000, 50000]
	// Kind Investment, Currency "CAD", IDMethod "content", Opening/Closing nil; TFSA From 2025-01-15 To 2025-02-15
func TestRepeatedRowsGetDistinctSourceIDs(t *testing.T)
	// TFSA SourceIDs ["TFSA|2025-01-15|50000|Deposit from SAMPLE BANK#1", "TFSA|2025-02-15|50000|Deposit from SAMPLE BANK#1",
	//                 "TFSA|2025-02-15|50000|Deposit from SAMPLE BANK#2"]
func TestCumulativeExportKeepsSourceIDs(t *testing.T) // every March SourceID appears in April; April adds exactly one new one
func TestNoMoneyMovementGivesNoStatements(t *testing.T) // only Trade rows -> nil, nil
func TestParseErrors(t *testing.T) // kept row with empty account_type | currency "XXX" | missing net_cash_amount column -> errors
func TestDetect(t *testing.T)      // Content; Wise balance CSV None; renamed file still Content
func TestRealStatements(t *testing.T) // FINEX_PRIVATE_SAMPLES/wsactivities/*.csv: Content, parse ok, >=1 statement, SourceIDs unique per account
```

- [ ] **Step 3: Run RED** — `go test ./internal/parsers/wsactivities`; expected FAIL: `undefined: Parser`.
- [ ] **Step 4: Implement** in `wsactivities.go`.
- [ ] **Step 5: Run GREEN** — expected PASS.
- [ ] **Step 6: Staging changelog and commit** — entries: MoneyMovement only, routed by `account_type` (one statement per wallet, ingest matches each), synthesized SourceID and the `#n` counter (why: cumulative re-drops and two identical same-day rows), no proof (net contributed; export opens at 0, Task 1).

```bash
git add internal/parsers/wsactivities docs/changelog/staging/wsactivities.md
git commit -m "feat: Wealthsimple activities CSV parser"
```

- [ ] **Step 7 (final review): verify against real files**: column names, whether a time column exists, the sign of withdrawals, and whether an account id column should replace `account_type`.

---

### Task 9: Register the parsers, cross-detect test, docs

Model: standard.

**Files:**
- Modify: `internal/parsers/parsers.go`, `README.md` ("Testing against your own statements" folder list), `docs/architecture.md` (layer 6 boxes and arrows), `docs/changelog/parsers.md`, `docs/debugging/parsers.md`
- Create: `internal/parsers/parsers_test.go`
- Delete: `docs/changelog/staging/`, `docs/debugging/staging/`

**Interfaces:**
- Consumes: each package's `Parser()`.
- Produces: `parsers.Registry()` holding, in order: `rbcvisa`, `rbcqbo`, `wise`, `simplii`, `simpliivisa`, `amexpdf`, `wscash`, `wsactivities`. Its doc comment lists each.

- [ ] **Step 1: Write the failing test**

```go
func TestEachFixtureHasOneParser(t *testing.T)
	// walks internal/parsers/*/testdata; for each file builds a statement.File:
	//   *.txt / *.table.txt -> Data "%PDF-1.4 synthetic", fake Text serving <stem>.txt for -raw and <stem>.table.txt for -table
	//   other files -> their bytes, nil extractor
	// Registry().Detect must return a parser whose package is the fixture's directory
	// (directory -> parser ID map in the test), except files listed as rejects (wise/testdata/transaction-history.csv)
	// which must give *statement.UnsupportedError; fixtures that test a refusal by Detect (none today) are listed explicitly.
	// Fails when a directory under internal/parsers has testdata but no entry in the map.
func TestRegistryIDsUnique(t *testing.T) // Registry() builds without panic and has 8 parsers
```

- [ ] **Step 2: Run RED** — `go test ./internal/parsers`; expected FAIL (new packages unregistered).
- [ ] **Step 3: Register** the parsers in `parsers.go`; fix any fixture two parsers both claim by tightening that parser's `Detect` and say so in the report (wave review checks it).
- [ ] **Step 4: Docs** — README folder list gains `rbcqbo\ (*.qbo)`, `simplii\`, `simpliivisa\`, `amexpdf\ (*.pdf)`, `wscash\ (*.pdf)`, `wsactivities\ (*.csv)`; architecture diagram gains the six packages; staging entries are moved into `parsers.md` / `debugging/parsers.md` unchanged except headings, and `staging/` is deleted.
- [ ] **Step 5: Run GREEN** — `go test ./...` and `npm test` in `cmd/finex/frontend`; expected PASS.
- [ ] **Step 6: Commit**

```bash
git add -A internal/parsers README.md docs
git commit -m "feat: register plan 3 parsers; docs"
```

---

### Final review

- [ ] Run `code-review` (high) and `ponytail:ponytail-review` once over the whole branch.
- [ ] With `FINEX_PRIVATE_SAMPLES` and `FINEX_PDFTOTEXT` set: `go test ./internal/parsers/... -run TestReal -v`. Every package reports its file count and no failures. Fix each failure in its package (one-line fixes get no re-review), correcting the *(assumed)* constants, and record each layout difference found in `docs/debugging/parsers.md` without values.
- [ ] Drop one real file of each format into the app and confirm it lands on the right account.
