# App

## The page is untrusted; `appcore` holds the state

*Where:* `internal/appcore`, `cmd/finex` · *Updated:* 2026-11-27

The page sends IDs and edits only. Go keeps previews and built exports, re-reads the ledger and re-checks before it writes. `appcore` has no Wails import, and each method bound in `cmd/finex` is one call into it. View structs carry no `json` tags, so the page reads fields by their Go names (`state.Error`). Errors reach the page as sentences: first letter capitalised, ending with a full stop.

**Why:** a page can send stale or edited state, such as IDs from an old search or a preview edited to an account that no longer fits. Re-checking in Go makes those harmless. Keeping Wails out of `appcore` lets `go test` cover everything the page calls.

## One mutex around every operation

*Where:* `internal/appcore` · *Updated:* 2026-11-27

Every `Core` method holds one mutex for its whole run. When `Boot` couldn't open the ledger, every later method returns `Boot`'s error.

**Why:** the ledger has one writer, and one person uses the app. Serialising operations removes every race between, say, a recategorize and an export confirm, at no cost a person would notice.

## Data folder

*Where:* `cmd/finex/paths.go` · *Updated:* 2026-11-27

Everything lives in `%LOCALAPPDATA%\finex\`: `finex.db`, `backups\`, `logs\` (the debug log, off by default) and `webview\`. The debug-log switch is stored in the ledger's `settings` table, so it survives a restart.

**Why:** one per-user folder means uninstalling or moving the data is one folder. It is the same layout vid-to-gif uses.

## The category list starts empty

*Where:* `internal/appcore` · *Updated:* 2026-11-27

`Boot` seeds no categories. The user builds the list on the second step of the setup screen: one text field per category, a "+" button to add a field, and Enter in a field adds one after it. A new list starts with one empty field and says "No categories yet". Removing a field changes only the page; Save trims the names, drops blanks and repeats, and stores the list. Exporting can add names to it, such as "Opening balance".

**Why:** categories differ per person, and they must match the user's Spendee categories. A seeded list would hold names the user has to delete first.

## Setup screen: accounts and onboarding

*Where:* `internal/appcore/setup.go`, `cmd/finex/frontend/setup.js`, `setup-state.js` · *Updated:* 2026-11-27

An account's ID is a slug of its wallet name (`RBC Visa` gives `rbc-visa`, then `rbc-visa-2` when taken) and never changes, even when the wallet is renamed. The institution must match the chosen formats: the form's selects only offer matching choices and Go checks it again. `Start` is a backfill hint and can change after an export; `Currency` is locked once the account has been exported. Removing an unexported account deletes its statements and rows, after a confirmation that says so; an exported account can't be removed. Onboarding has two steps, Accounts and Categories. The screen opens on the first unfinished one, and the user can return to either at any time.

**Why:** a stable ID keeps exports and ledger rows pointing at one account. Locking only what exported amounts depend on (`Currency`) leaves the backfill hint editable.

## Page visual system

*Where:* `cmd/finex/frontend/styles.css` and the screen stylesheets · *Updated:* 2026-11-27

The page looks like an audited financial statement. Every screen is a white sheet with a 2px black rule across its top, on a pale grey ground. The rules are set out in `DESIGN.md`.

- **Tokens:** `styles.css` holds every colour as a `:root` token. The tokens are ground, sheet, ink, muted, line, control, hover, selection, and one colour each for proof, error and warn. Screen stylesheets use the tokens and are scoped to their section id.
- **Contrast:** `contrast.test.js` reads the tokens and checks each text and background pair at 4.5:1, and control borders and the focus ring at 3:1. A low pair fails the test, and so does a token that isn't there.
- **Type:**
  - Bahnschrift sets headings, tabs, table headers and status tags.
  - Segoe UI Variable Text sets everything else, with tabular lining figures.
  - Both are Windows system fonts, so nothing is bundled.
- **Colour:** green is kept for proof (Balanced, Committed, ready). Each status tag names its state in words, and the colour repeats it.
- **Tags:** on a Files card the tag is pinned to the top-right corner by a `minmax(0, 1fr) auto` header grid, so long names wrap without moving it. In Wallets it sits in a fixed State column.
- **Buttons:** each panel has one solid ink primary button. Other buttons are outlined in ink.
- **Focus:** keyboard focus shows a 2px ink outline.
- **Tabs:** they follow the workflow: Setup, Files, Categorize, Wallets.
- **Categorize:**
  - Category, Labels and Similar sit on a form grid: labels in one column, fields at one width, with "Add to list" and the match mode in a third column.
  - "only uncategorized" sits on the counts line over the matches table, which it filters, and select-all sits in that table's header.
  - Queue rows put the date, description and right-aligned amount on a grid, and the picked row is marked with `aria-current`.
  - The queue, the matches table and the rules each show a one-line empty state.
  - An error shows in the status line with an error border.
- **Theme:** the page is light only.

**Why:** finex checks money to the cent, so the look borrows the convention people already read as "this figure is final". One meaning per colour keeps a red or ready state unmistakable. System fonts keep the app offline, with no font files to license.

## Arithmetic stack on statements

*Where:* `cmd/finex/frontend/sums.js`, `files.js`, `wallets.js` · *Updated:* 2026-11-27

A Files card and the Wallets statement detail show a statement's figures as a short schedule:

1. Opening.
2. "In, *n* rows" and "Out, *n* rows".
3. A total, set with a single rule above and a double rule below:
   - **Balanced:** the total is "Closing, as printed".
   - **Off by:** the total is the difference, in the error colour. It follows two working lines: "Closing, from rows", then "Closing, as printed" in muted text.

Go supplies every figure as text, in the `StatementView` fields `In`, `Out`, `InRows`, `OutRows`, `RowsSum` and `OffBy`; the Wallets `StatementDetail` carries `RowsSum` and `OffBy` too, from the same function (`rowsSumOffBy`). The page does no money maths: `sumLines` only picks which lines to show, and skips empty values.

A closing counts as proven only when `RowsSum` is present and equals `Closing`. Without a row sum, the closing is a plain line with no rules. A red file's commit button reads "Commit anyway" (`commitLabel`).

**Why:** the card shows the proof itself, so a statement that doesn't add up says by how much without the user doing sums. Leaving the arithmetic in Go keeps the page untrusted and exact.
