# finex transfers Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Pair transfers between the user's own wallets: Wise conversions by shared id, everything else by equal amount within 5 days. Ask about every ambiguous pair and remember the answer as a pair rule. Let the user send a row with no counterpart to a mirrored (no-statement) wallet, which generates the counterpart there. Both sides of every transfer carry the category Transfer, and every wallet still matches its institution, whatever order the banks' files are imported in. A Settings tab holds the debug log and a Start over that backs the ledger up and empties it.

**Architecture:** One migration adds three tables (`pairs`, `pair_rules`, `mirror_refusals`) and changes no existing table, so a ledger that already holds exported rows keeps them byte for byte. `ledger` owns every write and re-checks each pair's money invariants (opposite signs, equal amounts unless paired by id, different accounts, one pair per row). The new `internal/pairing` package decides which rows pair and builds the questions for the page. A mirrored wallet is just another pairing target: its rows are generated counterparts, stored as ordinary `txns` under a generated statement, so categorize, the wallets screen and export handle them with no special path. Export needs no transfer logic beyond one note rule: a paired row is already an Expense on one wallet and an Income on the other, both in Transfer. Pairing always runs over every open row in the ledger, so importing years of bank A before bank B gives the same pairs as the reverse, and a counterpart that arrives after its row was sent to a mirrored wallet becomes a question.

**Tech Stack:** Go 1.26.2, stdlib only, `modernc.org/sqlite` (already in go.mod), TypeScript page (`tsc`, `node --test`).

**Spec:** `docs/superpowers/specs/2026-11-26-spendee-consolidator-design.md`, sections "Transfers", "Export" (Transfers in Spendee, Dates), "Setup screen", "Ledger", "Other screens" (Transfers to confirm), "Left to the builder" (pairing window). Layout and import direction: `docs/architecture.md`. Both are binding.

**Plan series:** plan 4 of 6 (`2026-11-26-finex-core.md`): "Transfers: Wise conversion pairing by `BALANCE-` id, amount/opposite-sign pairing within 5 days on either date, transfers-to-confirm list, mirror rules for no-statement wallets." Plan 2 also left mirrored accounts to this plan. Scope against the series and the spec:

- **Mirrored wallets are fed through pairing, not mirror rules** (the user, 2026-11-29). The user sends a row to a mirrored wallet on the Transfers screen, and the choice becomes a pair rule. The spec's mirrored-wallet paragraph says the same.
- **Added:** pair rules. The user's rule is "finex never guesses an ambiguous pair; it asks and remembers the answer as a rule".
- **Added:** marking an account as mirrored in Setup (deferred here by plan 2).
- **Shape differs, meaning kept:** the spec's Ledger section puts a "transfer pair id" on each transaction. This plan stores pairs in their own table, so no existing table is altered.
- **Not here:** EQ-to-EQ transfers and EQ card loads/unloads. EQ parsers are a later plan; once their rows are stored, the generic pairing covers them, except a card load posted in a later month, which falls outside the 5-day window and will need a pair rule then.
- **Not here:** "If a contribution came from an untracked source, it goes in via manual entry" is plan 5's manual entry; plan 5 must allow it for mirrored wallets as well as investment wallets.
- **Nothing to build:** Wise fee rows (`FEE-BALANCE-…`) and Wise top-ups to the MYR e-wallets (TNG eWallet, Grab) are plain expenses through the user's category rules. Pairing must leave them alone; tests pin that.
- **Stale line, not plan 4:** `PRODUCT.md` lists "Amex Cobalt (xlsx)"; Amex is PDF only. Task 10 fixes the line.

## Global Constraints

- **Dependencies:** only the Go standard library, `golang.org/x/*`, `modernc.org/sqlite`, `github.com/wailsapp/wails/v2`, xpdf `pdftotext` 4.06 (pinned by sha256), `github.com/tc-hib/go-winres` v0.3.3 (build-time, via `go run`, not in go.mod) and `typescript` (npm, dev-only). Anything else needs the user's approval in chat first. No task in this plan touches `go.mod` or `package.json`.
- **No real personal or financial values** anywhere: code, tests, fixtures, docs, comments, commit messages, mockups. Use this plan's synthetic values (`SAMPLE …` descriptions, round amounts). Private-sample tests print file names only and report a failure without the error text or any value. Agents may read the real samples in `FINEX_PRIVATE_SAMPLES` locally without printing any value.
- **Defect checklist** (every task, every review):
  1. Real personal or financial values appear nowhere.
  2. Every check can fail. A check that passes when nothing was checked is a bug (a pair with zero amounts, an empty candidate list treated as "unique", a rule with a blank pattern).
  3. An empty ID or field matches nothing. A blank pattern, a zero txn ID, an empty account ID and an empty source id are refused before they reach a query or a comparison; `BareSourceID("")` is `""` and never pairs.
  4. Re-check in Go any state that crosses the page boundary. The page sends IDs and a pattern only; Go recomputes the candidates and the offer list and refuses anything not among them.
- **The pairing window:** 5 days, inclusive. Two rows are within it when the smallest distance between {Date, Posted} of one and {Date, Posted} of the other (Posted only when set) is at most 5 calendar days (spec: "Transfer pairing compares against both dates of a transaction").
- **Wording never decides a transfer.** A statement may say only that funds were withdrawn, and each card issuer words a payment its own way. Pairing never reads a description to decide whether a row is a transfer. Candidates come only from an equal amount with the opposite sign, in two different accounts, within the window. A source id shared by both sides (`BareSourceID`, as Wise prints) is the one exception; id pairing reads any parser's id and names no institution. A pair rule uses the description only to remember which destination the user chose for rows like it.
- **Auto-pairing** applies only unambiguous matches, and only to rows that are uncategorized or already `Transfer`. Every automatic pair can be unpaired on the Transfers screen.
- **The transfer category** is the fixed name `Transfer` (`ledger.TransferCategory`), "one name in the app is enough" (spec, import test). Pairing sets it only on a side that is unexported and uncategorized, never overwrites a category, and adds `Transfer` to the category list in the same SQL transaction the first time a pair is made.
- **No hand-pairing** of two arbitrary rows: the user pairs only from a question's candidates or by sending a row to a mirrored wallet.
- **Mirror offers:** the Transfers screen offers a mirrored wallet for any row the user picks that is in a tracked (non-mirrored) account, unpaired, uncategorized or categorized Transfer, and unexported, when a mirrored wallet with the row's currency exists. No heuristic decides what "looks like a transfer"; the user's pick does.
- **Import order doesn't matter.** Pairing runs over every open row in the ledger, never only the new file's rows. A pair is never decided from what happens to be stored first: an auto-mirror yields to a tracked candidate, and a late counterpart of a mirrored row is asked about. Export warns, without blocking, about rows that could still be transfers to a wallet not yet imported.
- **Exported rows** are never changed by pairing or unpairing (category, labels, batch). A pair needs at least one unexported side, and a generated mirrored row that has been exported can't be unpaired.
- **The Spendee note** of a paired row is its bank description, as for any row. Only a paired row with an empty description gets `Transfer to <other wallet>` (out side) or `Transfer from <other wallet>` (in side).
- **Sign convention:** positive = into the wallet. The out side of a pair is the negative row.
- **Schema:** numbered migrations, append-only; a shipped migration is never edited. Migration 5 is the only schema change in this plan and creates tables only.
- **UI** follows `DESIGN.md` ("Double Rule"): a fixable error is a toast with Go's raw text, first line only, never reworded; no control is disabled without a visible reason; status is never shown by colour alone (the tag's words name it); text from Go goes in via `textContent` only. The tabs run Setup → Files → Transfers → Categorize → Wallets → Settings. The Transfers screen follows the mockup the user picked (option D, see Task 2).
- **TDD:** write the test, run it, paste the RED lines into the task report, then implement and run GREEN. Each agent runs `go test`, `go vet` and `gofmt -l` on its own packages (`npm test` for page tasks).
- **Readable code:** a doc comment on every package and exported identifier, Effective Go names, no `util`/`common` package, short plain comments. Imports point downward only (`docs/architecture.md`): `pairing` imports `ledger`, `money`, `statement` and the stdlib, never `categorize`, `export` or `ingest`.
- **Changelog:** each task writes the entries for its area (`docs/changelog/README.md` format, standalone, present tense). Where two parallel tasks would share a file, the second writes `docs/changelog/staging/<task>.md` and Task 10 merges it.
- **Git:** each task commits on its own worktree branch; the main session merges. Commit messages end with the session's attribution line.

## Review Focus

