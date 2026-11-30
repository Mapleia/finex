# App

## The page is untrusted; `appcore` holds the state

*Where:* `internal/appcore`, `cmd/finex` · *Updated:* 2026-11-27

The page sends IDs and edits only. Go keeps previews and built exports, re-reads the ledger and re-checks before it writes. `appcore` has no Wails import, and each method bound in `cmd/finex` is one call into it. View structs carry no `json` tags, so the page reads fields by their Go names (`state.Error`). Errors reach the page as sentences: first letter capitalised, ending with a full stop.

**Why:** a page can send stale or edited state, such as IDs from an old search or a preview edited to an account that no longer fits. Re-checking in Go makes those harmless. Keeping Wails out of `appcore` lets `go test` cover everything the page calls.

## One mutex around every operation

*Where:* `internal/appcore` · *Updated:* 2026-11-27

Every `Core` method holds one mutex for its whole run. When `Boot` couldn't open the ledger, every later method returns `Boot`'s error.

**Why:** the ledger has one writer, and one person uses the app. Serialising operations removes every race between, say, a recategorize and an export confirm, at no cost a person would notice.

## Methods go through `call` unless they need their own wording

*Where:* `internal/appcore/appcore.go` · *Updated:* 2026-11-30

`call(c, step, fn)` (and `callErr` for a method that returns only an error) takes the mutex, checks the app is ready, runs `fn` and, on error, logs it under `step` and returns the page's sentence with a zero value. A method uses it when it does one operation under one step with the default wording. A method stays explicit when it words an error itself, runs several steps, or returns a `Warning` next to a result, because `call` drops the value on error.

**Why:** thirteen methods repeated the lock, ready check and log. One helper keeps the lock scope identical, and the exceptions stay visible because they don't use it.

## Data folder

*Where:* `cmd/finex/paths.go` · *Updated:* 2026-11-27

