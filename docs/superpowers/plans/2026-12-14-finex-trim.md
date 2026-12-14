# finex complexity trim Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use the repo skill `finex-waves` to execute this plan wave by wave.

**Goal:** Remove the complexity, duplicates, dead edge cases and repeated tests that four read-only audits found across the repo (~800 lines), without changing behaviour.

**Architecture:** No new features. Each task applies the accepted findings from one audit report to the code it owns. Findings that cross areas wait for wave 2, so parallel tasks never share files.

**Tech Stack:** Go 1.26, stdlib, `modernc.org/sqlite`; TypeScript page (`tsc`, `node --test`).

**Spec:** the audit reports, `.superpowers/design/audit-{ledger,appcore,ingest,frontend}.md`. Each finding gives its file, line, proof and replacement. A finding is applied as written unless this plan excludes it. Line numbers are from `main` at b664170 and may have moved.

**User decisions (2026-12-14):**
- Delete `ProofTotals`, `Statement.TotalIn/TotalOut`, `reconcile.checkTotals` and the `Prepaid` kind. They were built ahead of an EQ Bank card parser that doesn't exist; re-add with that parser.
- Go sends the wallet state: `WalletView` gains `State`, and the page's copy of `walletState` goes.
- The stale untracked `cmd/finex/frontend/js/setup.js` and `setup-state.js` go (the main session does it).

## Global Constraints

- **Behaviour stays the same.** The only allowed visible changes are the error wordings a finding names. Every Go and page test that remains still passes.
- **Excluded everywhere:** every item in each report's "Unsure" list; the `seen` maps in `ledger.AddPairs` and `ledger.ConfirmBatch` (kept: the clearer message is worth 7 lines on a money path); appcore `sentence`'s empty-string fallback (weak proof); the `cmd/finex` wrapper embedding.
- **Don't weaken** money or balance checks, checks on page-sent values, or the Defect checklist's empty-ID rejections. If a finding turns out wrong when you read the code, skip it and say why in the report.
- **Deleting a test** is fine only when the report names the test that still covers it. Check that test exists and asserts it.
- **Dependencies:** CLAUDE.md's list only. Nobody touches `go.mod` or `package.json`.
- **Test-first** applies where behaviour or an API changes (new `State` field, new helpers): RED output in the report. A pure deletion or shrink needs only the before and after GREEN runs, in the report.
- **Models:** when a Go type the page sees changes, regenerate with `go test ./internal/appcore -run TestTSModels -update`.
- **Docs:** rewrite or delete changelog entries that describe removed code (standalone, present tense, never "was X, now Y"). Update `docs/architecture.md` only if a package's role changes.
- **Reuse:** every report has a Reuse section (CLAUDE.md).
- **Git:** commit on your worktree branch. Commit messages end with the session's attribution line.

## Review Focus

1. A Wise or Wealthsimple CSV with a BOM, and one without. Expected: both parse as before after the shared CSV helper. Existing fixtures in T3.
2. A dropped file whose account is auto-matched, after `Check` becomes `Rematch`. Expected: same Candidates, AccountID, Problems and Refused as before. Existing ingest tests in T3.
3. Label suggestions on Categorize and the wallet row Edit after `Labels` goes. Expected: the same names, sorted ignoring case. T5.
4. The Wallets list state tag after Go sends `State`. Expected: same tag for each state, including Missing statements. T5.
5. Each deleted test. Expected: the test the report names still fails if the covered branch breaks. Every task.

---

### Task 1: Ledger, pairing, reconcile, money, backfill (opus)

Apply `audit-ledger.md`, except the excluded items and the `ledger.CheckLabel` and `Txn.Exported()` dupes (T5 owns those). Also apply the user's decision to delete `ProofTotals`, `TotalIn/TotalOut`, `checkTotals` and `Prepaid`: that's `audit-ingest.md`'s first finding, covering `internal/statement/statement.go`, `internal/reconcile` and `internal/ledger/accounts.go` (plus their tests). Rewrite `docs/changelog/reconciliation.md:12` and any spec note so they say the totals proof isn't built yet.

Owns: `internal/{ledger,pairing,reconcile,money,backfill}`, and `internal/statement/statement.go` and its test for the totals lines only. Changelogs: `ledger.md`, `transfers.md`, `reconciliation.md`, `backfill.md`.

### Task 2: appcore and cmd/finex Go (sonnet)

Apply `audit-appcore.md`, except the excluded items and the items T5 owns: `Core.Labels`, `SaveExportResult`, `BackfillView.OfferNoOlder/CanResume`. Also apply these from `audit-ingest.md`, because they edit appcore tests:
- the `debuglog` nil guards and `TestNilLog`;
- the appcore `reg != nil` guard.

For each lock-and-ready method moving to `call`, check it against `docs/changelog/app.md`'s rule (methods with their own wording or several steps stay explicit), and skip any that don't fit.

Owns: `internal/appcore`, `cmd/finex/*.go`, `internal/debuglog`, `models.d.ts` (regenerate). Changelog: `app.md`.

### Task 3: Parsers, ingest, export, categorize, statement (opus)

Apply `audit-ingest.md`, except:
- the excluded items;
- the totals finding (T1);
- the debuglog finding (T2);
- the export `Blockers`/`MaybeTransfers` signature change (T5).

Don't touch `statement.go`'s totals lines; T1 removes them. Put the shared CSV helper in the lowest package that owns the concept (`statement` is the report's suggestion), and the shared `balance` helper beside it.

Owns: `internal/{parsers,ingest,export,categorize,statement,pdftext,proc,repocheck}` (except as above). Changelogs: `parsers.md`, `ingest.md`, `export.md`, `categorization.md` (grep for the right file names).

### Task 4: The page (sonnet)

Apply `audit-frontend.md`, except:
- the excluded items;
- `walletState` and its wrappers `canExport` and `stateLabel` (T5 owns them; `missingLabel` is yours);
- the `typeof app.Labels` hedge (T5);
- anything reading `OfferNoOlder`/`CanResume` (T5).

The CSS merges must not change the rendered look. Check selectors by grep before moving rules.

Owns: `cmd/finex/frontend/{src,*.css,index.html}`. Changelog: `app.md` page entries only. Merge order note: T2 also edits `app.md`, and the main session resolves it.

### Task 5: Cross-area items (sonnet, wave 2, after 1–4 merge)

- `Core.Labels` goes. The page builds suggestions from `LabelUsage` names, `categorize.Spellings` is unexported if nothing else uses it, and `TestCoreLabels*` folds into the LabelUsage tests. Delete the `typeof app.Labels` hedge and its app.md sentence.
- `WalletView.State`: Go fills it from the existing `walletState`. The page reads it, and TS `walletState`, `canExport`, `stateLabel` and their tests go (`STATE_LABELS[w.State]` inline). Test first: a Go test that `Wallets()` sets State for each state.
- `BackfillView.OfferNoOlder` and `CanResume` go; the page reads `Next` and `Marked`.
- `SaveExport` returns `(bool, error)`; `SaveExportResult` goes.
- export `Blockers` and `MaybeTransfers` take a `ledger.Account` instead of an ID, which drops the lookups and their empty-ID check (the caller has already rejected blank IDs).
- One `ledger.CheckLabel(l string) error` (blank or contains ",") used by ledger rules, categorize and `export/spendee`.
- `ledger.Txn.Exported()` used by pairing and categorize.

Owns whatever these touch. Changelogs as touched.
