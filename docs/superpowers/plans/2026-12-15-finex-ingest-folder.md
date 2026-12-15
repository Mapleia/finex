# finex ingest folder Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use the repo skill `finex-waves` to execute this plan wave by wave.

**Goal:** Statements saved in a chosen folder appear in finex and commit by themselves when they pass strict rules; every card says how many rows the wallet already has; the original file opens from the card and the wallet.

**Architecture:** `ingest` counts known rows and decides whether a statement needs the user. `ledger` stores where a file came from and which folder files were already taken. `appcore` looks at the folder every 5 seconds, parses new files outside the lock, lists them and commits the clean ones through the same code as `CommitFile`. The page shows Go's results and decides nothing.

**Tech Stack:** Go 1.26 standard library, modernc SQLite, Wails v2, TypeScript page.

**Spec:** `docs/superpowers/specs/2026-12-15-ingest-folder-design.md` (binding).

## Global Constraints

- **Dependencies:** CLAUDE.md's list. Nothing new; the folder is polled, not watched.
- **finex never writes to, moves, renames or deletes anything in the folder.**
- **No path crosses from the page to Go.** The page sends IDs and SHAs; the folder comes from a Go dialog.
- **Setting keys:** `statement_folder` (a path, missing or "" means off), `folder_commit` (missing means on).
- **Look interval:** 5 seconds. A file is read after two looks with the same size and modified time.
- **Every commit goes through the code `CommitFile` uses**, with rules and pairing in one transaction.
- **Migration 13** is the only schema change. Shipped migrations aren't edited.
- **Synthetic values only** in tests, docs and commits. TDD with RED in the report. Reuse section in every report.
- Tests never read the real data folder or `HKCU\Software\finex`.

## Review Focus

1. **The original bug, one day off.** The same rows under different bytes, with To one day later, arrive in the folder. Expected: it waits and nothing is stored. Test: T2 `TestFolderHoldsShiftedCopy`.
2. **Two copies in one look.** Expected: neither commits, since each overlaps the other. Test: T2 `TestFolderHoldsBothCopies`.
3. **Remove or Discard, then look again and restart.** Expected: the file isn't picked up again. Test: T2 `TestFolderTakesAFileOnce`.
4. **finex closes before it has read the files that were there when the folder was chosen.** Expected: after a restart they still wait. Test: T2 `TestFolderPresentFilesWaitAfterRestart`.
5. **A look overlaps Close, Start over or a folder change.** Expected: its results are dropped and nothing is listed or stored. Test: T2 `TestFolderLookDropped`.

---

## Wave 1

### Task 1: Known rows, the hold rules and the ledger's folder state (opus)

Owns: `internal/ingest/`, `internal/ledger/` (`ledger.go` migration, `records.go`, `pending.go`, new `folder.go`), their tests, `docs/architecture.md` (the table diagram and its paragraph), the ingest and ledger entries in `docs/changelog/`.

**Interfaces — Produces:**
- Migration 13: `files` gains `path TEXT NOT NULL DEFAULT ''`, `entry TEXT NOT NULL DEFAULT ''`, `auto INTEGER NOT NULL DEFAULT 0`; `pending_files` gains `folder INTEGER NOT NULL DEFAULT 0`; new tables `folder_files (sha TEXT PRIMARY KEY CHECK (sha <> ''), name TEXT NOT NULL, recognised INTEGER NOT NULL)` and `folder_present (name TEXT PRIMARY KEY CHECK (name <> ''))`.
- `type FileSource struct { Path, Entry string; Auto bool }`, embedded in `ledger.FileRecord`; `Ingest` stores it and `FileBySHA` returns it. `ledger.StatementFile` gains `Path string; Auto bool`.
- `ledger.PendingFile` gains `Folder bool`: the file came from the statement folder.
- `func (l *Ledger) SetFolder(path string, present []string) error` — one transaction: stores `statement_folder`, replaces `folder_present`, deletes the `folder_files` rows with `recognised = 0`. An empty path with no names turns it off.
- `func (l *Ledger) FolderPresent() (map[string]bool, error)`
- `func (l *Ledger) FolderFiles() (map[string]bool, error)` — SHA to recognised.
- `func (l *Ledger) RememberFolderFile(sha, name string, recognised bool) error` — inserts or updates; refuses an empty sha or name.
- `ingest.Preview` gains `Source ledger.FileSource`, which `Commit` passes to the `FileRecord`.
- `ingest.Planned` gains `Known int`: rows the ledger would count as already known for `AccountID`, set by `Revise`; 0 with no account.
- `type Span struct { AccountID string; From, To time.Time }`
- `func Hold(reg *statement.Registry, led *ledger.Ledger, p Preview, waiting []Span) (string, error)` — why p must wait for the user, or "". It checks the file's statements in order against the spec's rules 1 to 6; `waiting` holds the periods of the other files in the list.