1. **An existing `finex.db` with exported batches, opened by this build.** Expected: migration 5 runs once, `user_version` becomes 5, and every row's category, labels and `batch_id` are unchanged. Tests: `TestMigrateV4LedgerWithExports` (Task 1), and `TestRealLedgerCopyMigrates` on a copy of the user's ledger at the final review.
2. **Two equal amounts in the window** (two $500.00 transfers out the same week, one deposit in). Expected: nothing is auto-paired; one question lists both candidates; once answered, the rest auto-pairs. Tests: `TestAutoAmbiguousAsks`, `TestQuestionsOnePerGroup`, `TestConfirmThenAutoPairsRest` (Task 3).
3. **A coincidental opposite amount on a row the user categorized otherwise** (a Wise top-up to an e-wallet categorized "E-wallet", a refund). Expected: never a candidate, never auto-mirrored. Tests: `TestAutoSkipsCategorized`, `TestAutoMirrorSkipsCategorized` (Task 3).
4. **A request the page sends that isn't valid now** (a stale pair, same account, different amounts, already paired, refused, both exported; a mirror to a wallet in another currency or to a tracked wallet; a row already paired). Expected: refused, nothing written. Tests: `TestConfirmRefusesNonCandidate`, `TestMirrorToRefuses` (Task 3), `TestAddPairsRefuses`, `TestAddMirrorRowsRefuses` (Task 1).
5. **A card payment worded differently by each issuer** ("PAYMENT THANK YOU", "PAYMENT RECEIVED", "Paiement reçu"), or a debit that says only "WITHDRAWAL". Expected: it still pairs on amount, sign, accounts and window alone. Tests: `TestCardPaymentPairsWhateverTheWording`, `TestBareWithdrawalPairs` (Task 3).
6. **Years of bank A imported before bank B, or the reverse.** Expected: the same pairs either way. A row already sent to a mirrored wallet whose real counterpart arrives later is asked about, never left as a silent double. Tests: `TestImportOrderDoesNotMatter`, `TestMirrorOtherSideAsks`, `TestAutoMirrorYieldsToTrackedCandidate` (Task 3), `TestMaybeTransfers` (Task 4).
7. **Unpair, then commit another file.** Expected: the refused pair or mirror is not made again, the generated row is gone, and the source row is back in the review queue; a mirrored pair whose generated row is exported is refused with a clear error. Tests: `TestUnpairStaysUnpaired`, `TestUnpairMirrorStaysUnpaired` (Task 3), `TestUnpairMirror` (Task 1).

---

## Waves

```
Wave 1 (done):      T1 ledger: migration 5, pairs, pair rules, mirrored accounts    T2 mockups (the user picked option D)
Wave 2 (parallel):  T3 pairing: id, amount, mirror, questions, offers, order safeguards    T4 export: mirrored wallets, note, maybe-transfers count
Wave 3 (parallel):  T5 appcore transfers API and bindings                          T8 appcore Start over
Wave 4 (parallel):  T6 Transfers screen    T7 Setup: mark an account mirrored    T9 Settings tab and tab wiring
Wave 5:             T10 docs merge
Final review
```

Task 1 is merged on `feat/transfers`. Task 2 is done; its pick is recorded under Task 2.

| Model | Tasks | Wave reviewer |
|---|---|---|
| Most capable (opus) | T1, T2, T3, T4 | none: every wave reviewer is sonnet; opus reviews once, at the final whole-branch review, with the collected findings |
| Standard (sonnet) | T5, T6, T7, T8, T9 | waves 2, 3 and 4: sonnet |
| Cheap (haiku) | T10 | wave 5: none; the final review reads it |

| Shared file | Owner |
|---|---|
| `internal/ledger/*` (Task 1, merged), `internal/categorize/categorize.go`, `docs/changelog/ledger.md`, `docs/changelog/categorization.md` | T1 |
| `internal/pairing/*`, `internal/ledger/mirror.go` and `mirror_test.go` (`ReplaceMirror` only), `docs/changelog/transfers.md` | T3 |
| `internal/export/*`, `docs/changelog/export.md` | T4 |
| `internal/appcore/transfers.go`, `transfers_test.go`, `files.go`, `categorize.go`, `wallets.go`, `tsmodels_test.go`, `cmd/finex/transfers.go`, `cmd/finex/frontend/src/models.d.ts`, `api.d.ts` (transfers methods), `docs/changelog/app.md` (wave 3) | T5 |
| `internal/appcore/settings.go`, `settings_test.go`, `cmd/finex/settings.go`, `docs/changelog/staging/start-over.md` | T8 |
| `transfers.ts`, `transfers-state.ts`, `transfers-state.test.ts`, `transfers.css`, `docs/superpowers/mockups/transfers-option-d.html`, `docs/changelog/app.md` (wave 4) | T6 |
| `setup.ts`, `setup-state.ts`, `setup-state.test.ts`, `setup.css`, `docs/changelog/staging/setup-mirrored.md` | T7 |
| `index.html`, `app.ts`, `settings.ts`, `settings-state.ts`, `settings-state.test.ts`, `settings.css`, `styles.css` (footer rules), `api.d.ts` (`BackupDir` and `StartOver` lines), `docs/changelog/staging/settings.md` | T9 |
| `DESIGN.md`, `PRODUCT.md`, `README.md`, `docs/architecture.md`, `docs/changelog/staging/` (merge and delete) | T10 |

No two tasks in one wave share a file:
- In wave 3, T8 adds only new files and touches no Core field T5 changes. T8's test helpers are prefixed `startOver`, so they don't collide with T5's in package `appcore`.
- In wave 4, T9 owns `index.html` and `app.ts`. It wires the Transfers and Settings tabs, and adds the Transfers tab last, after rebasing on the merged T6.
- T6 owns `app.md`. T7 and T9 write staging files. T6's DESIGN.md text goes into its report, and T10 writes it.

---

### Task 1: Ledger: migration 5, pairs, pair rules, mirrored accounts and generated rows

Status: merged on `feat/transfers`.

Model: most capable. This is the money path's storage: every pair and every generated mirrored row is written here, in one SQL transaction per call, and the ledger re-checks each pair's invariants whatever the caller decided.

**Files:**
- Modify: `internal/ledger/ledger.go` (migration 5), `internal/ledger/accounts.go` (mirrored validation, `RemoveAccount`), `internal/ledger/rules.go` (`MatchMode.Matches`), `internal/categorize/categorize.go` (`matches` calls `MatchMode.Matches`)
- Create: `internal/ledger/pairs.go`, `internal/ledger/pairs_test.go`, `internal/ledger/mirror.go`, `internal/ledger/mirror_test.go`
- Test: `internal/ledger/ledger_test.go`, `internal/ledger/accounts_test.go`
- Changelog: `docs/changelog/ledger.md`, `docs/changelog/categorization.md` (one line: matching lives in `ledger.MatchMode.Matches`)

**Interfaces:**
- Produces:

```go
const TransferCategory = "Transfer"

// Direction suffixes a parser adds ("/in", "/out") are not part of the shared id.
func BareSourceID(id string) string // "BALANCE-4/out" -> "BALANCE-4"; "TRANSFER-1" -> "TRANSFER-1"; "" -> ""; "/in" -> ""

func (m MatchMode) Matches(pattern, description string) bool // today's categorize.matches rules, moved

type PairHow string
const (ByID PairHow = "id"; ByAmount PairHow = "amount"; ByUser PairHow = "user"; ByMirror PairHow = "mirror")

type NewPair struct{ OutID, InID int64; How PairHow } // How is ByID, ByAmount or ByUser
type Pair struct {
	ID, OutID, InID int64
	How             PairHow
	Refused         bool // the user unpaired it; never made again
}
type PairRule struct {
	ID             int64
	AccountID      string    // the row's account
	Mode           MatchMode // contains | exact
	Pattern        string    // on that row's description; trimmed, never empty
	OtherAccountID string    // the other wallet of the transfer, tracked or mirrored
}
type MirrorRefusal struct {
	TxnID     int64  // the tracked row
	AccountID string // the mirrored wallet it must not be sent to again
}

func (l *Ledger) AddPairs(ps []NewPair, rule *PairRule, at time.Time) error
func (l *Ledger) Pairs() ([]Pair, error)                 // every pair, paired and refused, by ID
func (l *Ledger) PairPartners(accountID string) (map[int64]string, error) // the account's paired txn IDs -> the other side's account ID
func (l *Ledger) Unpair(id int64) error
func (l *Ledger) PairRules() ([]PairRule, error)
func (l *Ledger) RemovePairRule(id int64) error
func (l *Ledger) AddMirrorRows(accountID string, sourceIDs []int64, rule *PairRule, at time.Time) (int, error)
func (l *Ledger) MirrorRefusals() ([]MirrorRefusal, error)
```

**Migration 5 (schema change).** Creates tables only; no existing table or row is touched, so a `finex.db` holding exported rows migrates safely.

