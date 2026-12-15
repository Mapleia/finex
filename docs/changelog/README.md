# Changelog

This folder records what the code does and why, one file per area. Read only the file for the area you are working in.

| File | Area |
|---|---|
| `architecture.md` | Repository layout, package boundaries, how the layers talk |
| `foundations.md` | `internal/money`, `internal/pdftext`, `internal/proc` |
| `parsers.md` | Statement parsers and the parser registry (`internal/statement`, `internal/parsers/...`) |
| `ingest.md` | Turning a dropped file into a preview and committing it (`internal/ingest`) |
| `ledger.md` | SQLite storage, schema, migrations, dedupe |
| `reconciliation.md` | Balance proofs, chains, gaps, accept-with-note |
| `transfers.md` | Transfer pairing and mirrored wallets |
| `categorization.md` | Categories, labels, rules, the categorize screen's logic |
| `export.md` | Export formats (Spendee, YNAB), the spreadsheet export and export batches |
| `backfill.md` | The backfill guide: next statement to fetch, missing periods (`internal/backfill`) |
| `app.md` | Desktop window, the page, the Go-to-page boundary |
| `build.md` | Dependencies, the bundled `pdftotext`, releases, the installer |

Create a file the first time its area gets an entry. Problems you diagnose go in [`../debugging/`](../debugging/README.md), not here.

## Writing an entry

```markdown
## <What it is, in a few words>

*Where:* `internal/ledger` · *Updated:* 2026-11-26

What exists or what was decided, in the present tense.

**Why:** the reasoning, including what was weighed and rejected.
```

Rules:

- **Each entry stands on its own.** A reader who opens only this entry, without the rest of the file, the git history or the plan, can follow it.
- **Describe what is true now.** When a decision is reversed or replaced, rewrite its entry to state the current decision and its reasoning, and update *Updated*. Don't write history into the entry: no "was X, now Y" and no "changed from". Git keeps the history.
- **Delete an entry** when the thing it describes is removed entirely.
- **Write one entry per decision or addition** that a future reader would otherwise have to reverse-engineer: a boundary, a format quirk, a non-obvious rule, a rejected alternative. Leave out things the code says plainly.
- **Never include real statement data:** no amounts, account numbers, names or merchants from a real file. Use the synthetic fixtures' values.