`Hold` returns exactly these sentences:

| Rule | Text |
|---|---|
| no rows in the file, or a statement with none | `it has no transactions` |
| account isn't identified by exactly one wallet, or AccountID differs from that wallet | `finex can't tell which wallet it belongs to` |
| NeedsPeriod, or From or To is zero | `the file doesn't give its dates` |
| Refused is set | `a statement in it can't be added` |
| Opening or Closing is nil | `the bank printed no balances to check it against` |
| Problems is not empty | `its balances don't add up` |
| shares a day with a stored statement | `its dates overlap a statement already in this wallet` |
| shares a day with a waiting span, or another statement of the same account in the file | `its dates overlap another file waiting in the list` |
| Known equals the number of rows | `all its rows are already in this wallet` |

A Preview with `Duplicate`, `Unsupported` or `Err` set is an error from `Hold`, not a reason.

- [ ] **Step 1: Write the failing tests:**
  - `TestPlannedKnown`: 3 rows with SourceIDs, 2 stored → `Known` 2; a stored ID with another amount isn't counted; a row with no SourceID isn't counted; no account → 0; a new account pick recounts.
  - `TestHold`: a clean statement → ""; then one row per table line above, changing only that one thing, and checking the exact text. Boundary: stored To `2026-02-04`, new From `2026-02-04` → overlap; new From `2026-02-05` → "".
  - `TestHoldTwoStatements`: a file whose second statement alone fails → that reason.
  - `TestIngestStoresSource`: path, entry and auto come back from `FileBySHA` and `StatementFiles`.
  - `TestMigration13`: a version 12 ledger with a file and a pending entry opens; the file has an empty path and `auto` false, the entry `Folder` false. Use the existing migration test helper.
  - `TestFolderState`: `SetFolder` then `FolderPresent`; a second `SetFolder` replaces the names, keeps recognised rows and drops unrecognised ones; `RememberFolderFile` updates `recognised`; empty sha and empty name are refused.
- [ ] **Step 2: Run** `go test ./internal/ingest/ ./internal/ledger/ -count=1` — FAIL (undefined `Hold`, `SetFolder`, `Known`).
- [ ] **Step 3: Implement.** `Known` and `samePeriod` share one helper for stored rows by SourceID. `Hold` uses `match` for rule 1 and the Preview's own `Problems` and `Refused`, so call it on a revised Preview.
- [ ] **Step 4: Run** `go vet ./... && go test ./... -count=1` — PASS.
- [ ] **Step 5: Commit** `ingest, ledger: known rows, hold rules and statement folder state`.

## Wave 2

### Task 2: Known counts, opening files and the folder in appcore (opus)

Owns: `internal/appcore/` (new `folder.go`, `open.go`; `files.go`, `wallets.go`, `appcore.go`, `settings.go`), `cmd/finex/*.go`, the generated `models.d.ts`, `api.d.ts`, their tests, `docs/architecture.md` (data flow and the files-list paragraph), the Go side of the app entries in `docs/changelog/`.

**Interfaces — Consumes:** everything Task 1 produces.