```sql
CREATE TABLE pairs (
	id      INTEGER PRIMARY KEY,
	out_id  INTEGER NOT NULL REFERENCES txns(id),
	in_id   INTEGER NOT NULL REFERENCES txns(id),
	how     TEXT NOT NULL CHECK (how IN ('id', 'amount', 'user', 'mirror')),
	refused INTEGER NOT NULL DEFAULT 0 CHECK (refused IN (0, 1)),
	made_at TEXT NOT NULL, -- RFC 3339, UTC
	CHECK (out_id <> in_id),
	UNIQUE (out_id, in_id)
);
CREATE UNIQUE INDEX pair_out ON pairs(out_id) WHERE refused = 0;
CREATE UNIQUE INDEX pair_in  ON pairs(in_id)  WHERE refused = 0;
CREATE TABLE pair_rules (
	id               INTEGER PRIMARY KEY,
	account_id       TEXT NOT NULL REFERENCES accounts(id),
	mode             TEXT NOT NULL CHECK (mode IN ('contains', 'exact')),
	pattern          TEXT NOT NULL CHECK (pattern <> ''),
	other_account_id TEXT NOT NULL REFERENCES accounts(id),
	CHECK (account_id <> other_account_id)
);
CREATE TABLE mirror_refusals (
	txn_id     INTEGER NOT NULL REFERENCES txns(id),
	account_id TEXT NOT NULL REFERENCES accounts(id),
	PRIMARY KEY (txn_id, account_id)
);
```

A mirrored pair's generated row is deleted when it is unpaired, so its refusal can't live in `pairs` (which references both rows); `mirror_refusals` keeps it.

Rules the methods enforce (each refusal writes nothing):
- `AddPairs`: non-empty list; each ID non-zero and an existing txn; `How` is ByID, ByAmount or ByUser (ByMirror only through `AddMirrorRows`); out amount < 0 < in amount; different accounts, neither mirrored; ByAmount/ByUser need the same account currency and `in == -out`; ByID needs `BareSourceID` of both equal and non-empty; neither row already in an unrefused pair; the (out, in) pair not refused; not both exported; no row listed twice in the call. Then it sets `category = TransferCategory` on each side with `category = ''` and `batch_id IS NULL`, appends `Transfer` to `categories` when missing, and stores `rule` when non-nil (checked by `checkRule`).
- `checkRule` (shared): pattern trimmed and non-blank, valid mode, both accounts exist and differ, `AccountID` is the source row's account, the pattern matches that row's description under its mode, `OtherAccountID` is the other side's account.
- `AddMirrorRows`: account exists and is `Mirrored`; each source ID non-zero, listed once, an existing txn of a tracked account with the same currency, unexported, uncategorized or `Transfer`, in no unrefused pair, and not refused for this account in `mirror_refusals`. A non-nil `rule` needs exactly one source, and is checked by `checkRule` with `OtherAccountID` = the mirrored account. In one SQL transaction: one `files` row (`sha` = `"mirror:"` + hex SHA-256 of the account ID and the sorted source IDs, `name` `"Mirrored rows"`, `parser_id` `"mirror"`), one `statements` row (`id_method` `manual`, `from`/`to` = the earliest and latest source Date, no opening or closing, no problems), one `txns` row per source (amount = −source amount, same Date, Posted and description, `source_id` `"mirror/<sourceID>"`, category `Transfer`), one `ByMirror` pair per source (out = the negative side), `Transfer` on each uncategorized source side, `Transfer` in the category list, and `rule`. It returns the rows added.
- `Unpair`: unknown id, an already-refused pair and a pair whose both sides are exported are refused. For `ByMirror`: when the generated row is exported, refused with `"the mirrored row in wallet %q is already in Spendee, so this transfer can't be unpaired"`; otherwise it deletes the pair and the generated row (and its statement and file once they hold no rows), adds a `mirror_refusals` row (source, mirrored account), and resets `Transfer` to `''` on the source when unexported. For the other kinds it sets `refused = 1` and resets `Transfer` to `''` on each unexported side.
- Mirrored accounts: `Kind == statement.Mirrored` needs `Institution` non-blank, `Formats` empty and `Match` empty, and skips the registry checks; other kinds validate as today. `Kind` can't change to or from `Mirrored` once the account has rows.
- `RemoveAccount`, in the same transaction as today's deletes:
  - Refused when one of the account's rows is mirror-paired with a generated row that is exported (`"its rows are mirrored into wallet %q, which is already in Spendee"`).
  - Otherwise it deletes the generated rows mirror-paired with its rows, the pair rules naming it on either side, its `mirror_refusals` rows (both columns), and every pair touching its rows.
  - On the other side of each deleted pair, it resets `Transfer` to `''` when that side is unexported.

- [ ] **Step 1: Write the failing tests**

```go
// ledger_test.go
func TestMigrateV4LedgerWithExports(t *testing.T)
	// build a file at user_version 4 by running migrations[:4] by hand; store an account, a statement,
	// two txns (one categorized "Rent" in a confirmed batch, one uncategorized); Open it
	// -> user_version 5; both txns read back equal (Category, Labels, BatchID); Pairs() empty
func TestRealLedgerCopyMigrates(t *testing.T)
	// FINEX_PRIVATE_SAMPLES/ledger/finex.db copied to t.TempDir(); skip when absent
	// -> Open succeeds, user_version 5, count of txns with batch_id set unchanged; logs nothing but pass/fail

// pairs_test.go (accounts chq CAD chequing, visa CAD credit, wise-cad CAD and wise-usd USD multicurrency)
func TestBareSourceID(t *testing.T) // the four cases in the Interfaces block
func TestAddPairsSetsTransfer(t *testing.T)
	// chq -35000 uncategorized, visa +35000 uncategorized; AddPairs ByAmount
	// -> both Category "Transfer"; Categories() ends with "Transfer"; Pairs() has 1 with How "amount"
func TestAddPairsKeepsCategoryAndExported(t *testing.T)
	// chq row categorized "Card payment"; visa row exported with "Transfer" -> neither row changes
func TestAddPairsByID(t *testing.T)
	// wise-cad -10000 "BALANCE-4/out", wise-usd +7350 "BALANCE-4/in" -> ByID accepted; ByAmount refused
func TestAddPairsRefuses(t *testing.T) // table; each: error, Pairs() empty, categories unchanged
	// same account | both positive | -35000 vs +35001 ByAmount | CAD vs USD ByAmount | ByID with "" ids |
	// ByID "BALANCE-4/out" vs "BALANCE-5/in" | out already paired | refused pair | both exported |
	// zero ID | unknown ID | How ByMirror | a mirrored account's row | empty list | one row in two pairs of the call
func TestAddPairsRule(t *testing.T)
	// rule {AccountID "chq", Contains, "  PAYMENT SAMPLE VISA ", OtherAccountID "visa"} stored trimmed;
	// a pattern that doesn't match the chq row, or an OtherAccountID that isn't the other side -> error, no pair stored
func TestPairPartners(t *testing.T) // after TestAddPairsSetsTransfer: PairPartners("chq") == {chqRow: "visa"}; refused pairs left out
func TestUnpairResetsCategory(t *testing.T)
	// after TestAddPairsSetsTransfer: Unpair -> both Category "", Pairs()[0].Refused; AddPairs same pair again -> error
func TestUnpairRefuses(t *testing.T) // unknown id | already refused | both sides exported

// mirror_test.go (chq CAD chequing; gic CAD mirrored, Institution "Sample Bank", no Formats)
func TestMirroredAccountValidation(t *testing.T)
	// Mirrored with Formats ["x"] | with Match "1234" | blank Institution -> errors; valid one stored;
	// chq with rows changed to Mirrored -> error
func TestAddMirrorRows(t *testing.T)
	// chq 2024-06-03 -50000 "SAMPLE GIC PURCHASE"; AddMirrorRows("gic", [id], &PairRule{chq, Contains, "SAMPLE GIC", gic})
	// -> 1; gic row +50000 on 2024-06-03, description "SAMPLE GIC PURCHASE", Category "Transfer", SourceID "mirror/<id>";
	// one gic statement From = To = 2024-06-03, Opening and Closing nil; one ByMirror pair (out = chq row);
	// chq row Category "Transfer"; PairRules() holds the rule
func TestAddMirrorRowsWithdrawal(t *testing.T) // chq +51000 "SAMPLE GIC REDEMPTION" -> gic -51000; the pair's out is the gic row
func TestAddMirrorRowsRefuses(t *testing.T) // table; each: error, nothing written
	// zero id | repeated id | source in a pair | source exported | source categorized "Rent" | USD source |
	// target not mirrored | source in a mirrored account | refused in mirror_refusals | rule with two sources | rule pattern not matching
func TestUnpairMirror(t *testing.T)
	// after TestAddMirrorRows: Unpair -> gic has no rows, statements or "mirror:" file; chq row Category "";
	// MirrorRefusals() == [{chqRow, "gic"}]; AddMirrorRows("gic", [chqRow], nil) -> error
	// with the gic row exported instead: Unpair -> error containing "already in Spendee"; nothing changes
func TestRemoveAccountWithPairs(t *testing.T)
	// remove visa (unexported) paired with chq -> chq Category back to ""; Pairs() empty
	// remove chq with a row mirrored into gic, gic unexported -> gic row, pair rules and refusals gone
	// remove chq whose mirrored gic row is exported -> error naming wallet; remove gic (unexported) -> chq rows Category ""
```

