# Core engine: deferred minor findings

Minor review findings that were judged safe to leave for later plans (the final review triaged them; the must-fix ones are fixed). Pick them up when touching the named package.

- Task 4: minor (deferred): matching filename whose currency differs from rows silently falls back to no account/row-date period; error or document it
- Task 4: minor (deferred): BOM trim and csv reader setup duplicated in header() and parse(); extract one helper
- Task 4: minor (deferred): error paths untested (mixed currencies, blank running balance, unsupported currency, missing column)
- Task 4: minor (deferred): parser reverses rows unconditionally without checking the balance chain; confirm Task 6 proof rejects a reordered export
- Task 6: minor (deferred): M1 Chain with a nil balance mid-chain hides breaks on both sides; carry last known closing forward
- Task 6: minor (deferred): M2 Chain preconditions (sorted input, overlap by max To, From==To) documented but not enforced
- Task 6: minor (deferred): M3 running-row sentence wraps the description in quotes with %s; use %q or collapse whitespace
- Task 6: minor (deferred): M4 missing tests: bad row reported once (resync), nil-Balance row, Chain nil closing mid-chain and unsorted input
- Task 6: minor (deferred): M5 original tests and implementation written in one step, no RED run
- Task 5: minor (deferred): Account.Kind is not validated on its own (only via the parser Kinds lookup) and duplicate entries in Formats are accepted
- Task 3: minor (deferred): M1 a row-start line while a row is open is silently ignored; return an error
- Task 3: minor (deferred): M2 fxRe runs twice per FX line; match once
- Task 3: minor (deferred): M3 empty Account/IDMethod when neither card number nor filename gives one is untested/undocumented
- Task 3: minor (deferred): M4 "row has no amount" error quotes the merchant description; use the row dates
- Task 3: minor (deferred): M5 fxRe does not allow a negative foreign amount; a foreign refund would lose its FX fields silently
- Task 3: minor (deferred): M6 rows are scanned over the whole text; start after TRANSACTION POSTING
- Task 3: minor (deferred): M7 balance regexes reject trailing whitespace while row lines are trimmed
- Task 3: minor (deferred): M8 real test reports a zero-row statement as "does not reconcile"
- Task 3: minor (deferred): M9 TestParseDecJan indexes Txns without a length check
- Task 7: minor (deferred): M1 blank StatementRecord.IDMethod stored as '' with no fallback/rejection, and no read path for id_method
- Task 7: minor (deferred): M5 LastInsertId/RowsAffected errors discarded
- Task 7: minor (deferred): M6 no tests for repeated SourceID within one file (C1, separate agent) or an all-AlreadyKnown statement
- Task 8: minor (deferred): M3 rows without SourceID always count as new in the refusal; changelog overlap claim should say rows with a SourceID
- Task 8: minor (deferred): M4 Problems are not rerun after the user edits the Preview
- Task 8: minor (deferred): M5 refusal message always plural ("1 new rows")
- Task 8: minor (deferred): M7 wise.go records IDMethod content for an identity taken from the file name; controller to decide filename
- Wise: TestRealStatements' uniqueness check should skip empty SourceIDs (final re-review).
- docs/changelog/ingest.md: "Rows older than the first export" says "(next entry)"; make it fully standalone.

## From plan 2 (desktop app)

Minor findings from plan 2's final review (`.superpowers/sdd/2026-11-27-finex-desktop-app/final-review.md`) that the controller ruled can wait.

- M4: after a successful CommitFile or ConfirmExport, a failure in the follow-up step (`ApplyRules`, `appendCategories`) returns an error, so the page drops the view and shows Commit again. Return the view with the failure in `Message`; for Confirm, return nil and log through `fail`.
- M5: a file holding statements for two accounts keeps its `files` row when one account is removed, so re-dropping it is a ledger duplicate. No parser produces such a file today; document the limit in ingest.md or ledger.md.
- M6: files with status error, unsupported or duplicate stay in `seen`, so dropping the same file again to retry says "already in the list". Count only red, balanced, needs-* and refused entries as pending, and replace the others like committed ones.
- M7: `categorize.ApplyRules` returns `len(changes)`, which counts label-only changes, so "categorized by rules: N" can overstate. Count changes with a non-empty category, or say "changed by rules".
- M8: `AddFiles` holds `c.mu` through every extraction, so other screens wait during a large PDF drop. app.md's "One mutex…" entry says nobody would notice; drop that claim or say a drop and the save dialog hold the lock.
- M9: the `json:"needsPeriod"` tag on `ingest.Planned` is dead now that previews stay in Go. Delete it.
- M10: view fields the page never reads: `ExportView.Saved`, `FileView.New`, `AlreadyKnown`, `Categorized`, `StatementView.IDMethod`. The brief asked for them, so deleting them needs a ruling.
- M11: the `el()` DOM helper is copied in files.js, wallets.js, categorize.js and setup.js; share one. setup.go formats the start date by hand where `day(a.Start)` exists; categorize.go uses `"2006-01-02"` instead of `time.DateOnly`.
- W1 M1: `ledger.kinds` copies `statement.Kinds`; T7 reads kinds from the registry, so nothing depends on the copy.
- W1 M2: `TestRemoveAccountAfterExport` doesn't check that the statements survive.
- W1 M3: rule labels aren't trimmed in the ledger; every page path goes through categorize, which trims.
- W1 M4: `TestAddRuleRejectsBlank` doesn't check the field text in the error.
- W1 M5: `Revise` doesn't re-check the period or SHA itself; appcore's `fileStatus` and `Commit` cover them.
- W1 M6: no test for `Revise` with a ledger error.
- W1 M8: `export.Build` reads `Statements` twice (in `Blockers` and again); harmless under `c.mu`.
- W2 M2: `categorize.Query` doc still reads "Blank Text matches nothing: it is an error."
- W2 M2': `ready()`'s closing and not-started branches are untested (Close, then any call errors).
- W2 M3: `appendCategories` writes the list even when nothing changed.
- W2 T5 M1: `ApplyRules` on categorized or exported rows is untested.