**Interfaces — Produces, for the page:**
- `StatementView.Known int`.
- `FileView.CanOpen bool` (its SHA is known and it has a source path), `FileView.Auto bool` (committed by finex), `FileView.Waiting string` (for a file from the folder that isn't settled: `Hold`'s reason, worked out again whenever the view is; "" when nothing holds it).
- `StatementBlock.CanOpen bool`, `StatementBlock.Auto bool`.
- `type FolderView struct { Path string; Commit, Missing bool; Unrecognised []string }` — Path "" means off; names sorted, never nil.
- `type FolderLook struct { Folder FolderView; Committed, Waiting int }`, emitted as `folder:looked` only when a file was committed or listed, or `Missing` or `Unrecognised` changed.
- Bound methods: `StatementFolder() (FolderView, error)`, `ChooseStatementFolder() (FolderView, error)` (a directory dialog; cancel changes nothing), `StopStatementFolder() (FolderView, error)`, `SetFolderCommit(on bool) error`, `OpenListed(id string) error`, `OpenStored(sha string) error`.

**Interfaces — inside Go:**
- `func (c *Core) SetStatementFolder(path string) (FolderView, error)` — refuses a path that isn't a readable folder; stores the names present at that moment through `ledger.SetFolder`. "" turns it off.
- `func (c *Core) lookFolder()` — one look. A goroutine calls it on a 5 second ticker from the first `Boot` until `Close`; tests call it directly.
- `type OpenTarget struct { Path string; Select bool }`; `func (c *Core) ListedTarget(id string) (OpenTarget, error)`; `func (c *Core) StoredTarget(sha string) (OpenTarget, error)`. `cmd/finex` passes the target to the existing `explorer` helper, with `/select,` for a zip.
- `CommitFile` and the folder share one unexported commit that takes the entry and whether finex committed it. The caller holds `c.mu`.

**One look:**
1. Under the lock, stop if the folder is off, the app is closing, or any entry is `reading`. Note the folder.
2. Outside the lock, list the top level. Keep files with an extension a parser reads, or `.zip`. Skip a file whose size or modified time changed since the last look, and one already handled with the same size and time.
3. Read each through `intake` and hash it. Skip a remembered SHA; an unrecognised one is tried again once per start.
4. Parse through the existing `read`, so the slots, the timeout and the panic guard apply.
5. Under the lock, drop everything if the folder changed, Start over ran or the app is closing. Otherwise list all the recognised files, remember every SHA and save the list, then revise and `Hold` each new arrival in turn, committing the clean ones if the switch is on.
6. A name in `folder_present`, or one that was unrecognised before, is listed and waits.

A zip is remembered by its own SHA. Its unrecognised entries aren't listed; the zip counts as unrecognised only when none of its entries is recognised. A file whose format is recognised but fails to parse gets an error card.

**Error texts:** a missing file `This file isn't at <path> any more.`; a changed one `The file at <path> has changed since finex read it.`; an unknown ID `This file isn't in the list.`; a stored file with no path `finex didn't keep where this file was.`; another extension `finex can't open this type of file.`

- [ ] **Step 1: Write the failing tests** for opening and known counts:
  - `TestKnownOnCard`: `Known` is set on listing, and changes after another file is committed and after an account pick.
  - `TestOpenTargets`: a listed PDF and a stored one → their path; a zip entry → the zip with `Select`; then each error text above.
- [ ] **Step 2: Run** `go test ./internal/appcore/ -count=1` — FAIL. Implement. Run again — PASS.
- [ ] **Step 3: Commit** `appcore: known rows on cards; open a statement's file`.
- [ ] **Step 4: Write the failing tests** for the folder, using `t.TempDir()` and direct `lookFolder` calls:
  - `TestFolderCommitsCleanArrival`: first look nothing; second look commits; the file is `Auto` in the ledger and the event says Committed 1. The folder's files are unchanged.
  - `TestFolderSwitchOff`: the same file is listed and waits.
  - `TestFolderPresentFilesWait` and `TestFolderPresentFilesWaitAfterRestart`.
  - `TestFolderHoldsShiftedCopy`, `TestFolderHoldsBothCopies`, `TestFolderTakesAFileOnce`.
  - `TestFolderGrowingFile`: the size changes between looks → not read until it stays the same.
  - `TestFolderUnrecognised`: no card, its name in `Unrecognised`; after a restart with a registry that reads it, it is listed and waits.
  - `TestFolderMissing`: the folder is renamed away → `Missing` true with one event over two looks; renamed back → it works again.
  - `TestFolderCommitFails`: the commit returns an error → the entry stays with its error and the next file is still handled.
  - `TestFolderLookDropped`: Start over, a folder change and Close, each between reading and listing.
  - `TestFolderWaitingReason`: `Waiting` has `Hold`'s text and is "" once a new wallet resolves it; the file still isn't committed by itself.