- [ ] **Step 2: Run them and capture RED**

Run: `go test ./internal/ledger -run "Migrate|Pair|Mirror|BareSource|RemoveAccountWithPairs"`
Expected: FAIL (`undefined: BareSourceID`, `undefined: NewPair`, …).

- [ ] **Step 3: Implement**:
  - Migration 5 goes in `ledger.go`.
  - `pairs.go` holds `TransferCategory`, `BareSourceID`, `checkRule`, the pairs and the pair rules.
  - `mirror.go` holds `AddMirrorRows` and `MirrorRefusals`.
  - `MatchMode.Matches` goes in `rules.go`, and `categorize.matches` becomes a call to it.
  - Mirrored validation and the `RemoveAccount` steps go in `accounts.go`.

  Validate in Go before the SQL; the table constraints are a second line of defence.

- [ ] **Step 4: Run GREEN**

Run: `go test ./internal/ledger ./internal/categorize ./internal/export ./internal/appcore`
Expected: PASS.

- [ ] **Step 5: Changelog and commit.**
  - `ledger.md`: rewrite the migrations entry's list (migration 5 creates `pairs`, `pair_rules` and `mirror_refusals`). Rewrite the account-removal entry.
  - `ledger.md`, new entries:
    - "Pairs and their invariants"
    - "Unpairing is remembered", covering both refusal tables and why there are two
    - "Mirrored accounts and generated rows". Why a generated statement: every reader of `txns` handles the rows unchanged, and `statement_id` stays NOT NULL with no table rebuild.
  - `categorization.md`: the match rules live in `ledger.MatchMode.Matches`.

```bash
git add internal/ledger internal/categorize/categorize.go docs/changelog/ledger.md docs/changelog/categorization.md
git commit -m "feat(ledger): pairs, pair rules, mirrored accounts (migration 5)"
```

---

### Task 2: Mockups of the Transfers screen

Status: done. The user picked option D, side by side: `C:\Users\kaede\.claude-personal\jobs\e5d4d935\tmp\p4\mockups\option-d.html`. Task 6 copies it into the repo as `docs/superpowers/mockups/transfers-option-d.html` (its values are synthetic) and builds to it; Task 6 describes its structure.

---

### Task 3: Pairing: id pairs, amount pairs, mirrored wallets, questions, offers, import-order safeguards

Model: most capable.

**Files:**
- Create: `internal/pairing/pairing.go`, `internal/pairing/pairing_test.go`
- Modify: `internal/ledger/mirror.go`, `internal/ledger/mirror_test.go` (add `ReplaceMirror` only)
- Changelog: `docs/changelog/transfers.md` (new; listed in `docs/changelog/README.md`)

**Interfaces:**
- Consumes: Task 1's `ledger` API.
- Adds to `ledger`:

```go
// ReplaceMirror undoes the ByMirror pair mirrorPairID and stores p in its place, in one SQL transaction:
// the generated row is deleted (with its statement and file once empty), a mirror_refusals row is added,
// then p is checked and stored as AddPairs would (How ByUser). One side of p must be that pair's source row.
// Refused, writing nothing, when the pair isn't an unrefused ByMirror pair or its generated row is exported.
func (l *Ledger) ReplaceMirror(mirrorPairID int64, p NewPair, rule *PairRule, at time.Time) error
```
- Produces:

```go
// Package pairing decides which stored rows are the two sides of one transfer.
const Window = 5 // days, inclusive, on Date and Posted

type Side struct {
	Txn              ledger.Txn
	Wallet, Currency string
}
type Candidate struct {
	Side
	MirrorPairID int64  // non-zero: this row was sent to a mirrored wallet; pairing with it undoes that
	MirrorWallet string // that mirrored wallet's name
}
type Question struct {
	Row        Side
	Candidates []Candidate // newest first
	SendTo     string      // a mirrored account ID a pair rule names for Row, offered as one more choice; "" when none
}
type Offer struct {
	Row     Side
	Wallets []ledger.Account // mirrored wallets in the row's currency, by wallet name
}
type Pairing struct {
	ID      int64
	How     ledger.PairHow
	Out, In Side
}
type Result struct{ ByID, ByAmount, Mirrored int }
type Remember struct {
	TxnID   int64  // OutID or InID: the rule is on that row's account
	Pattern string // contains, on that row's description
}

func Auto(led *ledger.Ledger, now time.Time) (Result, error)
func Questions(led *ledger.Ledger) ([]Question, error) // newest Row first
func Offers(led *ledger.Ledger) ([]Offer, error)       // newest Row first; empty when there is no mirrored wallet
func Confirm(led *ledger.Ledger, outID, inID int64, remember *Remember, now time.Time) error
func MirrorTo(led *ledger.Ledger, txnID int64, accountID, pattern string, now time.Time) error
func Pending(led *ledger.Ledger) ([]Pairing, error)    // unrefused pairs with an unexported side, newest first
```

Decisions:
- **Whole ledger, every run:** `Auto`, `Questions` and `Offers` read every open row in the ledger, never only the last file's, so the order files are committed in never changes the outcome.
- **Open rows:** rows of tracked accounts in no unrefused pair. A pair needs at least one unexported side.
- **Id pairs** (`Auto`, first): open rows in different accounts with equal non-empty `BareSourceID`, one negative and one positive, not refused, both uncategorized or `Transfer`, at least one unexported. Exactly one row on each side per bare id, else skipped (and not asked). Id pairing reads any parser's source id and names no institution. `FEE-BALANCE-4` never meets `BALANCE-4`.
- **Amount candidates:** open rows (out, in) with these conditions:
  - out < 0 and in == −out
  - different accounts with the same currency
  - both uncategorized or `Transfer`
  - within `Window`, and not refused
  - the edge survives the pair-rule filter (below) from both ends

  Index open rows by (currency, magnitude) so a large ledger isn't compared all against all.
- **Pair-rule filter:**
  - A row that matches a pair rule on its own account (`Mode.Matches`) keeps only candidates in that rule's `OtherAccountID`. When several rules match, it keeps the union of their other accounts.
  - A row with exactly one candidate "ruled" to it keeps only that candidate. "Ruled" means the candidate matches a rule whose `OtherAccountID` is this row's account.
- **Auto mirror** (`Auto`, after id pairs, before amount pairs): an open, unexported, uncategorized-or-`Transfer` row qualifies only when all of these hold:
  - The rules it matches name exactly one other account, and that account is mirrored.
  - The row isn't refused for that account.
  - It has no amount candidate in a tracked wallet. Count those candidates as if the mirror-destination rule didn't exist. A row that does have one becomes a question with `SendTo` set to that mirrored account, so a rule never claims a row whose real counterpart is stored.

  Rows that qualify are sent with `AddMirrorRows`, one call per mirrored account and no rule.
- **Auto amount pairs:** an edge whose out has exactly one candidate and whose in has exactly one candidate, stored `ByAmount`.
- **The other side of a mirrored row:** a source row S in an unrefused `ByMirror` pair whose generated row is unexported is a candidate (`MirrorPairID`, `MirrorWallet` set) for an open row R when R would be S's amount candidate if S were open. Such a candidate is never auto-paired; its row is always asked about, even when it is the only candidate.
- **Questions:** asked for these rows:
  - each out row with two or more candidates
  - each in row with two or more candidates, when every one of those candidates has exactly one
  - each row with a mirror-source candidate
  - each row with `SendTo` set (above)

  So a 2-out/2-in group gives two questions, 1 out/2 in gives one, and 2 out/1 in gives one.
- **Offers:** every open, unexported, uncategorized row of a tracked account that is not the Row of a question, for which a mirrored wallet in its currency exists that it isn't refused for. No heuristic narrows the list.
- **Confirm:** zero IDs are refused. It recomputes the candidates and refuses an edge not among them (`"these two rows aren't a transfer candidate any more; reload"`). It stores the edge `ByUser` with the rule from `remember` (`OtherAccountID` = the other side's account) in one `AddPairs` call, or in one `ReplaceMirror` call when one side is a mirror-source candidate. Then it runs `Auto`. Choosing `SendTo` goes through `MirrorTo`.
- **MirrorTo:** the row must be in `Offers` now with `accountID` among its wallets, or be a question's Row with `SendTo == accountID`; a blank pattern is refused (`"the pattern to remember is empty"`). It calls `AddMirrorRows(accountID, [txnID], &PairRule{row's account, Contains, pattern, accountID}, now)`, then runs `Auto`.

- [ ] **Step 1: Write the failing tests.** Use accounts chq, visa, wise-cad, wise-usd and tfsa (CAD investment), plus gic (CAD mirrored).

```go
func TestAutoByID(t *testing.T)
	// wise-cad 2024-01-10 -10000 "BALANCE-4/out" "Converted 100.00 CAD to 73.50 USD"; wise-usd 2024-01-10 +7350 "BALANCE-4/in";
	// wise-cad -60 "FEE-BALANCE-4/out" -> Result{ByID: 1}; both conversion rows "Transfer"; fee row uncategorized, unpaired