Everything lives in `%LOCALAPPDATA%\finex\`: `finex.db`, `backups\`, `logs\` (the debug log, off by default) and `webview\`. The debug-log switch is stored in the ledger's `settings` table, so it survives a restart.

**Why:** one per-user folder means uninstalling or moving the data is one folder. It is the same layout vid-to-gif uses.

## The category list starts empty

*Where:* `internal/appcore` · *Updated:* 2026-11-27

`Boot` seeds no categories. The user builds the list on the second step of the setup screen: one text field per category, a "+" button to add a field, and Enter in a field adds one after it. A new list starts with one empty field and says "No categories yet". Removing a field changes only the page; Save trims the names, drops blanks and repeats, and stores the list. Exporting can add names to it, such as "Opening balance".

**Why:** categories differ per person, and they must match the user's Spendee categories. A seeded list would hold names the user has to delete first.

## Setup screen: accounts and onboarding

*Where:* `internal/appcore/setup.go`, `cmd/finex/frontend/src/setup.ts`, `setup-state.ts` · *Updated:* 2026-11-28

An account's ID is a slug of its wallet name (`RBC Visa` gives `rbc-visa`, then `rbc-visa-2` when taken) and never changes, even when the wallet is renamed. The institution must match the chosen formats: the form's selects only offer matching choices and Go checks it again. `Start` is a backfill hint and can change after an export; `Currency` is locked once the account has been exported. Removing an unexported account deletes its statements and rows, after a confirmation that says so; an exported account can't be removed. Onboarding has two steps, Accounts and Categories; a third step, Labels, is cleanup and not part of onboarding. The screen opens on the first unfinished onboarding step, and the user can go to any step at any time.

The "Match (optional)" field takes several identifiers separated by commas, and the accounts table shows the stored list. Its hint for Wise reads "Balance IDs: the number in each statement's file name, statement_<ID>_CAD_….csv. Separate several with commas. Blank: you pick the account for each file."; for other institutions, "The last digits of the card or account number. Separate several with commas, e.g. a replaced card. Blank: you pick the account for each file." The page only sends the text; Go normalises and validates it, and its error is shown as a toast.

**Why:** a stable ID keeps exports and ledger rows pointing at one account. Locking only what exported amounts depend on (`Currency`) leaves the backfill hint editable.

## Page visual system

*Where:* `cmd/finex/frontend/styles.css` and the screen stylesheets · *Updated:* 2026-11-27

The page looks like an audited financial statement. Every screen is a white sheet with a 2px black rule across its top, on a pale grey ground. The rules are set out in `DESIGN.md`.

- **Tokens:** `styles.css` holds every colour as a `:root` token. The tokens are ground, sheet, ink, muted, line, control, hover, selection, and one colour each for proof, error and warn. Screen stylesheets use the tokens and are scoped to their section id.
- **Contrast:** `src/dev/contrast.test.ts` reads the tokens and checks each text and background pair at 4.5:1, and control borders and the focus ring at 3:1. A low pair fails the test, and so does a token that isn't there.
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
  - Category, Labels and Description sit on a form grid: labels in one column, fields at one width, with "Add to list" in a third column. The match mode ("contains" or "is exactly") sits before the description text, with a one-line hint under it.
  - "only uncategorized" sits on the counts line over the matches table, which it filters, and select-all sits in that table's header.
  - Queue rows put the date, description and right-aligned amount on a grid, and the picked row is marked with `aria-current`.
  - The queue, the matches table and the rules each show a one-line empty state.
  - A load error shows in the status line with an error border.
- **Theme:** the page is light only.

**Why:** finex checks money to the cent, so the look borrows the convention people already read as "this figure is final". One meaning per colour keeps a red or ready state unmistakable. System fonts keep the app offline, with no font files to license.

## Arithmetic stack on statements

*Where:* `cmd/finex/frontend/src/sums.ts`, `files.ts`, `wallets.ts` · *Updated:* 2026-11-27

A Files card and the Wallets statement detail show a statement's figures as a short schedule:

1. Opening.
2. "In, *n* rows" and "Out, *n* rows".
3. A total, set with a single rule above and a double rule below:
   - **Balanced:** the total is "Closing, as printed".
   - **Off by:** the total is the difference, in the error colour. It follows two working lines: "Closing, from rows", then "Closing, as printed" in muted text.

Go supplies every figure as text, in the `StatementView` fields `In`, `Out`, `InRows`, `OutRows`, `RowsSum` and `OffBy`; the Wallets `StatementDetail` carries `RowsSum` and `OffBy` too, from the same function (`rowsSumOffBy`). The page does no money maths: `sumLines` only picks which lines to show, and skips empty values.

A closing counts as proven only when `RowsSum` is present and equals `Closing`. Without a row sum, the closing is a plain line with no rules. A red file's commit button reads "Commit anyway" (`commitLabel`).

**Why:** the card shows the proof itself, so a statement that doesn't add up says by how much without the user doing sums. Leaving the arithmetic in Go keeps the page untrusted and exact.

## Toasts for errors the user can fix

*Where:* `cmd/finex/frontend/src/toast.ts` · *Updated:* 2026-11-27

A problem the user can fix shows as a toast in the bottom-right corner, with Go's own error message: the first line only, never a stack trace or an "Error:" prefix (`errorText`).

- **Look:** toasts stack, close after 6 seconds or on ×, and use `role="alert"` for errors.
- **Setup:** account-form and category save errors are toasted as-is. Focus stays where it was; the page doesn't guess a field from the message.
- **Files:** a period or date error on a file card focuses the field just changed.
- **Categorize:**
  - Apply is enabled whenever `canApply` allows.
  - If the Category isn't in the user's list, Apply clears the field, focuses it and toasts "'<name>' isn't one of your categories. Pick one from the list, or add it first."
  - Text left in Labels becomes a label on Apply, as typed (an existing spelling wins on a case-only match); a chip's × removes a mistake.
  - An Add to list or Apply error is toasted.
- **Unchanged:** boot errors, the missing-pdftotext banner, and load failures stay inline.

**Why:** a disabled button with no reason leaves the user guessing. The original message is shown unedited, because rewording it, or guessing a field from its text, can point the user at the wrong thing.

## Label chips with suggestions

*Where:* `cmd/finex/frontend/src/chips.ts`, `categorize-state.ts` · *Updated:* 2026-11-27

Categorize's Labels field is a chip field. Enter or a comma turns the text into a chip, and Backspace on an empty input removes the last one. Blanks are ignored, and so are repeats of a chip, ignoring case.

**Suggestions:**
- The suggestion list is an ARIA combobox, built from `App.Labels()`, which lists every label used before. It loads with the screen and again after each Apply.
- `rankSuggestions` orders them: prefix matches, then other matches ignoring case, then near-duplicates. `isNear` treats two labels as near-duplicates when they differ by a plural "s", or by one edit for words of 4 or more letters.

**Committing text:** `resolveLabel` decides:
- Text equal to a known label, ignoring case, takes the known spelling.
- A near-duplicate asks "Use '<known>'?", with Use and Keep mine, so the user decides.

Apply still sends `Labels` as a list of strings. A page without `App.Labels` gets no suggestions.

**Why:** labels typed freehand drift into near-copies ("Home", "Homes"), which split the user's records in Spendee. Suggesting and asking catches that without deciding for the user.

## Match highlighting in Categorize

*Where:* `cmd/finex/frontend/src/categorize.ts` · *Updated:* 2026-11-27

The search row reads "Description [contains | is exactly] [text]" (the mode values are still `contains` and `exact`), with the hint "Finds the rows to update. With Remember as rule, future imports that match get the same category."

**Highlighting:**
- Search results carry `Before`, `Hit` and `After` from `categorize.Span`, which follows the same rules as `ledger.MatchMode.Matches`.
- Each description in the matches table shows the hit in a `<mark>`, built from those strings as text nodes. Without a hit, the description shows plain.
- The mark uses the `--mark` token, and ink and muted text on it are in the contrast test.

**Why:** seeing exactly which part matched shows what a remembered rule will catch on future imports.

## Labels step on Setup

*Where:* `cmd/finex/frontend/src/setup.ts`, `setup-state.ts` · *Updated:* 2026-11-27

The third Setup step lists every label in a table: Label, Rows, Rules, In Spendee (rows already exported) and a Delete button, from `App.LabelUsage()`. With no labels it says "No labels yet. Labels you add on Categorize show here."

**Deleting:**
- Delete opens an in-page confirm row under the label: "Delete '<name>' from <Rows> rows and <Rules> rules?", with Delete and Cancel. Cancel has focus first, and Esc cancels.
- When In Spendee is above 0, the row adds "<n> rows are already in Spendee; change the label there too." Delete still removes it from those rows in finex, so it never comes back as a suggestion.
- Delete calls `App.RemoveLabel(name)`, toasts "Deleted '<name>' from <Rows> rows and <Rules> rules.", naming any rules deleted for having nothing left (`RulesDeleted`) and the rows already in Spendee (`InSpendee`), and reloads the table. A failure is toasted as Go wrote it. An empty name does nothing, and Go checks the label again.
- The step offers no merge.

**Categorize:** `show()` reloads `App.Labels()` each time the screen opens, so a deleted label can't linger in suggestions.

**Why:** a mistyped label ("Homs") otherwise stays in the ledger and in suggestions forever. Counts and the confirm show what a delete touches before it happens, and exported rows can't be changed from here, so the note says so.

## The page is TypeScript, typed from the Go structs

*Where:* `cmd/finex/frontend/src`, `internal/appcore/tsmodels_test.go` · *Updated:* 2026-11-27

The page's modules are strict TypeScript in `src/`, with no `any`. `models.d.ts` holds one interface per `appcore` type that crosses to the page, written by `TestTSModels`: it reflects over the types the bound methods take and return, fails when the committed file differs, and rewrites it with `-update`. Strings, numbers and booleans map directly, slices become `T[]`, and an embedded struct becomes `extends`. Go builds every slice non-nil, so a `T[]` is never null and the page has no `?? []` guard for one; the generator stops on a type it can't map or a `json` tag. `StatementDetail.Problems`, `ExportView.NewCategories` and `InstitutionChoice.Kinds` are built with `append([]T{}, ...)` or `[]T{}` for that reason, and tests assert it. `api.d.ts` is written by hand from `cmd/finex/*.go`: the bound methods with their exact parameters and results, and `EventsOn` and `OnFileDrop` from `window.runtime`. Both `.d.ts` files hold only types, so `tsc` emits nothing for them. Tests are `*.test.ts`, run by `npm test` with Node's type stripping and not type-checked, because the node types aren't a dependency.

**Why:** the page reads Go's field names directly, so a rename or a nil slice would show up only as a broken screen. Generating the types from the structs keeps them from drifting, and the test makes a stale file fail `go test ./...`. The sources avoid enums, namespaces and parameter properties so Node can run them without compiling.


## Wallet view: every statement of one wallet

Clicking a wallet's name on the Wallets screen opens that wallet's view in place of the list (`WalletDetail`, read-only, bound in `cmd/finex/wallets.go`). Go returns `WalletDetailView`: the wallet, its currency, its `State` (the list's state: red, uncategorized, nothing new or ready, from one `walletState` that mirrors `wallets-state.ts`) and a `StatementBlock` per statement, newest first. A block has the file name, the period, `Status` ("red" when the statement is an export blocker, or its rows are off from the closing and it has no acceptance note; "accepted" when `AcceptStatement` stored a note for it, whether it was off or a chain break; else "balanced"), `AcceptNote` (the note `AcceptStatement` stored, else ""), the same figures as `StatementDetail` (both use `statementFigures`, which calls `rowsSumOffBy`) and its rows in statement order. A `TxnRow` has the category, labels and `Exported`, the export batch's date as `YYYY-MM-DD` or "" when the row is not in Spendee. A row whose batch is missing is an error, not a blank. Every slice is non-nil, and a blank or unknown account ID is refused like the other wallet methods.

The page draws a block per statement with `sums.ts`. Two checkboxes ("Only not in Spendee", "Only uncategorized") hide rows through `filterRows`; they never change a figure, and a block whose rows are all hidden says "No rows match the filters." `AcceptStatement` re-checks in Go that the statement is one of the account's current blockers and refuses any other ("Statement <from> to <to> has nothing to accept."), so only a blocker can carry a note. An accepted statement is not a blocker, so its tag reads Accepted (warn colour, not proof green), its stack keeps any Off by total it has, and its note shows under the stack in muted text. Esc or "← Wallets" returns to the list. The export and blocker-detail flows are unchanged.

## Transfers API; pairing runs after every change that can create a candidate

*Where:* `internal/appcore/transfers.go`, `files.go`, `categorize.go`, `wallets.go`, `cmd/finex/transfers.go` · *Updated:* 2026-11-30

`appcore` only orchestrates; `pairing` makes every decision, and Go recomputes the candidates and offers, so the page sends IDs and a pattern only.

**Methods** (each bound in `cmd/finex/transfers.go` as one call, and listed in `api.d.ts`):
- `Transfers()` returns `TransfersView`: the questions, the rows offered to a mirrored wallet, the pairs with an unexported side and the pair rules, each slice non-nil. A row's amount carries its account currency's decimals.
- `ConfirmPair(PairRequest)` pairs a candidate pair. It refuses a zero ID, a `RuleTxnID` that isn't 0, `OutID` or `InID`, and a blank pattern with a `RuleTxnID`, and `pairing.Confirm` re-checks the pair against the candidates it recomputes. A candidate sent to a mirrored wallet takes the mirror's place.
- `MirrorTo(MirrorRequest)` sends a row to a mirrored wallet from its offer and remembers the pattern as a pair rule. A blank wallet is refused like the other wallet methods.
- `NoneOfThese(rowID)` answers a question with "none of these", the choice's name on the Transfers screen.
- `Unpair(id)` and `RemovePairRule(id)`.

`ConfirmPair`, `MirrorTo`, `NoneOfThese`, `Unpair` and `RemovePairRule` return `WriteResult`, whose only field is `Warning`.

**Question note:** `TransferQuestion.Note` is "This looks like the other side of a row you sent to <mirrored wallet>." when a candidate was sent to a mirrored wallet, else "A pair rule sends rows like this to <mirrored wallet>, but a matching row is in a tracked wallet." when a pair rule names one, else "".

**Automatic pairing:** `pairAll` runs `pairing.Auto` (held in `Core.auto`, so a test can swap in a failing run) over the whole ledger after `CommitFile` (after the saved rules), `Apply`, `Unpair` and `RemovePairRule`, since removing a rule can free a row it held back. `ConfirmPair`, `MirrorTo` and `NoneOfThese` run it inside `pairing`. `CommitFile` reports the count in `FileView.Paired` and in its message, "New rows: %d, already stored: %d, categorized by rules: %d, paired as transfers: %d."

**A failed follow-up never undoes the write:** the user's write (the commit, the change, the pair, the unpairing, the rule's removal) stays stored when the `Auto` run after it fails. Wails drops a returned value when an error comes with it, so these calls return a nil error and put the sentence in a `Warning` field: on `FileView`, `ApplyView` and `WriteResult`. The files and categorize screens show a non-empty `Warning` as a toast and keep the result. The sentence says what was saved and that pairing couldn't finish, for example "The pair is saved, but pairing couldn't finish: ...". `CommitFile` joins the rules failure and the pairing failure into one line. An error is returned only when the user's own write failed, and then nothing was written.

**Not yet imported wallets:** `WalletView.MaybeTransfers` and `ExportView.MaybeTransfers` are "" for none, else "1 row could still be a transfer to a wallet you haven't imported yet." or "%d rows could still be transfers to a wallet you haven't imported yet." They are information only and never block a build, a save or a confirm.

**Setup:** a mirrored wallet needs no new method. `SaveAccount` with kind `mirrored`, a free-text institution and no formats or match is validated by the ledger.

**Why:** the page can show stale questions or send IDs it was never offered, so Go re-checks each choice. Pairing runs over the whole ledger after any change, because import order mustn't decide a pair, and a write the user already made shouldn't be lost to a later pairing error.

## Page helpers: `dom.ts`, `count.ts`, `toastError`

*Where:* `cmd/finex/frontend/src/dom.ts`, `count.ts`, `toast.ts` · *Updated:* 2026-11-30

The page has one `el(tag, props, ...children)` in `dom.ts`. Props are assigned as DOM properties (so `onclick` and `textContent` work), except `aria-*`, which use `setAttribute`; a `text` prop sets the text content, and string children become text nodes. `count(n, "row", "rows")` returns "1 row" or "3 rows". `toastError(err)` shows an error toast with the first line of Go's message. Screens use these instead of local copies.

**Why:** `setup.ts` had its own `el`, and the plural and error-toast code was written in each screen. One copy each keeps wording and behaviour the same everywhere.
