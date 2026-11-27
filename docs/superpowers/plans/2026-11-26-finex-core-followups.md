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