func TestAutoByAmount(t *testing.T)
	// chq 2024-03-04 -35000 "PAYMENT SAMPLE VISA"; visa date 2024-03-06 posted 2024-03-07 +35000 "PAYMENT THANK YOU" -> ByAmount 1
func TestCardPaymentPairsWhateverTheWording(t *testing.T)
	// table over visa descriptions "PAYMENT THANK YOU", "PAYMENT RECEIVED", "Paiement reçu":
	// chq 2024-03-04 -50000 "ONLINE BANKING PAYMENT", visa 2024-03-06 +50000 <wording> -> ByAmount 1 each time
func TestBareWithdrawalPairs(t *testing.T)
	// chq 2024-02-01 -20000 "WITHDRAWAL", wise-cad 2024-02-02 +20000 "Received money" -> ByAmount 1
func TestDescriptionSayingTransferIsNotEnough(t *testing.T)
	// chq 2024-02-10 -7500 "TRANSFER", no +7500 anywhere -> Result{}; row unpaired, uncategorized; Questions empty
func TestWindowInclusive(t *testing.T)
	// chq -4200 2024-05-01; visa +4200 2024-05-06 -> paired; with 2024-05-07 -> not paired, no question
func TestWindowUsesPostedDate(t *testing.T) // visa date 2024-05-08 posted 2024-05-06, chq 2024-05-01 -> paired
func TestAutoSkipsCategorized(t *testing.T)
	// wise-cad -8000 "SAMPLE EWALLET TOPUP" categorized "E-wallet"; chq +8000 2 days later -> nothing paired, no question
func TestAutoSkipsOtherCurrencyAndSameAccount(t *testing.T) // wise-usd -2000 vs chq +2000; chq -1500 vs chq +1500 -> nothing
func TestAutoAmbiguousAsks(t *testing.T)
	// chq 2024-04-01 -50000 "Transfer to SAMPLE INVEST", chq 2024-04-02 -50000 "Online transfer", tfsa 2024-04-03 +50000 "Deposit from SAMPLE BANK"
	// -> Result{}; Questions: one, Row = tfsa row, Candidates = both chq rows (newest first)
func TestQuestionsOnePerGroup(t *testing.T) // 2 outs x 2 ins, all within window -> exactly 2 questions, Rows are the outs
func TestConfirmThenAutoPairsRest(t *testing.T)
	// the 2x2 group: Confirm(out1, in2, nil) -> out2/in1 auto-paired; Questions empty; Pending has 2 (ByUser, ByAmount)
func TestConfirmRemembersRule(t *testing.T)
	// TestAutoAmbiguousAsks; Confirm(chq "Transfer to SAMPLE INVEST", tfsa, &Remember{chqRow, "SAMPLE INVEST"})
	// -> PairRules has {chq, contains, "SAMPLE INVEST", tfsa}; next month's same three rows: the SAMPLE INVEST row
	// auto-pairs with the deposit; the "Online transfer" row stays unpaired with no question
func TestConfirmRefusesNonCandidate(t *testing.T) // table; each: error, Pairs() unchanged
	// zero id | same account | amounts differ | 6 days apart | already paired | refused | both exported | in categorized "Rent"
func TestUnpairStaysUnpaired(t *testing.T)
	// TestAutoByAmount, then led.Unpair; Auto again -> Result{}; both rows uncategorized; no question
func TestOffers(t *testing.T)
	// chq -50000 "SAMPLE GIC PURCHASE" uncategorized, chq -2000 "SAMPLE COFFEE" categorized "Coffee", wise-usd -1000 uncategorized
	// -> one offer: the GIC row with Wallets [gic]; with no mirrored account -> no offers
func TestMirrorTo(t *testing.T)
	// MirrorTo(gicPurchase, "gic", "SAMPLE GIC") -> gic +50000; Pending holds one ByMirror pair; Offers empty;
	// next month chq -50000 "SAMPLE GIC PURCHASE" committed, Auto -> Result{Mirrored: 1}
func TestMirrorToRefuses(t *testing.T) // table; each: error, nothing written
	// blank pattern | wise-usd row to gic | chq row to visa (tracked) | categorized row | already paired row | zero id | unknown wallet
func TestAutoMirrorSkipsCategorized(t *testing.T) // the rule from TestMirrorTo; a matching chq row categorized "Investments" -> not mirrored
func TestAutoMirrorYieldsToTrackedCandidate(t *testing.T)
	// the rule from TestMirrorTo; chq -50000 "SAMPLE GIC PURCHASE" and tfsa +50000 two days later
	// -> Result{}; one question, Row = the chq row, Candidates = [tfsa row], SendTo "gic"; not in Offers;
	// MirrorTo(chqRow, "gic", "SAMPLE GIC") -> mirrored; or Confirm(chqRow, tfsaRow, nil) -> ByUser
func TestMirrorOtherSideAsks(t *testing.T)
	// MirrorTo(chq -50000 "SAMPLE GIC PURCHASE" 2024-06-03, "gic", "SAMPLE GIC"); then tfsa +50000 2024-06-05 is committed
	// -> Auto pairs nothing; one question, Row = tfsa row, Candidates = [chq row with MirrorPairID set, MirrorWallet "Sample GIC"]
	// Confirm(chqRow, tfsaRow, nil) -> gic has no rows; MirrorRefusals has {chqRow, gic}; chq and tfsa paired ByUser, both "Transfer"
	// with the gic row exported instead: no question for that candidate; tfsa row stays open
func TestImportOrderDoesNotMatter(t *testing.T)
	// file A: chq rows (the card payment, the bare withdrawal, the 2x2 group's outs); file B: visa, wise-cad, tfsa rows (their other sides)
	// commit A, Auto, commit B, Auto  vs  commit B, Auto, commit A, Auto, each in a fresh ledger
	// -> the same pairs as a set of (out description, in description, How), and the same Questions (Row and Candidates descriptions)
func TestUnpairMirrorStaysUnpaired(t *testing.T)
	// TestMirrorTo's second row: led.Unpair its pair; Auto -> Mirrored 0; that row is back in Offers without gic in its Wallets
func TestPendingSkipsBothExported(t *testing.T) // a pair with both sides in batches is not listed; one with one exported side is
func TestEmptyLedger(t *testing.T)               // Auto -> Result{}, nil; Questions, Offers and Pending -> empty, nil
func TestRealLedgerPairInvariants(t *testing.T)
	// FINEX_PRIVATE_SAMPLES/ledger/finex.db copied to t.TempDir(); skip when absent; Auto
	// -> every unrefused pair: different accounts, out < 0 < in, equal magnitude unless ByID, no txn in two pairs, no exported row changed;
	// reports "pair invariant broken" without values
```

Ledger tests in `internal/ledger/mirror_test.go`:

```go
func TestReplaceMirror(t *testing.T)
	// chq -50000 mirrored to gic; tfsa +50000; ReplaceMirror(mirrorPair, {chq, tfsa, ByUser}, nil)
	// -> gic row, statement and "mirror:" file gone; MirrorRefusals has {chq, gic}; one ByUser pair; chq and tfsa "Transfer"
func TestReplaceMirrorRefuses(t *testing.T) // each: error, nothing written
	// generated row exported | pair is ByAmount | p doesn't include the source row | tfsa row categorized "Rent" | amounts differ