- [ ] **Step 5: Run** — FAIL. Implement. Start over clears the settings and tables with the rest, and the in-memory look state. Regenerate the types with `go test ./internal/appcore/ -run TestTSModels -update`.
- [ ] **Step 6: Run** `go vet ./... && go test ./... -count=1`, and `go test -race ./internal/appcore/` if a C compiler is available (say so in the report if not) — PASS.
- [ ] **Step 7: Commit** `appcore: statement folder, with commits under the hold rules`.

## Wave 3

### Task 3: The page (sonnet)

Owns: `cmd/finex/frontend/` except the generated `models.d.ts`, `docs/changelog/app.md` (page entries), `.superpowers/wiki-drafts/` (Getting started and Troubleshooting).

**Interfaces — Consumes:** Task 2's bound methods, view fields and the `folder:looked` event.

**Texts, exact:**

| Where | Text |
|---|---|
| Card, some rows known | `2 of 14 rows are already in this wallet.` |
| Card, all rows known | `All 4 rows are already in this wallet. Committing would add an empty statement.` (one row: `The only row is already in this wallet. Committing would add an empty statement.`) |
| Bulk note | `1 file adds no new rows and is left out; commit it one at a time.` / `2 files add no new rows and are left out; commit them one at a time.` |
| Card, held | `Waiting for you: <Waiting>.` |
| Card and statement band | `Added automatically` |
| Button | `Open statement` |
| Toast | `3 files committed from your folder. 1 is waiting for you.` (leave out a part that is 0; with nothing committed: `1 file from your folder is waiting for you.`) |
| Files screen line | `2 files in the statement folder weren't recognised.` as a disclosure with the names |
| Missing folder | `The statement folder can't be found: <path>` |
| Settings heading and buttons | `Statement folder`, `Choose folder`, `Stop using this folder` |
| Settings switch | `Commit statements that pass every check` |

- [ ] **Step 1: Write the failing tests** in `files-state.test.ts`, `wallets-state.test.ts` and `settings-state.test.ts`:
  - `knownText(s)` for 0, some, all and a single row; "" for a committed, refused or account-less statement.
  - `bulkPlan` puts a balanced file with an all-known statement in a new `empty` list, not `commit`; `bulkNote` gives both forms.
  - `folderToast(look)` for both counts, each alone, and neither ("").
  - `unrecognisedText(n)` for 1 and 2.
- [ ] **Step 2: Run** `npm run build && npm test` — FAIL.
- [ ] **Step 3: Implement.**
  - `files.ts`: the known line uses `.hint`, and the all-known one the warn tone. `Open statement` sits with the card's buttons.
  - On `folder:looked`: toast, reload the Files list from `PendingFiles` without losing a half-typed card, and reload the wallets list only when no wallet is open.
  - `wallets.ts`: `Open statement` beside Remove in the statement band, and the `Added automatically` hint after the file name.
  - `settings.ts`: the folder goes in the App tab's Files section, reusing `toggle`.
  - Reuse `.buttons`, `.check`, `.hint`, `.pill` and the spacing variables; the scale and contrast guards stay green.
- [ ] **Step 4: Run** `npm run build && npm test && cd ../../.. && go test ./... -count=1` — PASS.
- [ ] **Step 5: Commit** `page: statement folder, known rows, Open statement`.

## Final

Opus whole-branch review, `code-review` high and `ponytail-review` once each, one fix wave, then the full suite with private samples (it migrates a copy of the real ledger). Rebuild `dist/finex.exe`. The user tries it, starting with a copy of a few statements in a new folder, before the merge to `main`.