```

- [ ] **Step 2: Run RED** — `go test ./internal/pairing ./internal/ledger`; expected FAIL: `undefined: Auto`, `undefined: ReplaceMirror`.
- [ ] **Step 3: Implement** in `pairing.go`.
- [ ] **Step 4: Run GREEN** — `go test ./internal/pairing ./internal/ledger`; expected PASS.
- [ ] **Step 5: Changelog and commit.** `transfers.md` entries:
  - What a transfer is: both sides are kept in category Transfer, so balances match.
  - Id pairs and the bare id.
  - Amount candidates and the window: 5 days inclusive, on both dates. Why 5: the spec says "~5 days", and card payments post a few days after the debit.
  - Wording never decides a transfer: candidates come from amount, sign, accounts and window. Why: statements often say only "withdrawal", and each issuer words a card payment differently. Wise's shared id is the exception, and pair rules use the description only to remember a destination.
  - Only uncategorized or Transfer rows pair. Why: a categorized row is the user's call, and this keeps e-wallet top-ups and refunds out.
  - Questions, pair rules and the rule filter.
  - Mirrored wallets: the user sends a row and the choice becomes a pair rule. Offers come from the user's pick, not a heuristic.
  - Import order doesn't matter. Every run reads the whole ledger. An auto-mirror yields to a stored tracked candidate, and a late counterpart of a mirrored row is asked about, never auto-paired. Choosing it replaces the mirror (`ReplaceMirror`). Why: the user may import years of one bank before another.
  - Unpairing is remembered.

```bash
git add internal/pairing internal/ledger/mirror.go internal/ledger/mirror_test.go docs/changelog/transfers.md
git commit -m "feat(pairing): id, amount and mirrored-wallet pairs, questions, offers"
```

---

### Task 4: Export: mirrored wallets, the empty-description note, rows that could still be transfers

Model: most capable. Today `Build` gives an investment wallet with no printed opening a zero opening; a mirrored wallet would fail with "no opening balance is known". The spec: mirrored wallets are "net contributed" and "start at $0".

**Files:**
- Modify: `internal/export/export.go`
- Test: `internal/export/export_test.go`
- Changelog: `docs/changelog/export.md`

**Interfaces:**
- Consumes: Task 1 (`AddMirrorRows`, `AddPairs`, `PairPartners`, mirrored accounts).
- Produces: `Build` opens a `statement.Mirrored` account at 0 with `Anchor` = its earliest statement's `From`, like `statement.Investment`. A paired row whose description is empty (after trimming) gets the note `Transfer to <other wallet>` when its amount is negative, else `Transfer from <other wallet>`. The foreign suffix still follows when the row has one. Every other note is unchanged.

  `func MaybeTransfers(led *ledger.Ledger, accountID string) (int, error)` counts the account's rows that could still be transfers to a wallet not imported yet: unexported, in no unrefused pair, and uncategorized or `Transfer`. `Build` puts the count in `File.MaybeTransfers int`. The count is information only and never blocks a build. Rows categorized `Transfer` count because `Build` refuses uncategorized rows, so they are the only ones a successful build can still hold. A blank or unknown account ID is an error.

- [ ] **Step 1: Write the failing tests**

```go
func TestBuildMirroredOpensAtZero(t *testing.T)
	// gic mirrored from chq rows 2024-06-03 -50000 "SAMPLE GIC PURCHASE" and 2024-09-03 +51000 "SAMPLE GIC REDEMPTION" (led.AddMirrorRows)
	// -> f.Opening nil, f.Anchor 2024-06-03, CSV lines:
	// "2024/06/03,Income,Transfer,500.00,,SAMPLE GIC PURCHASE" and "2024/09/03,Expense,Transfer,-510.00,,SAMPLE GIC REDEMPTION"
func TestBuildMirroredLaterOlderRow(t *testing.T)
	// Confirm the first build; then a chq row dated 2024-05-01 is mirrored -> the next Build holds exactly that row
func TestBuildPairedRows(t *testing.T)
	// chq -35000 "PAYMENT SAMPLE VISA" and visa +35000 "PAYMENT THANK YOU" paired ByAmount
	// -> chq CSV ",Expense,Transfer,-350.00,,PAYMENT SAMPLE VISA"; visa CSV ",Income,Transfer,350.00,,PAYMENT THANK YOU";
	// NewCategories has no "Transfer" (AddPairs listed it)
func TestMaybeTransfers(t *testing.T)
	// chq: -50000 uncategorized unpaired, -20000 "Transfer" unpaired, -35000 paired, -1000 "Coffee", -7000 uncategorized but exported
	// -> MaybeTransfers("chq") == 2; after categorizing the first row "Rent": Build succeeds with f.MaybeTransfers == 1; "" -> error
func TestBuildPairedEmptyDescription(t *testing.T)
	// as above with both descriptions "": chq note "Transfer to Sample Visa", visa note "Transfer from Sample Chequing";
	// an unpaired row with an empty description keeps an empty note
```

`TestBuildNoOpeningKnown` (a chequing account) keeps failing with "no opening balance is known".

- [ ] **Step 2: Run RED** — `go test ./internal/export -run "Mirrored|Paired|MaybeTransfers"`; expected FAIL on the mirrored, empty-description and count tests. `TestBuildPairedRows` may already pass; say so in the report.
- [ ] **Step 3: Implement**: extend the investment fallback in `Build` to `statement.Mirrored`. Read `led.PairPartners(acct.ID)` once per build; use it for the empty-description note and for `MaybeTransfers`.
- [ ] **Step 4: Run GREEN** — `go test ./internal/export ./internal/appcore`; expected PASS.
- [ ] **Step 5: Changelog and commit.** Rewrite the `export.md` entry on investment openings so it covers mirrored wallets. Add an entry "Transfers in Spendee": a pair goes out as an Expense on one wallet and an Income on the other, both in Transfer, because Spendee's import has no transfer type. The note is the bank description, and only an empty one becomes `Transfer to/from <wallet>`. Add "Rows that could still be transfers": what `MaybeTransfers` counts, and why it warns instead of blocking (the other bank's files may simply not be imported yet).

```bash
git add internal/export docs/changelog/export.md
git commit -m "feat(export): mirrored wallets open at 0; transfer note; maybe-transfers count"
```

---

### Task 5: appcore: the transfers API, and pairing after every change

Model: standard. Orchestration only: no pairing decision lives here.

**Files:**
- Create: `internal/appcore/transfers.go`, `internal/appcore/transfers_test.go`, `cmd/finex/transfers.go`
- Modify: `internal/appcore/files.go` (`CommitFile`, `FileView.Paired`), `internal/appcore/categorize.go` (`Apply`), `internal/appcore/wallets.go` (`WalletView.MaybeTransfers`, `ExportView.MaybeTransfers`), `internal/appcore/tsmodels_test.go` (`pageTypes`), `cmd/finex/frontend/src/models.d.ts` (regenerated with `-update`), `cmd/finex/frontend/src/api.d.ts`
- Changelog: `docs/changelog/app.md`

**Interfaces:**
- Consumes: Task 3 (`pairing.Auto`, `Questions`, `Offers`, `Confirm`, `MirrorTo`, `Pending`), Task 4 (`export.MaybeTransfers`, `File.MaybeTransfers`), Task 1 (`Unpair`, `PairRules`, `RemovePairRule`).
- Produces (bound in `cmd/finex/transfers.go`, one line each, and listed in `api.d.ts`):

```go
type TransferSide struct {
	TxnID                             int64
	Wallet, Date, Description, Amount string // Amount with the account currency's decimals
	Exported                          bool
}
type TransferCandidate struct {
	TransferSide
	MirrorWallet string // non-empty: pairing with this row undoes its send to that mirrored wallet
}
type TransferQuestion struct {
	Row        TransferSide
	Candidates []TransferCandidate
	SendTo     WalletChoice // AccountID "" when no pair rule names a mirrored wallet for Row
	Note       string       // "" for an ambiguous pair; else one of the two sentences below
}
type WalletChoice struct{ AccountID, Wallet string }
type MirrorOffer struct {
	Row     TransferSide
	Wallets []WalletChoice
}
type PairView struct {
	ID      int64
	How     string // "id" | "amount" | "user" | "mirror"
	Out, In TransferSide
}
type PairRuleView struct{ ID int64; Wallet, Mode, Pattern, OtherWallet string }
type TransfersView struct { // every slice non-nil
	Questions []TransferQuestion
	Offers    []MirrorOffer
	Pairs     []PairView
	Rules     []PairRuleView
}
type PairRequest struct {
	OutID, InID int64
	RuleTxnID   int64 // 0 = don't remember; else OutID or InID
	Pattern     string
}
type MirrorRequest struct {
	TxnID     int64
	AccountID string // a mirrored wallet from the row's offer
	Pattern   string // remembered as a pair rule; required
}

func (c *Core) Transfers() (TransfersView, error)
func (c *Core) ConfirmPair(r PairRequest) error // a candidate with MirrorWallet replaces that mirror (pairing.Confirm)
func (c *Core) MirrorTo(r MirrorRequest) error
func (c *Core) Unpair(id int64) error
func (c *Core) RemovePairRule(id int64) error
```

Rules:
- `c.pairAll()` (the caller holds `c.mu`) runs `pairing.Auto` and returns the count paired. `ConfirmPair` and `MirrorTo` already run it inside `pairing`.
- It runs after `CommitFile` (after the saved rules), and after `Apply` and `Unpair`.
  - `CommitFile` sets `FileView.Paired`, and its message is `"New rows: %d, already stored: %d, categorized by rules: %d, paired as transfers: %d."`.
  - A pairing failure after a successful commit is reported like the rules failure today: the file stays committed, and the error says pairing couldn't run.
- `ConfirmPair` refuses a `RuleTxnID` that isn't 0, `OutID` or `InID`, and a blank pattern with a non-zero `RuleTxnID`.
- `TransferQuestion.Note`: `"This looks like the other side of a row you sent to <mirrored wallet>."` when a candidate has `MirrorWallet`, else `"A pair rule sends rows like this to <mirrored wallet>, but a matching row is in a tracked wallet."` when `SendTo` is set, else `""`.
- `WalletView.MaybeTransfers` and `ExportView.MaybeTransfers` are strings: `""` for 0, `"1 row could still be a transfer to a wallet you haven't imported yet."`, and `"%d rows could still be transfers to a wallet you haven't imported yet."` otherwise. They never block anything.
- `MirrorTo` refuses a blank `AccountID` like the other wallet methods; `pairing.MirrorTo` re-checks the rest.
- Errors go through `c.fail`.
- Setup needs no new method: `SaveAccount` with Kind `"mirrored"`, free-text Institution and empty Formats and Match is validated by the ledger.

- [ ] **Step 1: Write the failing tests**

```go
func TestCoreCommitPairs(t *testing.T)         // commit two synthetic files whose rows pair by amount -> FileView.Paired 1, message ends "paired as transfers: 1."
func TestCoreTransfersView(t *testing.T)       // the ambiguous fixture -> 1 question with 2 candidates, amounts "500.00"/"-500.00"; all slices non-nil when empty
func TestCoreConfirmPairRechecks(t *testing.T) // two same-account rows -> error; RuleTxnID 7 not in the pair -> error; nothing written
func TestCoreMirroredAccount(t *testing.T)     // SaveAccount Kind "mirrored", Institution "Sample Bank", no Formats -> stored; with Formats -> error
func TestCoreMirrorTo(t *testing.T)            // the GIC row's offer lists the gic wallet; MirrorTo -> Pairs has one "mirror"; Rules has one; blank Pattern -> error
func TestCoreUnpair(t *testing.T)              // Unpair a ByAmount pair -> Transfers().Pairs empty; Queue() holds both rows again
func TestCoreApplyPairs(t *testing.T)          // a row categorized Transfer through Apply becomes the unique candidate -> paired
func TestCoreMirrorOtherSideNote(t *testing.T) // TestMirrorOtherSideAsks's ledger -> the question's Note names the mirrored wallet
func TestCoreMaybeTransfers(t *testing.T)      // two unpaired uncategorized chq rows -> WalletView.MaybeTransfers "2 rows could still be transfers to a wallet you haven't imported yet."; none -> ""
```

- [ ] **Step 2: Run RED** — `go test ./internal/appcore -run "Pair|Transfer|Mirror"`; expected FAIL: `c.Transfers undefined`.
- [ ] **Step 3: Implement** the methods. Add the new types to `pageTypes`, run `go test ./internal/appcore -run TestTSModels -update`, and write the `api.d.ts` entries by hand.
- [ ] **Step 4: Run GREEN** — `go test ./internal/appcore ./cmd/finex/...` and `npm test` in `cmd/finex/frontend`; expected PASS.
- [ ] **Step 5: Changelog and commit.** In `app.md`, describe the transfers methods and say that pairing runs after every change that can create a candidate.

```bash
git add internal/appcore cmd/finex/transfers.go cmd/finex/frontend/src/models.d.ts cmd/finex/frontend/src/api.d.ts docs/changelog/app.md
git commit -m "feat(appcore): transfers API"
```

---

### Task 6: The Transfers screen

Model: standard. The tab sits between Files and Categorize; Task 9 wires it into `index.html` and `app.ts`.

**Reference:** option D, side by side. Copy `C:\Users\kaede\.claude-personal\jobs\e5d4d935\tmp\p4\mockups\option-d.html` to `docs/superpowers/mockups/transfers-option-d.html` (its values are synthetic; check that before committing) and build to it. Its structure:
- **Columns:** an Out column and an In column with How in the gutter between them, as a tag with words. Each pair sits on one line.
- **Groups, in order:** "Questions", "Waiting for the other side", "Paired". The pair rules sit in a collapsed `<details>` under them.
- **A question:**
  - The Row sits on its side.
  - Its candidates are radio rows on the other side (the In side for an out Row). The whole row is clickable, and the selected one is shaded with `--selection`.
  - A question with `SendTo` adds one more radio row, "Send to <wallet>".
  - A candidate with `MirrorWallet` shows the question's `Note` under the group line.
  - Under the rows is the Remember line: the checkbox and the pattern prefilled from the Row's description, then the one primary Pair button.
  - Pair with no row picked shows the toast "Pick the row it pairs with."
- **Waiting for the other side** (the offers): the row on its side, and on the other side a dashed slot holding the Send form: mirrored-wallet select, pattern prefilled, Send. A muted line says the choice is remembered as a rule.
- **Paired:**
  - Out, How and In on one line, then Unpair behind the in-page confirm.
  - Where Unpair is refused, the `unpairNote` text stands in its place.
- **Under 640px** the columns stack: Out, then How, then In.

**Files:**
- Create: `cmd/finex/frontend/src/transfers.ts` (exports `mount` and `show` like the other screens), `transfers-state.ts`, `transfers-state.test.ts`, `cmd/finex/frontend/transfers.css` (scoped to `#transfers`), `docs/superpowers/mockups/transfers-option-d.html`
- Changelog: `docs/changelog/app.md`; the DESIGN.md text for the new components goes in the task report for Task 10

**Interfaces:**
- Consumes: Task 5's `Transfers`, `ConfirmPair`, `MirrorTo`, `Unpair`, `RemovePairRule` and their views.
- Produces (`transfers-state.ts`, pure):

```ts
export function howLabel(how: string): string  // "id" -> "By id", "amount" -> "By amount", "user" -> "Confirmed by you", "mirror" -> "Mirrored"; else the raw value
export function unpairNote(p: PairView): string // "" when Unpair is offered, else the reason shown in its place:
	// "mirror" with the mirrored side Exported -> "The mirrored row is already in Spendee, so this can't be unpaired."
export type Pick = number | "send" | null // a candidate's TxnID, the SendTo row, or nothing yet
export function answer(q: TransferQuestion, pick: Pick, remember: boolean, pattern: string):
	{ pair: PairRequest } | { mirror: MirrorRequest } | { error: string }
	// null -> { error: "Pick the row it pairs with." }
	// a TxnID -> pair: out/in from the amounts' signs; RuleTxnID = q.Row.TxnID when remember, else 0
	// "send" -> mirror: { TxnID: q.Row.TxnID, AccountID: q.SendTo.AccountID, Pattern: pattern }
```

- [ ] **Step 1: Write the failing tests** (`transfers-state.test.ts`):
  - `howLabel` for all four values and for an unknown one.
  - `unpairNote` for a mirrored pair with an exported generated side, one with an unexported side, and an amount pair.
  - `answer` with `null` gives the error "Pick the row it pairs with.".
  - `answer` with the Row as the in side: Row amount "500.00" and candidate "-500.00" give OutID = candidate, InID = row.
  - `answer` with remember off gives `RuleTxnID 0`.
  - `answer` with `"send"` gives the mirror request.
- [ ] **Step 2: Run RED** — `npm test`; expected FAIL: cannot find `transfers-state.ts`.
- [ ] **Step 3: Implement** the state module, then the screen to the reference.
  - Errors are toasts with Go's text.
  - Empty states are one muted line per group: "No transfers to confirm.", "Nothing is waiting for its other side.", "No pairs waiting for export.", and in the details, "No pair rules yet."
  - The "Waiting for the other side" group is hidden when there are no mirrored wallets (`Offers` empty and no `SendTo`).
  - After each action, reload `Transfers()`.
- [ ] **Step 4: Run GREEN** — `npm test` and `npm run build`. After Task 9 merges, the main session checks the screen in the running app with synthetic files, at full width and under 640px.
- [ ] **Step 5: Changelog and commit.**

```bash
git add cmd/finex/frontend/src/transfers.ts cmd/finex/frontend/src/transfers-state.ts cmd/finex/frontend/src/transfers-state.test.ts cmd/finex/frontend/transfers.css docs/superpowers/mockups/transfers-option-d.html docs/changelog/app.md
git commit -m "feat(page): Transfers screen"
```

---

### Task 7: Setup: mark an account as mirrored

Model: standard. Uses the existing form grid; no new visual pattern.

**Files:**
- Modify: `cmd/finex/frontend/src/setup.ts`, `setup-state.ts`, `setup-state.test.ts`, `cmd/finex/frontend/setup.css`
- Changelog: `docs/changelog/staging/setup-mirrored.md`

**Interfaces:**
- Consumes: `SaveAccount` (Kind `"mirrored"`, free-text Institution, empty Formats and Match).
- Produces (`setup-state.ts`): `export const MIRRORED = "mirrored"`. `formFor` clears Formats and Match when Kind is mirrored.

- [ ] **Step 1: Write the failing tests:** a mirrored form keeps the Institution text and has `Formats: []` and `Match: ""`; switching back to a parser kind keeps Institution only when it is a supported one.
- [ ] **Step 2: Run RED** — `npm test`; expected FAIL.
- [ ] **Step 3: Implement:** a "No statements (mirrored)" choice in the account form. It turns Institution into free text and hides Formats and Match, with a one-line muted hint: "Its rows come from transfers you send to it on the Transfers screen."
- [ ] **Step 4: Run GREEN** — `npm test`, `npm run build`.
- [ ] **Step 5: Staging changelog and commit.**

```bash
git add cmd/finex/frontend/src/setup.ts cmd/finex/frontend/src/setup-state.ts cmd/finex/frontend/src/setup-state.test.ts cmd/finex/frontend/setup.css docs/changelog/staging/setup-mirrored.md
git commit -m "feat(page): mirrored accounts in Setup"
```

---

### Task 8: appcore: Start over

Model: most capable. It empties the ledger, so the backup must exist before anything is removed.

**Files:**
- Create: `internal/appcore/settings.go`, `internal/appcore/settings_test.go`, `cmd/finex/settings.go`
- Changelog: `docs/changelog/staging/start-over.md`

`cmd/finex/paths.go` already gives `DataDir` (`%LOCALAPPDATA%\finex`), and `appcore` already derives `backups\` from it, as `ConfirmExport` does. Neither needs a change.

**Interfaces:**
- Consumes: `ledger.Open`, `Core.open`, and the `VACUUM INTO` approach of `ledger.Backup`. Start over writes its own file, `dir\finex-reset-YYYYMMDD-HHMMSS.db`, which the export backups' keep-newest-20 pruning never deletes; test that pruning leaves it alone.
- Produces (bound in `cmd/finex/settings.go`, one line each; Task 9 lists them in `api.d.ts`):

```go
func (c *Core) BackupDir() string           // filepath.Join(DataDir, "backups"), for the confirm text
func (c *Core) StartOver() (string, error)  // the backup's path
```

`StartOver` runs these steps, with `c.mu` held throughout:
1. `ready()`.
2. `c.led.Backup(BackupDir(), c.cfg.Now())`. On error, return it through `c.fail`; nothing else has happened.
3. Read the debug-log setting.
4. Close the ledger. Remove `finex.db` first, then `finex.db-wal` and `finex.db-shm` when present. If removing `finex.db` fails, reopen it and return the error: the data is intact and the backup exists.
5. `c.open()` creates a fresh ledger at version 5. Write the debug-log setting back, so the switch doesn't change behind the user's back.
6. Clear `c.files` and `c.exports`.
7. Return the backup path.

- [ ] **Step 1: Write the failing tests** (helpers prefixed `startOver`; `cfg.Now` fixed at 2026-01-02T03:04:05Z):

```go
func TestStartOverBacksUpThenEmpties(t *testing.T)
	// an account "Sample Chequing", categories ["Rent"], one committed synthetic file
	// -> path == DataDir\backups\finex-20260102-030405.db; ledger.Open(path) holds the account, the category and the rows;
	// afterwards Accounts(), Categories(), Wallets() and PendingFiles() are empty, and a new account can be added
func TestStartOverBackupFails(t *testing.T)
	// DataDir\backups is a regular file -> error; Accounts() still holds the account; finex.db unchanged; no file removed
func TestStartOverKeepsDebugLog(t *testing.T) // SetDebugLog(true); StartOver -> Boot().DebugLog true
func TestStartOverBeforeBoot(t *testing.T)    // -> error "The app hasn't started yet."
```

- [ ] **Step 2: Run RED** — `go test ./internal/appcore -run StartOver`; expected FAIL: `c.StartOver undefined`.
- [ ] **Step 3: Implement** in `settings.go`.
- [ ] **Step 4: Run GREEN** — `go test ./internal/appcore`; expected PASS.
- [ ] **Step 5: Staging changelog and commit.** Entry: what Start over empties (accounts, categories, statements, rows, rules, pairs, export history), that it keeps the debug-log setting, and why the backup comes first and is the same `finex-<timestamp>.db` backup that export confirmation takes.

```bash
git add internal/appcore/settings.go internal/appcore/settings_test.go cmd/finex/settings.go docs/changelog/staging/start-over.md
git commit -m "feat(appcore): Start over backs up, then empties the ledger"
```

---

### Task 9: The Settings tab, and the tab wiring

Model: standard.

**Files:**
- Create: `cmd/finex/frontend/src/settings.ts`, `settings-state.ts`, `settings-state.test.ts`, `cmd/finex/frontend/settings.css` (scoped to `#settings`)
- Modify:
  - `cmd/finex/frontend/index.html`: the tabs become Setup, Files, Transfers, Categorize, Wallets, Settings; add the `#transfers` and `#settings` sections; remove the footer.
  - `cmd/finex/frontend/src/app.ts`: `screens` gains `transfers` and `settings`, and the debug-log wiring moves into `settings.ts`.
  - `cmd/finex/frontend/styles.css`: remove the footer rules.
  - `cmd/finex/frontend/src/api.d.ts`: add `BackupDir(): Promise<string>` and `StartOver(): Promise<string>`.
- Changelog: `docs/changelog/staging/settings.md`

**Interfaces:**
- Consumes: Task 8's `BackupDir` and `StartOver`; `SetDebugLog`, `OpenLogs`, `Boot().DebugLog`; Task 6's `transfers.ts` (`mount`, `show`).
- Produces (`settings-state.ts`):

```ts
export function startOverQuestion(backupDir: string): string
	// "Start over? finex first copies everything to <backupDir>\finex-<date and time>.db. Then accounts, categories,
	//  statements, pairs and export history are emptied."
export function startedOver(path: string): string // "Backed up to <path>. finex is empty."
```

- [ ] **Step 1: Write the failing tests** for `startOverQuestion` and `startedOver` with the synthetic folder `C:\Users\sample\AppData\Local\finex\backups`.
- [ ] **Step 2: Run RED** — `npm test`; expected FAIL.
- [ ] **Step 3: Implement** the Settings sheet:
  - The Debug log checkbox and the Open log folder button, with today's behaviour.
  - Start over (default button) behind the in-page confirm. The confirm shows `startOverQuestion`, its primary action is "Start over", and Cancel has focus first.
  - On success, a polite toast shows `startedOver`, and the page switches to Setup. On error, an error toast shows Go's text.
  - Wire the Transfers tab after Task 6 has merged: rebase on it, then add `transfers` to `screens`.
- [ ] **Step 4: Run GREEN** — `npm test`, `npm run build`. The main session checks the tab order, Start over on a throwaway data folder, and that the footer is gone.
- [ ] **Step 5: Staging changelog and commit.**

```bash
git add cmd/finex/frontend docs/changelog/staging/settings.md
git commit -m "feat(page): Settings tab with Start over; Transfers tab wired"
```

---

### Task 10: Docs merge

Model: cheap.

**Files:**
- Modify:
  - `docs/changelog/app.md`
  - `DESIGN.md`: the title bar's tabs (Setup, Files, Transfers, Categorize, Wallets, Settings), with no footer. Add the Transfers screen's components from Task 6's report, and the Settings sheet.
  - `PRODUCT.md`: drop "transfer and mirror pairing between wallets (plan 4)" from Undecided, and list Amex as PDF only.
  - `README.md`: transfer pairing and Start over are in.
  - `docs/architecture.md`: `pairing` solid in both diagrams, with the arrows `appcore --> pairing` and `pairing --> ledger` checked with `go list`. The ER diagram gains `pairs`, `pair_rules` and `mirror_refusals`.
- Delete: `docs/changelog/staging/`

- [ ] **Step 1:** Move each staging entry into its area file, rewritten where needed so it stands alone and states what is true now. Delete `staging/`.
- [ ] **Step 2:** Run `go list -f '{{.ImportPath}}: {{join .Imports " "}}' ./internal/pairing ./internal/appcore`, and make the diagram's arrows match.
- [ ] **Step 3:** Commit.

```bash
git add -A docs DESIGN.md PRODUCT.md README.md
git commit -m "docs: transfers, mirrored wallets and Start over"
```

---

### Final review

- [ ] `go test ./...`, `go vet ./...`, `gofmt -l .`, and `npm test` in `cmd/finex/frontend`.
- [ ] Copy the user's `%LOCALAPPDATA%\finex\finex.db` to `FINEX_PRIVATE_SAMPLES\ledger\finex.db` (outside the repo). Then run `go test ./internal/ledger -run TestRealLedgerCopyMigrates` and `go test ./internal/pairing -run TestRealLedgerPairInvariants`. Both print pass/fail and file names only. No test opens the original `finex.db`.
- [ ] `code-review` (high) and `ponytail:ponytail-review` on the whole branch.
- [ ] Defect checklist against the combined diff, and every Review Focus line has its test.
- [ ] The user opens the app on a copy of their ledger and checks the Transfers screen before merge to `main`.
