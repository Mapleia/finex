# App

## The page is untrusted; `appcore` holds the state

*Where:* `internal/appcore`, `cmd/finex` · *Updated:* 2026-11-27

The page sends IDs and edits only. Go keeps previews and built exports, re-reads the ledger and re-checks before it writes. `appcore` has no Wails import, and each method bound in `cmd/finex` is one call into it. View structs carry no `json` tags, so the page reads fields by their Go names (`state.Error`). Errors reach the page as sentences: first letter capitalised, ending with a full stop.

**Why:** a page can send stale or edited state, such as IDs from an old search or a preview edited to an account that no longer fits. Re-checking in Go makes those harmless. Keeping Wails out of `appcore` lets `go test` cover everything the page calls.

## One mutex around every operation; most methods go through `call`

*Where:* `internal/appcore/appcore.go` · *Updated:* 2026-12-13

Every `Core` method holds one mutex for its whole run, except while a file is read: `AddFiles`, `RetryFile` and the restore read files without it (see "Files load in the background"). When `Boot` couldn't open the ledger, every later method returns `Boot`'s error. `call(c, step, fn)` (and `callErr` for a method returning only an error) takes the mutex, checks the app is ready, runs `fn` and, on error, logs it under `step` and returns the page's sentence with a zero value. A method uses it when it does one operation under one step with the default wording. A method stays explicit when it wraps the error with its own text (`notSaved`), needs a different log step per failure, or runs outside the lock. A refusal that is already a sentence passes through `call` unchanged.

**Why:** the ledger has one writer and one person uses the app, so serialising removes every race (a recategorize against an export confirm) at no cost anyone would notice. Many methods repeated the lock, ready check and log; one helper keeps the lock scope identical, and the exceptions stay visible because they don't use it.

## Data folder

*Where:* `cmd/finex/paths.go` (`chooseDataDir`), `main.go`, `app.go` (`DataFolder`, `OpenDataFolder`), `cmd/finex/frontend/src/settings.ts` · *Updated:* 2026-12-14

The data folder holds `finex.db`, `backups\`, `logs\` (the debug log, off by default) and `webview\`; the WebView2 user data path follows it. At startup `chooseDataDir` reads `HKCU\Software\finex\DataDir`. Only a missing key or value means `%LOCALAPPDATA%\finex`. A recorded value must be non-empty and an absolute path to an existing, writable directory (checked by creating and removing a temp file, `writeProbe`); its trailing backslash is dropped. If it isn't, or the registry can't be read, `main` shows a native error box naming the folder and exits; it never falls back to `%LOCALAPPDATA%`. The box says the ledger is kept in the data folder and asks the user to check the drive or restore the folder. It never suggests reinstalling, because an uninstall deletes the ledger. Settings shows the path and has an "Open data folder" button that opens it in Explorer. The debug-log switch is stored in the ledger's `settings` table, so it survives a restart.

**Why:** the installer lets the user pick where the data lives. Falling back after a bad value would start a second, empty ledger and look like data loss, so the app stops and says which folder is wrong. An empty value carries no choice, so it counts as unset.

## The category list starts empty

*Where:* `internal/appcore` · *Updated:* 2026-11-27

`Boot` seeds no categories. The user builds the list in Settings' Categories section, one text field per category. Exporting can add names the user types on rows.

**Why:** categories differ per person and must match the user's Spendee categories. A seeded list would hold names the user has to delete first.

## Settings › Categories saves renames and removals

*Where:* `internal/appcore/setup.go`, `cmd/finex/frontend/src/categories.ts`, `categories-state.ts` · *Updated:* 2026-12-15

The Categories tab is a usage table like Labels (see "Usage tables on Settings"), one edit at a time. Rename turns the name into an input (Save or Enter saves, Cancel or Escape cancels); Delete opens a confirm row that says "N rows become uncategorized and M rules are deleted. Rows already exported keep their category." from the counts (`deleteCategoryText`; N is Rows minus Exported). An add row at the bottom takes a name (Add or Enter). Each action sends the whole list through `SaveCategories` as `CategoryEdit{Was, Name}` entries (`renameEdits`, `deleteEdits`, `addEdits`): every category unchanged except the renamed one, the deleted one left out so Go removes it, or a new entry with `Was` "". Transfer shows its counts and View but no Rename or Delete. `Core.SaveCategories` runs `ledger.EditCategories` and then the rules and pairing (`pairAll`) in one transaction, because a removal leaves rows uncategorized, so another rule may take them or they may become transfer candidates. Go's status sentence is toasted as it is: `Saved 11 categories. Dining removed: 40 rows uncategorized, 2 rows moved to another rule, 1 row paired as a transfer, 3 rules deleted.` Each part with a count of zero is left out, and a removed category with nothing to report gets no sentence. A failure saves nothing; a refusal keeps its sentence and a storage or pairing failure starts with "Not saved:". Go also refuses a blank or repeated new name, so the page doesn't check them.

**Why:** the page is untrusted, so Go re-derives removals from the stored list and re-checks every name. A rename is its own action, so clearing a field to retype it can't uncategorize rows; Delete is the only way to remove, and it says first what it will change.

## Wallets screen: account form, Edit and Remove

*Where:* `internal/appcore/setup.go`, `cmd/finex/frontend/src/accounts.ts`, `accounts-state.ts`, `wallets.ts` · *Updated:* 2026-12-12

An account's ID is a slug of its wallet name (`RBC Visa` gives `rbc-visa`, then `rbc-visa-2` when taken) and never changes, even when the wallet is renamed. The institution must match the chosen formats: the form's selects offer only matching choices and Go checks again. `Start` is a backfill hint and can change after an export; `Currency` is locked once the account has been exported, has a live pair, or is mirrored and has rows. Go owns that rule: `AccountView.CurrencyLock` is the sentence from `ledger.CurrencyLock`, the check `UpdateAccount` runs, and the page disables Currency and shows the sentence under it when it is non-empty. Every wallet feature lives on the Wallets screen. **Add wallet** above the list opens the account form above the list; Cancel or Save closes it and Save reloads the list. Each list row has an **Edit** button beside Export that opens the same form, filled with that wallet, in that place. A wallet's view has **Edit wallet** and **Remove wallet** beside its heading: Edit opens the same form, filled in, under the header, and Save reopens the view. Removing an unexported wallet deletes its statements and rows after an in-page confirm that says so, and forgets its built export, then returns to the list; an exported wallet can't be removed. An open Add form survives leaving the screen and returning; an Edit form lives in the wallet view and closes with it, so Start over deleting the account being edited can leave nothing stale. Categories and Labels live in Settings.

The "Match (optional)" field takes several comma-separated identifiers (Wise balance ids from the file name, or the last digits of a card or account number). The page only sends the text; Go normalises and validates it and its error is toasted.

**Why:** a stable ID keeps exports and ledger rows pointing at one account. Locking only what stored amounts depend on (`Currency`) leaves the backfill hint editable. Settings held the account list and form beside the wallet list, which doubled the vertical space and put wallet tasks on two screens; one screen now owns them.

## Page visual system

*Where:* `cmd/finex/frontend/styles.css` and the screen stylesheets · *Updated:* 2026-12-15

The page looks like an audited financial statement: each screen is a white sheet with a 2px black rule across its top on a pale grey ground, and the reverse in dark (see "Light and dark theme"). The rules are in `DESIGN.md`.

- **Tokens:** `styles.css` holds every colour as a `:root` token (ground, sheet, ink, muted, line, control, hover, selection, and one colour each for proof, error and warn); screen stylesheets use the tokens and are scoped to their section id. `src/dev/contrast.test.ts` checks each text and background pair, in both themes, at 4.5:1, and control borders and the focus ring at 3:1; a low pair or a missing token fails it.
- **Shared rules:** `styles.css` also holds what screens repeat: the status-tone rules for `.pill[data-status]` and the classes `.hint` (muted), `.sr-only` (text for screen readers only), `.small`, `.empty-line`, `.check` (a label beside its checkbox or switch), `.buttons` and `.spaced` (a button row, with room above), `.group` (a new group on a sheet), `.link-button` and `.row-button` (a button drawn as a link or a plain row), and a global `summary` style. The TypeScript puts the class on the element, so a screen stylesheet holds only layout that is its own. A rule is shared once two places repeat it.
- **Type:** Bahnschrift for headings, tabs, table headers and status tags; Segoe UI Variable Text, with tabular lining figures, for the rest. Both are Windows system fonts, so nothing is bundled. Four `:root` size variables (`--text-h1` 22px, `--text-h2` 15px, `--text-body` 14px, `--text-sm` 12px) are the only font sizes; `--shadow` is the one toast and menu shadow.
- **Colour:** green is for proof only (Balanced, Committed, ready). Each status tag names its state in words and the colour repeats it.
- **Layout:** each panel has one solid ink primary button, others outlined; focus is a 2px ink outline; tabs follow the workflow (Files, Transfers, Categorize, Wallets, Settings) and the app opens on Wallets.
- **Lists:** each list shows a one-line empty state, and a Categorize load error shows in the status line with an error border.

**Why:** finex checks money to the cent, so the look borrows a convention people already read as "this figure is final". One meaning per colour keeps a red or ready state unmistakable. System fonts keep the app offline with no font files to license. Fixed type steps and shared classes keep a new screen from adding its own sizes and copies; a colour theme only has to change the colour tokens.

## Light and dark theme

*Where:* `cmd/finex/frontend/styles.css`, `src/theme.ts`, `cmd/finex/theme.go` · *Updated:* 2026-12-15

Each colour token is `light-dark(light, dark)`, and `color-scheme` on `:root` picks the side: it follows Windows unless `data-theme` is `light` or `dark`. The choice is in Settings › App › Appearance, "Same as Windows" by default, and is stored in the page's `localStorage`, in the webview folder. A one-line script in `index.html`'s head applies it before the first paint. `applyTheme` also sets the title bar through the Wails runtime. Until the page draws, the window has the ground colour of Windows' own theme (`windowGround`); `TestWindowGround` keeps it equal to `styles.css`.

**Why:** one line per colour keeps the two themes from drifting apart. The choice is about this window, not the ledger, so Go has no need of it and Start over keeps it. `light-dark()` needs WebView2 123 (2024) or newer, which Windows updates by itself.

## One spacing scale and content width

*Where:* `cmd/finex/frontend/styles.css` (`:root`), every screen stylesheet, `wallets.ts`, `src/dev/scale.test.ts` · *Updated:* 2026-12-15

Spacing was about 15 distinct values, and each screen picked its own section gap, heading gap and right edge. Now every margin, padding and gap uses a `:root` variable, and `src/dev/scale.test.ts` fails on a raw px in a spacing or font declaration outside `:root` (borders, radii, layout sizes and line heights are exempt). `:root` holds `--space-1` to `--space-4` (4, 8, 12, 16px), `--space-section` (24px, between groups on every screen) and `--measure` (1000px). A sheet always spans the window; Transfers, the wallet view and the wide tables (Wallets list) cap their content at `--measure`, so the right edge is the same on every screen. Only Categorize's panes use the full width.

- **Edges:** a table's first and last cell have no side padding, so static text sits on the heading's edge; rows with a hover or selection fill (queue rows, Transfers candidates) keep an 8px inset.
- **No reserved space:** an empty error line (`.wallets-error`) takes no height, and the Files reading line has no browser margin, so neither moves the content below it.
- **Categorize scroll boxes** are viewport-relative, so a tall window uses its height and a short one doesn't scroll the page and the list at once.
- **Wallets:** a red wallet's blocker link keeps its wallet's hairline below it, and an empty list is one muted line with no header (DESIGN.md's empty-list rule). The wallet view's table runs Date, Description, Category · Labels, Exported, Amount, Edit. The Edit column has a fixed width (`--edit-col`), and the arithmetic stack and acceptance note are inset by it, so their right edge is the Amount column's.
- **The Wallets account form** keeps its stacked layout; moving it to the form grid is undecided.

**Why:** one cadence means a section starts the same distance from what's above it on every screen, and one measure keeps lines readable and the edge from jumping between screens. The fixed Edit width makes the stack's inset one variable instead of a guess.

## Arithmetic stack on statements

*Where:* `cmd/finex/frontend/src/sums.ts`, `files.ts`, `wallets.ts` · *Updated:* 2026-11-27

A Files card and the Wallets statement detail show a statement as a short schedule: Opening, In, Out, then a ruled total. When balanced the total is "Closing, as printed"; when not it is "Off by", the difference in the error colour, after "Closing, from rows" and "Closing, as printed" working lines.

Go supplies every figure as text (`RowsSum` and `OffBy` come from `statementFigures`); the page does no money maths, and `sumLines` only picks which lines to show. A closing counts as proven only when `RowsSum` is present and equals `Closing`. A red file's commit button reads "Commit anyway".

**Why:** the card shows the proof itself, so a statement that doesn't add up says by how much without the user doing sums. Leaving the arithmetic in Go keeps the page untrusted and exact.

## A committed card shows only its own file

*Where:* `cmd/finex/frontend/src/files.ts`, `files-state.ts` · *Updated:* 2026-12-02

A committed file has no Message. Its card shows only what belongs to that file, as plain text: ` · N already stored` is appended to the statement's `Rows: N` line when above zero (a file with several statements shows `N already stored` on a line under them, since `AlreadyKnown` is per file). New rows are not shown, since Rows minus stored gives them. `Categorized` and `Paired` count rows across the whole ledger, not this file, so they leave the card: after a successful commit the page shows one toast such as "4 rows categorized, 2 pairs made", dropping a zero part and showing nothing when both are zero. `commitText` words both.

**Why:** the one-line sentence repeated the row count, and ledger-wide counts read as if they described the file.

## Toasts for errors the user can fix

*Where:* `cmd/finex/frontend/src/toast.ts` · *Updated:* 2026-12-03

A problem the user can fix shows as a toast in the bottom-right corner with Go's own message, first line only, never a stack trace or an "Error:" prefix (`errorText`). Errors use `role="alert"`; how toasts stack and close is in "Toasts are a stack of cards". `toastError(err)` is the one way screens show an error toast. Start over shows its `Warning`, when set, as an error toast.

- Settings, Wallets account-form and Categorize errors are toasted as-is; focus stays put and the page doesn't guess a field from the message. A period or date error on a Files card focuses the field just changed.
- Categorize enables Apply whenever `canApply` allows; a Category not in the user's list is cleared, focused and toasted. Text left in Labels becomes a label on Apply as typed (an existing spelling wins on a case-only match).
- Boot errors, the missing-pdftotext banner and load failures stay inline.

**Why:** a disabled button with no reason leaves the user guessing. Go's message is shown unedited, because rewording it or guessing a field from its text can point the user at the wrong thing.

## Page helpers: `dom.ts`, `count.ts`, `confirm.ts`

*Where:* `cmd/finex/frontend/src/dom.ts`, `count.ts`, `confirm.ts` · *Updated:* 2026-12-15

The page has one `el(tag, props, ...children)`. Props are assigned as DOM properties (so `onclick` works), except `aria-*`, which use `setAttribute`; the `text` prop sets text content (the type refuses `textContent`, so every screen spells it the same way) and string children become text nodes. `headRow(cols)` is the table head the screens share (Amount right-aligned). `count(n, "row", "rows")` returns "1 row" or "3 rows".

`confirmBox` is the one in-page confirm, used by Unpair, a wallet's removal, Settings' label deletion and Categorize's offer to remove covered rules. It builds a hidden `role="group"` box (class `confirm-box`; a caller adds its own class to `box`) holding the question, a confirming button and a dismissing button, "Cancel" unless the caller's `cancel` names it (the covered-rules offer says "Keep"). The caller wires its opener's click to `open`, which shows the box (or its `host`, such as a table row), can hide the opener while open, sets the opener's `aria-expanded` and focuses the dismissing button. That button and Escape close it and focus the opener; the confirming button runs `onConfirm`, which closes the box or re-renders. `close(false)` closes without moving focus, for a screen being left.

**Why:** the old setup screen had its own `el` and each screen its own plural code and confirm. One copy each keeps wording, focus and keyboard behaviour the same everywhere.

## Label chips and the Category field share one suggestion list

*Where:* `cmd/finex/frontend/src/chips.ts`, `categorize-state.ts`, `categorize.ts`, `recent.ts`, `wallets.ts` · *Updated:* 2026-12-12

Categorize's Category and Labels fields, and the Wallets row Edit's, look and work the same: the same box, and the same suggestion list (`suggestions` in `chips.ts`, an ARIA combobox with ↑/↓, Enter, Escape and click). Category is a `pickField`, which holds one value. Both fields open their list on focus: a blank field lists every option (labels not yet chosen), and typed text is ranked by `rankSuggestions`. Recently used options come first, within each group (`suggest`, `byRecent`). `recent.ts` keeps the 50 categories and 50 labels most recently applied, newest first, in the WebView's localStorage (under the data folder's `webview\`). A successful Apply, or a Save in a wallet row Edit, moves what it set to the front. The order is display only: Go never reads it, and Start over leaves it. Picking fills the field, and "Add to list" still adds a new category. No field uses a native `<datalist>`, whose dropdown WebView2 draws in its own style.

Each field has a × at its right edge that empties it in one click: Category's text, or every label chip plus any typed text. Focus stays in the field and its full suggestion list opens at once, so the next pick is one more click. It shows only while the field holds something; CSS decides that (`:placeholder-shown`, `:has(.chip)`), so it stays right when code empties the field. That's why `pickField` always sets a placeholder ("Pick a category", or "Uncategorized" on the wallet row Edit). Labels is a `chipField` that ignores blanks and case-insensitive repeats. Its suggestions are the names from `App.LabelUsage()` (every label used before, reloaded after each Apply). `rankSuggestions` orders prefix matches, then other matches ignoring case, then near-duplicates; `isNear` means differing by a plural "s", or by one edit for words of 4 or more letters. On commit, `resolveLabel` gives text equal to a known label (ignoring case) the known spelling, and asks "Use '<known>'?" for a near-duplicate.

**Why:** labels typed freehand drift into near-copies ("Home", "Homes") that split the user's records in Spendee. Suggesting and asking catches that without deciding for the user. The user asked for Category to match Labels, which it didn't with the native dropdown. Recency first makes runs of the same category ("Food" after "Food") one click.

## Match highlighting in Categorize

*Where:* `cmd/finex/frontend/src/categorize.ts` · *Updated:* 2026-11-27

Search results carry `Before`, `Hit` and `After` from `categorize.Span`, which follows the same rules as `ledger.MatchMode.Matches`. The matches table shows the hit in a `<mark>` built from those strings as text nodes (plain when there is no hit), coloured with the `--mark` token, whose contrast is tested.

**Why:** seeing which part matched shows what a remembered rule will catch on future imports.

## Usage tables on Settings

*Where:* `cmd/finex/frontend/src/categories.ts`, `usage-table.ts`, `categories-state.ts` · *Updated:* 2026-12-15

The Categories and Labels tabs are one table (`usageTable` in `usage-table.ts`): name, Rows, Rules, Exported and the row's buttons, from `App.CategoryUsage()` (list order, every category, including those with no rows) and `App.LabelUsage()` (sorted ignoring case). Each row has **View**, named "View rows with category X" or "View rows with label X", which calls `App.RowsWith(kind, name)` and shows the rows in a modal `infoDialog` titled "X: 214 rows": Date, Wallet, Description, Amount, the other of Labels and Category, and Exported (the batch's date, or blank), newest first, read-only, in a body that scrolls. A category's Delete is described under "Settings › Categories saves renames and removals". A label's Delete opens an in-page confirm row (Cancel focused first, Esc cancels) that says how many rows and rules it touches and, when any rows are exported, that the label must be changed in the app too. Confirming calls `App.RemoveLabel(name)` and toasts the result, naming rules deleted for having nothing left and exported rows. Delete still removes the label from exported rows in finex so it never returns as a suggestion. An empty name does nothing and Go re-checks the label. There is no merge. Categorize reloads `App.LabelUsage()` each time it opens so a deleted label can't linger in suggestions.

**Why:** a mistyped label ("Homs") otherwise stays in the ledger and suggestions forever, and a category list edited as a block hid what each change did. The counts and confirm show what a delete touches first, and exported rows can't be changed from here, so the note says so. View answers "what is in this?" before the user deletes or renames it. One table helper keeps the two tabs the same.

## The page is TypeScript, typed from the Go structs

*Where:* `cmd/finex/frontend/src`, `internal/appcore/tsmodels_test.go` · *Updated:* 2026-11-27

The page's modules are strict TypeScript with no `any`. `models.d.ts` holds one interface per `appcore` type crossing to the page, written by `TestTSModels`, which reflects over the bound methods' types, fails when the committed file differs and rewrites it with `-update`; it stops on a type it can't map or a `json` tag. Go builds every slice non-nil (`append([]T{}, ...)`, `[]T{}`; tests assert it), so a `T[]` is never null and the page has no `?? []` guard. `api.d.ts` is written by hand from `cmd/finex/*.go`: the bound methods with exact parameters and results, and `EventsOn` and `OnFileDrop` from `window.runtime`. Tests are `*.test.ts`, run by `npm test` with Node's type stripping and not type-checked, because the node types aren't a dependency, so sources avoid enums, namespaces and parameter properties.

**Why:** the page reads Go's field names directly, so a rename or a nil slice would show up only as a broken screen. Generating the types keeps them from drifting, and the test makes a stale file fail `go test ./...`.

## Wallet view: every statement of one wallet

*Where:* `internal/appcore/wallets.go`, `cmd/finex/wallets.go`, `cmd/finex/frontend/src/wallets.ts`, `wallets-state.ts` · *Updated:* 2026-12-15

Clicking a wallet's name opens `WalletDetail`, read-only: the wallet, its currency, its `StartingAmount` (`export.StartingAmount`; "" when unknown), its `State` (the same `WalletView.State` the list shows, set by Go's `walletState`; the page only maps it to a label) and a `StatementBlock` per statement, newest first. A block has the file name, period, figures (as in `StatementDetail`), rows in statement order, `AcceptNote`, and a `Status`: "red" when the statement is an export blocker, or its rows are off from the closing and it has no acceptance note; "accepted" when `AcceptStatement` stored a note, whether it was off or a chain break; else "balanced". A `TxnRow`'s `Exported` is the batch's date or "" when not exported; a row whose batch is missing is an error, not a blank. A blank or unknown account ID is refused like the other wallet methods.

The page's two row filters ("Only not exported", "Only uncategorized") hide rows through `filterRows` and never change a figure. `AcceptStatement` re-checks in Go that the statement is one of the account's current blockers and refuses any other, so only a blocker carries a note. An accepted statement isn't a blocker; its tag is Accepted (warn colour, not proof green), its stack keeps any Off by total, and its note shows under the stack.

With statements in more than one year, the blocks sit under year tabs (`sideTabs`, horizontal), newest year first, each labelled "2026 (12)". A statement belongs to the year of its From date, so one that runs over New Year is in the year it starts (`groupByYear`). A year holding any red statement gets a "!" and the accessible name "has problems". The tab to open is the remembered year of that wallet (module state, while the app runs) if it still exists, else the newest year with a red statement, else the newest (`defaultYear`); an edit's reload keeps it. Only the picked year's blocks are drawn, on first pick. The row filters apply within the year, and a year with no matching rows keeps each block's "No rows match the filters." With one year there are no tabs.

The view is the wallet's header (its state pill beside the name), then Backfill and Statements, each a `.rule-section` (thick rule, full page width). One toolbar line sits right above the statements, under the year tabs: the row filters on the left and, when any statement is red, **Next problem (N)** on the right. Each press goes to the next red statement (`nextProblem`), opening its year and focusing its heading, and wraps at the end. A statement's status pill leads its heading, and every second statement has a tinted background.

**Why:** filters and a jump act on the list, so they sit on it, not between it and the Backfill table; one left edge and one rule style keep the sections readable as sections. A pill far from its name reads as belonging to nothing. About seven years of monthly statements is too long to scroll, and the year a problem sits in shouldn't be hidden: red years are marked and the first open goes to the newest one. A statement counts in the year it starts.

## Wallet view: the wallet's balance

*Where:* `internal/appcore/wallets.go` (`walletBalance`), `cmd/finex/frontend/src/wallets-state.ts` (`balanceText`) · *Updated:* 2026-12-15

Under its name the wallet view shows `Balance`: `export.BalanceStart` plus every stored row, dated by the To of the statement that ends last, and compared with the closing that statement gives. Of several statements ending that day, it compares with one that disagrees if any does. It says how far off it is when they differ: in the error colour, or in the hint colour once nothing blocks the wallet (`WalletBalance.Accepted`), which means the user accepted the gap. With no known starting amount there is no line; with no closing there is no comparison. Investment and mirrored wallets say "Net contributions".

`BalanceStart` is the starting amount until the first export. After it, it is worked out again from the statements since that export's anchor, because an older statement stored between saving and confirming the export adds rows the recorded amount already counts.

**Why:** summing the rows gives what the budgeting app will show after every import, and comparing it with the newest statement shows missing or wrong rows anywhere in the wallet, which copying the last closing would hide. Investment wallets have no market value in their statements, so the figure mustn't be read as one. An accepted gap stays in the text, since the budgeting app will show the same figure.

## Wallet view: Remove a statement's file

*Where:* `internal/appcore/wallets.go` (`RemoveFile`), `cmd/finex/frontend/src/wallets.ts` · *Updated:* 2026-12-15

Each statement band has a Remove button, beside Open statement (see the statement folder entry below), which asks in a `confirmDialog` and then calls `RemoveFile` with the band's `FileSHA`. `appcore` first writes `backups\finex-before-remove-file-<timestamp>.db` and stops if that fails. `ledger.RemoveFile`, the rules and pairing then run in one transaction. Every built export that isn't saved is dropped; a saved one stays, so it can still be confirmed. The toast shows the counts Go returns.

The confirm's counts (`FileStatements`, `FileRows`) are for the band's own file, found by SHA and covering every wallet the file touches. A mirrored wallet's band has an empty `FileSHA` and no button.

**Why:** a ledger can hold two copies of a statement with one file name and period, and only the row counts tell them apart. Saved exports stay because the user may already have imported them; their rows are held, so the ledger refuses to remove a file that has any.

## Transfers API; pairing runs after every change that can create a candidate

*Where:* `internal/appcore/transfers.go`, `files.go`, `categorize.go`, `wallets.go`, `setup.go`, `cmd/finex/transfers.go` · *Updated:* 2026-12-12

`appcore` only orchestrates; `pairing` makes every decision, and Go recomputes the candidates and offers, so the page sends IDs and a pattern only. Methods, each bound as one call and listed in `api.d.ts`:

- `Transfers()` returns `TransfersView`: the questions, the rows offered to a mirrored wallet, the unpaired `Transfer` rows (`UnpairedTransfer`: the row, its labels for "Not a transfer", and its candidates; see `transfers.md`), the pairs with an unexported side and the pair rules. A row's amount uses its account currency's decimals, and `TransferSide.Out` is true for the side money leaves (the negative amount), so the page never reads the sign from the text. `PairView.Refusal` is the sentence `Unpair` would refuse with, or "" when `Unpair` is allowed; it comes from `Ledger.UnpairRefusal`, the same check `Unpair` runs.
- `ConfirmPair(PairRequest)` refuses a zero ID, a `RuleTxnID` that isn't 0, `OutID` or `InID`, and a blank pattern with a `RuleTxnID`; `pairing.Confirm` re-checks the pair against the candidates it recomputes. A candidate sent to a mirrored wallet takes the mirror's place.
- `MirrorTo(MirrorRequest)` sends a row to a mirrored wallet from its offer. A blank wallet is refused. With `Remember` set it also saves `Pattern` as a pair rule, and a blank pattern is refused; without it no rule is saved and `Pattern` is ignored, so the row is sent once and later rows like it are not sent by themselves.
- `NoneOfThese(rowID)` answers a question with "none of these". `Unpair(id)` and `RemovePairRule(id)`.

The writes return only an error. `TransferQuestion.Note` says when a candidate was sent to a mirrored wallet, or when a pair rule names one though a matching row is in a tracked wallet. `WalletView.MaybeTransfers` and `ExportView.MaybeTransfers` are a sentence counting rows that could still be transfers to a wallet not yet imported, or ""; they are information only and never block a build, save or confirm. The export panel shows `ExportView.MaybeTransfers`, when not empty, as a muted line above Save file. A mirrored wallet needs no setup method: `SaveAccount` with kind `mirrored`, a free-text institution and no formats or match is validated by the ledger.

**Automatic pairing:** `pairAll` runs `pairing.Auto` (held in `Core.auto`, with the parser IDs whose `SharedIDs` is set, so a test can swap in a failing run) over the whole ledger after every write that can change a candidate: `CommitFile` (after the saved rules), `Apply`, `ConfirmPair`, `MirrorTo`, `NoneOfThese`, `Unpair`, `RemovePairRule` (removing a rule can free a row it held back), `RemoveAccount` (the other side of a removed row may have one candidate left), `SaveAccount` when it changes `Currency` or `Kind`, `SaveExport` once its rows are held and `ConfirmExport` once they are exported. `BuildExport` forgetting a saved build releases its held rows without a run; the next of those writes pairs them. `pairedWrite` holds the shared steps (lock, ready check, the write and `pairAll` in one transaction) for the five transfer writes; the others call `atomic` themselves. `CommitFile` returns the count in `FileView.Paired`.

**All or nothing:** the user's write and every step after it run in one SQL transaction (`Core.atomic`, over `ledger.Atomic`), so they are all stored or none is. While it runs, `c.led` is the transaction's ledger, so every helper joins it without a second connection. A refusal of the user's own write keeps its wording. Any other failure rolls everything back and returns an error that starts `Not saved: <step>: ` followed by the cause as Go wrote it: a failed later step (`Not saved: pairing couldn't finish: ...`), a database failure in the user's own write (`ledger.IsStorageError`, step "the change couldn't be stored") or a failed commit. `atomic` does this in one place. `CommitFile` stores the file's statements, runs the saved rules and pairs in one transaction, so a failed rules run or pairing leaves the file ready to commit again. `ConfirmExport` backs up first, since `VACUUM INTO` can't run inside a transaction, then records the batch, adds the new categories, resets the held rows and pairs in one transaction; on failure the build stays saved and Confirm can be retried. `SaveExport` writes the CSV to a temp file beside the target, then holds the rows, pairs and renames the temp file into place in the transaction, the rename last: a failed rename rolls the hold back, and a file already at the target is moved aside first, and a failed commit removes the new file and puts the old one back (a successful one deletes it). The in-memory state (a build marked saved, a forgotten build) is put back on failure. Start over is the one exception: it deletes the database file, which no transaction can undo, so a failure after that is its `Warning`.

**Saved exports hold their rows:** `SaveExport` returns whether the file was written (false when the dialog was cancelled) and marks the rows of every saved, unconfirmed build with `ledger.Hold`, and `BuildExport` and `ConfirmExport` reset the marks after they forget a build. `RemoveAccount` forgets the account's build, and `holdSaved` forgets any saved build with a row no longer stored before it calls `Hold`, so a stale build can't fail every later export. Pairing leaves a held row as it is in the saved file. `TransferSide.Held` marks a side held and in no batch; the Transfers screen tags it "Saved export".

**Why:** the page can show stale questions or send IDs it was never offered, so Go re-checks each choice. Pairing runs over the whole ledger after any change because import order mustn't decide a pair. All or nothing, because a write left half-done (a pair saved but not the pairing it unlocks, an export recorded without its categories) is a state the user never chose and can't see; with a rollback the screen still shows what is stored and the same action can be retried. The temp file and the rename-last order exist because a file write can't join the transaction.

## Transfers screen: Out and In side by side

*Where:* `cmd/finex/frontend/src/transfers.ts`, `transfers-state.ts`, `transfers.css`, `index.html`, `docs/superpowers/mockups/transfers-option-d.html` · *Updated:* 2026-12-02

One grid (Out, How, In, action) is shared by every line, so a pair reads across; under 640px the columns stack Out, How, In. `index.html` links `transfers.css`, and `page.test.ts` fails when any `*.css` in the frontend folder isn't linked. A side's column comes from Go's `TransferSide.Out`, not from the amount text.

A question's candidates are radio rows on the other side, one Pair button acts on the pick, and "None of these" calls `NoneOfThese`. A candidate that was a row sent to a mirrored wallet shows "Sent to <wallet>" in its meta line (`MirrorWallet`), beside the question's `Note`. `answer` builds the request in the state module: a pick that isn't one of the question's rows is the same "Pick the row it pairs with." toast as no pick. The Remember box decides whether a rule is saved, for a pair and for Send alike: ticked, the request carries the pattern (`RuleTxnID` for a pair, `Remember` for a send); unticked, it carries no pattern and Go saves no rule. Offers hold the Send form in a dashed slot with its own Remember box, ticked by default only when the row has a description, since a blank pattern can't be saved; unticked, `sendRequest` sends no pattern and Go saves no rule; "Waiting for the other side" is hidden when no mirrored wallet appears in the offers or a `SendTo`.

Each pair shows Unpair, or `PairView.Refusal` in its place when Go says Unpair would be refused; the page decides nothing about which side is the mirrored row. Unpair opens the shared in-page confirm. Every write goes through `runWrite`: the view is reloaded after it; a failed write, which saved nothing, reloads the view first and then toasts the error, so a question made stale by another change disappears instead of failing again.

**Why:** option D keeps In next to Out, so the user sees the whole transfer on one line. Go owns every rule the page would otherwise guess (which side leaves, which pair can be undone), so the page can't disagree with it, and the reload after a refusal puts the screen back in step with what Go holds.

## Settings tab and tab order

*Where:* `cmd/finex/frontend/src/settings.ts`, `settings-state.ts`, `categories.ts`, `side-tabs.ts`, `settings.css`, `index.html`, `app.ts` · *Updated:* 2026-12-15

The tabs run Files, Transfers, Categorize, Wallets, Settings, and the app opens on Wallets. Settings has its own vertical tabs (`sideTabs`, `side-tabs.ts`): Categories, Labels, Export (Budgeting app, then Reset export history), App (Files, Tips, Data folder, Debug log) and Start over, alone. It opens on Categories and keeps the last tab chosen while the app runs (module state, never stored); under 640px the tab column becomes a row above the panel. The page has no footer. `categories.ts` renders the Categories and Labels usage tables into the two sections `settings.ts` builds, and `settings.ts` calls its `show` each time the screen opens, so both lists reload from Go. `show` also re-reads the switches from `Boot()`, so they follow Go's saved values. Start over keeps the debug log and turns the Files switch off. The switch is a native checkbox with `role="switch"` styled in `settings.css`, with the text "On" or "Off" beside it so the state never rests on colour; a failed save flips it back and toasts.

Start over is a red button (`.danger`) that asks in a modal `confirmDialog` (never `window.confirm`), with Cancel focused first; Cancel and Escape close it and focus Start over again, and leaving the screen closes it without moving focus. The question names the backup folder from `BackupDir` and the file pattern `finex-reset-<date and time>.db`, which is the name Go gives the copy, joined to the folder with one backslash (`settings-state.test.ts` pins the text, and `internal/repocheck` fails on a form feed escape in source). On success a toast shows the backup's path and the page returns to Wallets; on failure an error toast shows Go's text and the dialog stays open. Reset export history asks in the same dialog.

**Why:** the reset is irreversible, so the confirm says where the copy goes before the user commits, and a modal with a red button stops it from being missed or clicked past. Wallets is where a new ledger starts (Add wallet), so the page opens and returns there. Settings grew past one scroll, and its groups differ in how often they are touched, so each tab holds one kind. Start over sits alone on its own tab so nothing near it is clicked by mistake.

## Side tabs and the confirm dialog

*Where:* `cmd/finex/frontend/src/side-tabs.ts`, `confirm.ts`, `styles.css` · *Updated:* 2026-12-15

`sideTabs(key, label, tabs)` builds a tab set from `{id, label, panel}` entries: `.side-tabs`, a `role="tablist"` column (`aria-orientation="vertical"`) of `role="tab"` buttons and the panels (`role="tabpanel"`, `aria-labelledby`), of which only the selected one is shown. It follows the ARIA tab pattern: roving tabindex, Up/Down (also Left/Right, for the narrow row) and Home/End move the selection and focus, wrapping at the ends, and click, Enter and Space select. A module map keeps each `key`'s last tab, so a tab set made again opens on it. Options: `horizontal` makes a row (`.side-tabs-row`, `aria-orientation="horizontal"`) moved by Left/Right only, so Up/Down keep scrolling; `initial` opens on a given tab instead of the remembered one; `onPick(id)` runs on every pick, the first included, so a caller can draw a panel lazily. A tab's `mark` adds a red "!" (hidden from screen readers) and puts the mark text in the button's `aria-label`; `lastTab(key)` reads the remembered tab.

`confirmDialog(options)` (in `confirm.ts`, same options as `confirmBox` minus `host` and `hideOpener`) builds a native `<dialog class="dialog">` opened with `showModal()`: `label` is its titled `h2`, the confirm button is red (`button.danger`, `--on-ink` on `--error`, hover `--error-hover`) and Cancel has focus. The browser's `close` event, from Escape, Cancel or `close()`, returns focus to the opener; `close(false)` skips that. `confirmBox` stays for confirms that belong to a row. `infoDialog({label, opener, body})` is the same modal for reading: class `dialog wide`, the body in a scrolling `.dialog-scroll`, and Close as the only button, focused first. Both are built by one private `modal` in `confirm.ts`.

**Why:** a destructive action that wipes the ledger or export history deserves a modal that takes focus and blocks the page, which the in-page box doesn't. Both helpers are generic so another screen can reuse them. The native `<dialog>` gives focus trapping and Escape for free.

## Wallets: mark an account as mirrored

*Where:* `cmd/finex/frontend/src/accounts.ts`, `accounts-state.ts` · *Updated:* 2026-11-30

The account form has a "No statements (mirrored)" checkbox. Checked, the form sets Kind to `mirrored`, turns Institution into free text, and hides Formats and Match; `formFor` clears both. Unchecking resets Kind and keeps Institution only if it names a supported institution. The page does not re-check what `SaveAccount` enforces (no Formats on a mirrored account); Go's error shows as a toast.

**Why:** a mirrored account has no statements, so a parser choice has no meaning there and an institution list would not cover a cash jar or a friend's wallet.

## Start over

*Where:* `internal/appcore/settings.go`, `internal/ledger/backup.go`, `cmd/finex/settings.go` · *Updated:* 2026-12-15

`Core.StartOver` empties the ledger: accounts, categories, files, statements, rows, rules, dismissed rule suggestions, pairs and export history, the statement folder with its switch and remembered files, plus the files screen's pending list and the built exports held in memory. It keeps the debug-log setting, which it reads before the reset and writes back after, so the switch doesn't change behind the user's back. If the looks at the statement folder never started because the stored list couldn't be read, they start now. It returns `StartOverResult`: the backup's path, and a `Warning` when the ledger was emptied but the debug-log setting couldn't be written back. It is the only write with a `Warning`: deleting `finex.db` can't be rolled back like the other writes, so the reset stands and the warning says what is missing. The page toasts the path, then any warning. `Core.BackupDir` gives the folder for the confirm text.

The backup comes first. `Ledger.BackupReset` copies the database with `VACUUM INTO` to `backups\finex-reset-YYYYMMDD-HHMMSS.db` (UTC; a second one in the same second gets a `-001` suffix), then opens the copy, runs SQLite's `PRAGMA quick_check` over it and reads its accounts. If the copy can't be made or fails a check, the file is removed, the error is returned and nothing else has happened. Only then does `StartOver` close the ledger, delete `finex.db` (then `-wal` and `-shm` when present) and open a fresh one at the current schema version. If deleting `finex.db` fails, the ledger is reopened with its data intact and the backup stays. Once `finex.db` is deleted, the pending files and built exports are cleared whatever happens next, since they describe accounts that no longer exist. If the ledger can't be reopened after a failure, no database handle is kept and every screen shows that error, as after a failed boot.

The reset backup is not an export backup. The keep-newest-20 pruning matches only `finex-<timestamp>.db`, so `finex-reset-` files are never deleted by the app.

**Why:** the reset is irreversible, so a verified copy must exist before the first deletion. A separate name keeps a later run of export backups from pruning the only copy of a ledger the user emptied.

## Export format, spreadsheet export and reset

*Where:* `internal/appcore/settings.go`, `internal/appcore/wallets.go`, `cmd/finex/settings.go`, `cmd/finex/wallets.go` · *Updated:* 2026-12-15

The export format is one setting for the whole app: `export_format` holds an `export.Format` ID, and a missing value means Spendee. `Core.ExportSettings` returns the stored ID and every format (`ID`, `Name`); `Core.SetExportFormat` refuses an ID `export.FormatByID` doesn't know and leaves the stored value alone. A stored ID no format has is returned by `ExportSettings` as it is, so Settings can show it and offer the known formats; every build errors naming it, never a silent fallback to Spendee. `BuildExport` builds in the chosen format and fills `ExportView` with its `App` (the format's name), `Categories` (whether new categories matter) and `Steps`, the format's import steps with the wallet's name filled in. A saved build is compared with a fresh one at save time, so changing the format between build and save fails as "the ledger changed" and the page builds again.

`Core.SaveSheet` writes the spreadsheet of every wallet (`export.Sheet`) to the path the dialog returns, named `finex YYYY-MM-DD.csv` from the clock. It writes a temp file beside the path (`writeTemp`, shared with `SaveExport`) and renames it, so a failure leaves any file already there alone. It reads the ledger and changes nothing in it, and keeps any built export as it is. An empty ledger returns `Nothing to export.` before the dialog opens, and again, with no file written, when the ledger was emptied while the dialog was open. The dialog code for `SaveExport` and `SaveSheet` is one helper in `cmd/finex/wallets.go`.

`Core.ResetExports` backs up with `Ledger.BackupExportReset`, refuses if that fails, calls `Ledger.ResetExports`, drops the built and saved exports and returns the backup's path. The ledger reset and `pairAll` run in one transaction, so the reopened rows get the current rules and pairing before the next build, not the categories and pairs they were exported with. The page reloads what it shows after the call; no event is emitted, since `ConfirmExport` emits none either.

**Why:** the format is the user's one choice about the app they budget in, so it is global and Go-checked; the page only sends an ID. The sheet is not an export batch, so it can be saved any time and as often as wanted. Dropping the kept exports on reset means a file built before the reset can't be confirmed after it.

## Page: budgeting app, spreadsheet button, reset, exported wording

*Where:* `cmd/finex/frontend/src/settings.ts`, `settings-state.ts`, `wallets.ts`, `wallets-state.ts`, `categories-state.ts` · *Updated:* 2026-12-15

Settings has a "Budgeting app" select filled from `ExportSettings`; a stored ID no format has shows as a disabled "Unknown format: <id>" option until a real one is picked; changing it calls `SetExportFormat`, and a refusal shows Go's raw text in a toast and puts the saved choice back. "Reset export history" opens the in-page confirm with the four effects and the backup folder, then calls `ResetExports`, toasts the backup path and reloads the label table; other screens reload when opened. The Wallets screen has "Export all for a spreadsheet", which calls `SaveSheet` (a cancelled dialog does nothing; errors, including "Nothing to export.", show raw).

The import steps come from the format (`ExportView.Steps`); `exportSteps` adds only the generic first step (upload the file) and last (come back and confirm). Text that names the app comes from `ExportView.App`, built by `importText` in `wallets-state.ts`: the confirm button, the starting-amount line, and the new-categories warning, which shows only when `Categories` is set and names exist. Everything else says "exported": the row filter, the wallet table column, the row lock, the Labels column and note, the Transfers side. No page string names Spendee.

**Why:** the app is a setting, so fixed names would be wrong for YNAB; "exported" is true for every format. Reset reloads only the Settings table because every other screen already loads on open.

## Retry a failed file

*Where:* `internal/appcore/files.go`, `zipfiles.go`, `cmd/finex/frontend/src/files.ts`, `files-state.ts` · *Updated:* 2026-12-03

Every view `AddFiles` keeps has an `ID`, handed out by the Core and unique within a run; after a restart, new IDs continue after the highest stored one. A view Go doesn't keep has none, isn't stored, and the page offers only Dismiss: a dropped repeat of a listed file, a file dropped while the same source is still being restored or retried, and every file dropped before `Boot`, which would otherwise take an ID a restored entry still holds. An `error` entry is stored too, with its `source` (path, plus the entry name for a zip entry), so an unreadable path, a bad zip or a failed parse stays in the list. `DiscardFile` takes the ID, since an entry that was never read has no SHA; `entry(sha)` and `entryByID` match nothing for an empty key.

`Core.RetryFile(id)` re-reads the source through `intake` and prepares it in the same list position, with the same ID and the user's stored edits. The entry is `reading` meanwhile, and the file is read without the Core's lock. Only `error` and `unsupported` entries qualify; Go refuses any other status, a `reading` entry, an empty ID and an unknown ID. Preparing writes nothing to the ledger but the stored list. If the file is gone or unreadable (the message carries the system's cause), or the zip no longer holds the entry, that is the entry's new error, not a refusal. A zip that failed as a whole and now holds several files becomes an error asking the user to discard it and drop the zip again, since one entry can't stand for several. A file that now matches another listed file becomes a `duplicate` entry with the duplicate sentence and keeps its ID, so Discard removes it. A file that matches a stale `committed` entry (its account was removed, so the ledger forgot it) takes over from that entry and can be committed. A failed save puts the list back as it was, a replaced committed entry included, and returns "Not saved: …".

The page shows Retry on those two statuses (`canRetry`). While Go works, the button reads "Retrying…" and is disabled; a failure is a toast with Go's text and the button comes back.

**Why:** the usual cause of a failed parse is outside the app (a file still being written, a missing PDF reader, a wrong zip), and dropping the file again would lose its place in the list.

## Opening a statement's file

*Where:* `internal/appcore/open.go`, `cmd/finex/files.go` · *Updated:* 2026-12-15

`OpenListed(id)` and `OpenStored(sha)` open the file a card or a stored statement was read from. `appcore` finds the path (`ListedTarget`, `StoredTarget`) and returns an `OpenTarget`; `cmd/finex` passes it to Explorer, which starts the user's own viewer. A file from a zip opens Explorer with the zip selected. Before that Go checks that the extension is in `StatementExts` (`.zip` for a zip entry) and that the bytes still have the SHA finex read. A file that is missing, changed or of another type is an error naming the path or the reason, and so is Explorer failing to start. `CanOpen` on `FileView` and `StatementBlock` says whether a path was kept: files committed before finex stored paths, and entries never read, have none.

Every commit stores the path, the zip entry name and whether finex committed the file by itself (`ledger.FileSource`), set from the entry's source in `settle` and `commit`.

**Why:** the page is untrusted, so it sends an ID or SHA, never a path. The extension and SHA checks keep a stored path from starting a program, or showing a different file than the one whose rows are stored. The file is read outside the Core's lock, so a slow drive doesn't hold up other calls.

## The account sits beside the format

*Where:* `cmd/finex/frontend/src/files.ts`, `files-state.ts` (`headerAccount`) · *Updated:* 2026-12-02

A one-statement file's card shows its account on the header line next to the format, for example `Amex PDF · Wallet (91001)`. The statement box shows the account only while it's being picked (no account, or a select because several fit), or when a file holds several statements. The header and the statement box never both show it.

**Why:** the format and the account together say where the file goes, so they're read in one place. A file with several statements can belong to several accounts, so each statement names its own.

## Toasts are a stack of cards

*Where:* `cmd/finex/frontend/src/toast.ts`, `styles.css` · *Updated:* 2026-12-15

The newest toast is in front; the two before it show their top edge, and hover or keyboard focus fans the stack out. A toast closes on ×. One that answers the user's own click also closes after 6 seconds, counted only while it is in front (`time`). One about work the user didn't start has `stay` set and waits for ×: a look at the statement folder, and `file:notsaved`. The stack and its motion are CSS; under reduced motion nothing moves and the spinner stands still.

**Why:** a folder result shown for 6 seconds was missed by a user looking elsewhere. Toasts often arrive in pairs (a commit and its counts), so one behind another mustn't time out unseen.

## The page shows when finex reads the statement folder

*Where:* `internal/appcore/folder.go` (`showReading`), `cmd/finex/frontend/src/files.ts` · *Updated:* 2026-12-15

`folder:reading` carries true when a look first sees a new file, and false once no file is left to read, after that look's `folder:looked`. The page shows a toast with a spinner between the two, on every screen. Turning the folder off, choosing another and Start over end it. At the first look after a start every file in the folder is new to finex, so only one it has to parse counts. A file that can't be read doesn't count, since each look tries it again.

**Why:** a file is read at the second look, at least 5 seconds after it lands, and a large batch takes longer. Without a sign the folder seems not to work.

## The files list survives a restart

*Where:* `internal/appcore/files.go`, `appcore.go`, `internal/ledger/pending.go` · *Updated:* 2026-12-15

Every change to the files list is written to `pending_files` as it happens: `AddFiles`, `EditFile`, `RetryFile` and each restored entry once read save the whole list in order, `DiscardFile` deletes its entry, and `CommitFile` deletes it inside its transaction, so a failed commit leaves it stored. A row holds the entry's ID, its source (path, plus the zip entry name), whether it came from the statement folder and the user's edits, the latest per statement; never the file's bytes or rows. A committed entry stays on screen for the session but isn't stored, unless the Files switch below is on. A repeat of a listed file has no ID and isn't stored; a file already in the ledger is stored, as is a failed one, so it can be retried.

On the first `Boot` that opens the ledger, each stored entry is listed at once as `reading`, under its stored ID with its edits, and `Boot` returns. Its source is then read again through `intake` (a zip once for all its entries) and read as `AddFiles` reads a file, and its edits are applied one by one as `EditFile` would. An edit naming a removed account, or one that no longer applies, is dropped and the entry shows its normal state. A source that is gone becomes an `error` entry that Retry and Discard handle; a failed entry keeps its edits for the retry. Two stored entries whose files now hold the same bytes: the one read second becomes a `duplicate` that keeps its ID. New IDs continue after the highest stored one.

**Why:** the user re-found and re-dropped every statement after each restart. Remembering paths keeps no copies of statements on disk. Saving the whole list keeps its order exact, including a re-drop that takes a committed entry's place, and the list is small. A failed save while adding or restoring keeps the files listed for the session and tells the user once per batch through a `file:notsaved` event carrying Go's "Not saved: …" text, which the page toasts; `AddFiles` keeps its signature, since nothing reads its return. `EditFile`, `RetryFile` and `DiscardFile` return "Not saved: …" and change nothing. An entry with a blank path is never stored, since it can't be read again and the ledger refuses it.

## Files load in the background

*Where:* `internal/appcore/files.go`, `appcore.go`, `internal/pdftext`, `cmd/finex/frontend/src/files.ts` · *Updated:* 2026-12-03

`AddFiles`, `RetryFile` and the restore read files without holding the Core's lock. Under a short lock each file is listed as `reading` (tag "Reading…"), emitted as `file:prepared`, and the list is saved. `ingest.Parse` then runs on the files outside the lock, at most 4 at a time across all calls (`maxExtract` slots in `Core.slots`). Each result is applied under a short lock: the entry must still be listed and `reading` (Start over may have cleared it), a repeat of a listed file becomes a `duplicate` that keeps its ID, the preview is checked against the ledger with `ingest.Check`, the stored edits are applied again, and the view is emitted and the list saved. `AddFiles` and `RetryFile` return once their files are read; `Boot` returns at once. The page rebuilds only the card whose entry a `file:prepared` updates, so a date half-typed in another card keeps its text and focus; a new entry rebuilds the list.

Go refuses Edit, Commit, Retry and Discard on a `reading` entry with "This file is still being read." The page shows a reading card with its name and tag and no actions.

A file can't wedge the app. Reading one file is capped at 60 seconds (`extractTimeout`), passed to pdftotext as a context; past it the entry is an `error` reading "Reading this file took too long.". Each parse runs in its own goroutine and the read stops waiting at the deadline or on `Close`, so a parser that ignores the context (a CSV, QBO or XLSX parse) can't hold up `Close`; it runs on detached and its result is dropped. A panic while parsing, or while `ingest.Check` checks the result under the lock, is recovered (`guard`): the entry is an `error` with a plain sentence, and the debug log gets the panic's Go type and up to five frames as `function file:line` (`panicSite`). The panic's value is not logged, since it can quote statement data (a `strconv` error does). Retry and Discard handle both. `Close` cancels the Core's context, which kills any pdftotext in flight, waits for the workers, which stop at once, and drops their results. A `Boot` after `Close` opens nothing and returns "The app is closing.", since no one would close that ledger.

**Why:** a long list held the lock for the whole read, so the first screen's first call waited, and a hung pdftotext or a panicking parser on a stored file blocked or crashed every launch. 4 reads keep pdftotext busy without swamping a laptop, however many drops or retries overlap. Discard is refused while reading so a result never lands on an entry the user removed; the timeout bounds that wait.

## The statement folder

*Where:* `internal/appcore/folder.go`, `cmd/finex/settings.go` · *Updated:* 2026-12-15

finex picks statements up from one folder, chosen with `ChooseStatementFolder` (a Go dialog) and turned off with `StopStatementFolder`. Choosing it stores the names of the files in it, in one folded letter case since Windows ignores case (`foldName`). From the first `Boot`, a goroutine calls `lookFolder` every 5 seconds (`lookEvery`). One look:

- Lists the top level and keeps files whose extension is in `StatementExts`, or `.zip`. A file is read once its size and modified time are the same on two looks in a row. `os.Stat` gives the size, because a folder listing can show an old one for a file still being written. If the bytes read aren't the size and modified time the look saw, the file counts as unread and later looks try it again.
- Reads, hashes and parses up to 4 files at a time without the Core's lock, through the same `read` a drop uses.
- Under the lock, drops everything if the folder was chosen again or stopped, Start over ran or the app is closing. If a file in the list is being read, whose dates could hold an arrival back, the look lists nothing and keeps what it parsed for the next look. Choosing a folder and Start over replace `Core.folder`, which is how a look can tell.
- Otherwise lists the new files, then stores the list and every SHA in one transaction. If that fails nothing is listed or remembered, the page gets one `file:notsaved`, and the next look tries again with what was parsed.
- Then commits the new files one at a time, each only when the switch (`folder_commit`, on unless stored as `off`) is on and `ingest.Hold` gives no reason to wait. The write is `commit`, the one `CommitFile` uses.

Only a look's own new files are ever committed, so a file that waits stays the user's, also after a restart. A file waits whatever `Hold` says when its name was in the folder when that was chosen, when it has the same bytes as such a file (plain or in a zip), or when finex didn't recognise it before. A failed commit leaves the card with the error in `Message` until the user edits or commits it.

A SHA already remembered, in the ledger or in the list gets no card. A zip is remembered by its own SHA and by those of its listed entries, so an entry removed or discarded doesn't come back as a plain file. A zip with no recognised entry, a corrupt one or one that is too large counts as unrecognised. In any other zip, an entry with a statement's extension that finex doesn't recognise gets a "Not supported" card, and one that can't be unpacked an error card; entries with other extensions are left out. The zip isn't opened again, so without a card such a statement would be lost. A file that can't be read, such as a locked one, gets no card: every look tries it, and the debug log notes it once per size and modified time. Unrecognised files are parsed again once per start. One over the zip size limit is never read, so it has no SHA to remember.

The page gets `folder:reading` (see "The page shows when finex reads the statement folder"), a `file:prepared` per new card, then `folder:looked` (`FolderLook`) when a file was listed or committed, or `Missing` or `Unrecognised` changed. `FileView.Waiting` is `Hold`'s reason, or that every check passed (`msgPasses`) for a file that lacks only the click. It is "" when finex's own commit failed, whose error is in `Message`; it is worked out again whenever the view is.

**Why:** nobody looks at these commits, so every doubt and every error ends in waiting or trying again, never in a commit. Storing the list and the SHAs together means a crash can't leave a statement remembered but nowhere to be seen. Polling needs no dependency, and Windows change notifications can be missed, so they would need a full look as well. `Close` doesn't wait for a look, since a folder on a dead network drive can take long to answer; a look writes only after checking under the lock that the app isn't closing. The looks don't start when the stored files list couldn't be read at `Boot`, since saving the first arrival would overwrite it. If a folder is chosen, the first `PendingFiles` then sends a `file:notsaved` saying so; `Boot` can't, since the page listens for events only after it returns.

Two accepted limits. A file that was there at the choice but is renamed before finex first reads it counts as a new arrival. And the names are listed before the lock is taken, so a slow drive can't block the app: if the same folder is chosen again, a look already running can land between the two and commit a file that arrived just before the choice, as it would have without the choice.

## Page: statement folder, known rows and Open statement

*Where:* `cmd/finex/frontend/src/files.ts`, `files-state.ts`, `wallets.ts`, `settings.ts`, `files.css`, `wallets.css` · *Updated:* 2026-12-15

- **Known rows:** a statement's card line comes from `knownText`: `2 of 14 rows are already in this wallet.` (`1 of 14 rows is`) as a `.hint`, or, when every row is known, the warning line in the warn colour (`.known-all`). It is "" for a committed, refused or account-less statement, so it never shows a stale count. Commit stays the card's only primary button and stays enabled, so the user can still decide.
- **Held files:** a card from the folder that waits for the user shows `Waiting for you: <Waiting>.` (`waitingText`; nothing when `Waiting` is ""). A card or band Go committed by itself says `Added automatically` (`Auto`): on the card's format line, and after the file name on the band.
- **Open statement:** a plain button on the card, before Discard, when `CanOpen` is set, and on the band beside Remove, in one `.buttons` group that never wraps, so both stay on the heading row at 900px. Both call `OpenListed(id)` or `OpenStored(sha)` and toast Go's error text.
- **One path for the list:** `file:prepared`, `folder:looked`, Files opening, a commit and Discard all end in `sync(list)`, which rebuilds only the cards whose view changed (`refreshFiles`). A card keeps its element, focus and half-typed text when its view is unchanged, when focus is in one of its fields, or while its Commit runs (`committing`); a focused button or card is refocused on the rebuilt card. When focus leaves a card's fields, the list is read again once, so the card catches up. Only the newest `PendingFiles` answer is used, so an older one landing late is dropped, and one the list changed under is read again. A view is matched to its card by ID (`sameFile`), since a reload gives it a new object.
- **`folder:looked`:** the toast comes from `folderToast`, and is "" when both counts are 0 (only the folder lines changed); the list is then reloaded, because `Waiting`, `Known` and `Refused` change on other cards. The Wallets list reloads only when the event committed something, no wallet is open, no form or panel is open and no list button has focus, and leaves its error line alone. Transfers and Categorize do not listen; they read when picked.
- **Folder lines:** the Files screen shows `The statement folder can't be found: <path>` when `Missing`, and `N files in the statement folder weren't recognised.` as a `<details>` listing the names. Settings › App has a Statement folder section: the path or the missing line, Choose folder, Stop using this folder, and, once a folder is chosen, the `Commit statements that pass every check` switch (`toggle`). The page sends no path; Go's dialog picks it.

**Why:** the folder fills the list at any moment, so no arrival or reload may take a field's text or focus away. A second update path would need the same care twice. The user commits from the card, so the check that a file adds nothing has to be on it, in words, before the click. `Waiting` is provisional until every restored file is read, so each event reloads the list instead of trusting the cards. A commit reloads it too: it can make every row of another card known, and that card must say so before its own Commit.

## Reading progress line

*Where:* `cmd/finex/frontend/src/files.ts`, `files-state.ts` (`readingLine`) · *Updated:* 2026-12-02

While any row is reading, the top of the Files screen shows "Reading N of M files…" (`role="status"`). N counts the rows reading now. M counts the batch: every row seen reading since the line was last empty, so a finished row still counts and the line ends at "Reading 1 of M". The page keeps the batch; `readingLine` is pure and needs no Go change.

**Why:** the rows already show each file's state, so one line says how far along the drop is without a progress bar that would repeat them.

## Picking a queue row clears the form

Picking a row in Categorize's review queue empties the category, the labels and "Remember as rule", and fills the search with the row's description. A new row starts from an empty form, so a category or rule meant for the last row can't be applied to this one by accident.

## Files: multi-select, bulk commit and discard

*Where:* `cmd/finex/frontend/src/files.ts`, `files-state.ts` (`select`, `selectAll`, `prune`, `bulkPlan`, `commitNow`, `bulkNote`, `bulkResult`, `planKey`), `files.css` · *Updated:* 2026-12-15

Cards select like files in Explorer (click, Ctrl, Shift, Ctrl+Shift, Ctrl+A, Esc; Space toggles the focused card, Up and Down move focus between cards), keyed by entry ID so the selection survives a re-render. A click that ends a drag-selection of card text leaves the selection alone. A card Go doesn't keep (no ID) is a disabled option of the listbox. With two or more selected, a bar right above the cards offers `Commit N` and `Discard N`, each counting only the cards it applies to. The bar loops the existing `CommitFile` and `DiscardFile` one file at a time; Go checks each call and no Go API was added. One failure doesn't stop the rest. The page then shows one summing toast, one ledger toast (categorized and paired counts added across the batch), reloads from `PendingFiles` and clears the selection.

Bulk commit leaves red files out and says so. It also leaves out a balanced file with a statement whose rows the wallet already has (`BulkPlan.empty`, from `allKnown`), with its own note. It reads Go's list again before each commit and leaves out a file `bulkPlan` no longer takes (`commitNow`), since the commit before can have stored its rows; the toast counts those. The bar is rebuilt only when `planKey` changes, so a keyboard user's focus on its buttons survives reloads that change nothing. **Why:** "Commit anyway" records a statement that doesn't add up, and that should be a decision made while looking at that file's "Off by", not one swept in by a range selection. A file whose rows are all known would add an empty statement; one at a time, the card's warning is in front of the user. Discard follows the card's rule (not reading, not committed), since it never records a figure.

## Categorize's review queue is grouped by wallet

*Where:* `cmd/finex/frontend/src/categorize.ts`, `categorize-state.ts` (`groupByWallet`), `categorize.css` · *Updated:* 2026-12-03

The queue is one open-by-default `<details>` per wallet, ordered by the wallet's first row, with a "Wallet · N" summary; the total heading is unchanged. A wallet with no rows left drops out, and a single wallet still shows its heading. Collapsed wallets are kept in memory by name, so Apply's queue reload doesn't reopen them. **Why:** a mixed queue hid which wallet a row came from, and a long run of one wallet's rows buried the rest. Search, Apply and rules still match across all wallets.

## A new wallet from a waiting statement

*Where:* `internal/appcore/setup.go` (`AccountDraft`), `cmd/finex/frontend/src/waiting.ts`, `files.ts`, `wallets.ts`, `app.ts`, `files-state.ts` (`needsNewWallet`, `waitingStatements`) · *Updated:* 2026-12-13

A statement that waits for an account with no candidates (`needsNewWallet`) shows a **New wallet from this statement** button, drawn by `waitingStatement`, on its Files card and in the Wallets screen's **Statements waiting for an account** list. That list sits under the form and above the wallet table, and is absent when no statement waits (`paintWaiting` in `waiting.ts`). Both buttons call one function in `app.ts`: `App.AccountDraft(fileID, index)`, then `wallets.editDraft(form)`, then the Wallets screen, whose `show` opens the Add form filled with the draft. An error is a toast with Go's text.

`AccountDraft` takes the file ID and statement index only and builds the form from the stored preview: the parser's institution and ID as the one format, the statement's kind (every parser sets one from its own kinds), the statement's currency, its printed account as Match, `<Institution> <kind>` as the wallet name (the kind as stored, as the page shows kinds everywhere), and no Start. It refuses an unknown file or index, a file still being read or in any status but needs-account (a stale index past the statements the view shows can't reach a missing one), and a statement that has an account or candidates. Saving is the ordinary `SaveAccount`, with all its checks. Wallets then calls `PendingFiles`, and Files does on show, so the waiting file is re-checked against the new account and moves on without a second drop.

**Why:** the user had to copy a statement's currency and account number into the form by hand. The values come from Go so the page can't send a draft the statement doesn't support.

## The backfill guide on the Wallets screen

*Where:* `internal/appcore/backfill.go`, `wallets.go`, `cmd/finex/wallets.go`, `cmd/finex/frontend/src/wallets.ts`, `wallets-state.ts` · *Updated:* 2026-12-08

`walletView` runs `backfill.For` with the core's clock, so Go words the guide and the page only draws it. The guide says only what the other columns do not: `Next` is the prompt ("Add the statement ending about <D>." or, for a range wallet, "Add a download ending about <D>.") and is "" when the account has no Start date, the guide is stopped, or the wallet is mirrored. The wallets list shows `Next` as a muted line under the wallet name, and an "N missing" pill in the State column when `Missing > 0` (periods marked unavailable don't count); it never shows stop sentences or "No statements yet.", since the Covers and Statements columns already say it. The wallet view has a **Backfill** section above the statements: the prompt, or, when a mark stopped the guide, `Marked` ("Marked as the first statement." or "Marked: the bank has nothing older.") with the Keep going back button (shown whenever `Marked` is set); the offers ("The bank has nothing older" shows whenever `Next` is set); and a table of missing periods with a "Missing" or "Unavailable" state column. A stop by Start or by the first export gets no sentence. The section is hidden when it has no prompt, no mark and no missing rows (`hasBackfill`). Its buttons' accessible names start with their visible text ("Mark unavailable: <From> to <To>"). A wallet with no statements shows "No statements yet." in the statements area. `walletDetail` reuses the guide `walletView` built. Each write reloads the wallet keeping the row filters and puts focus on the section's heading; a row edit puts it back on that row's Edit button, or on the wallet heading when the filters now hide the row. A refusal is a toast with Go's first line.

A gap can explain a wallet that doesn't add up. A missing period is *between* when it starts after the earliest statement's To and ends before the latest statement's From, so the periods before the earliest and after the newest never count. Given at least one unmarked between-period, `walletView` treats a blocker as explained when it is a `final` blocker (rows are missing) or a `chain` blocker on the statement whose From is the day after a gap's To. `problems` blockers are never explained. `WalletView.Incomplete` is true when any blocker is explained, and `Blockers` (the link rows) holds only the unexplained ones. The state is `red` ("Doesn't add up") while unexplained blockers remain, even when Incomplete; otherwise `incomplete` ("Missing statements", a warn-toned pill); otherwise the existing states. `uncategorized` applies only when the chosen format imports categories (`Format.Categories`); with YNAB, uncategorized rows don't stop a wallet from being `ready`. Export stays disabled until the wallet is `ready`. Marking a gap unavailable removes it from Missing, so its blockers become unexplained again and the user accepts them with a note. The wallet view uses the same state, and `StatementDetail.Blockers` still lists every reason.

What each button stores:

- **Yes, this is the start** (shown when the earliest statement prints a $0.00 opening): a "first" mark on that statement.
- **No, keep going back:** nothing. It only hides the question until the wallet view is opened again, and redraws only the section, so an open row edit stays.
- **The bank has nothing older** (shown with every prompt): a "no-older" mark on the earliest statement.
- **Keep going back** (shown when a first or no-older mark stops the guide): deletes that mark.
- **Mark unavailable / Undo:** adds or deletes an "unavailable" mark on a period. A range wallet's open-ended period up to today shows "Runs to today" in place of a button, since its end moves daily.

Each method (`MarkFirstStatement`, `MarkNothingOlder`, `ResumeBackfill`, `MarkUnavailable`, `UnmarkUnavailable`) recomputes the guide in `c.atomic` and refuses what it doesn't offer now: a statement that isn't the earliest being asked for, a first mark without a printed $0.00 opening, a period that isn't missing, isn't markable or is already in the wanted state, and a resume when no mark stops the guide.

**Why:** the page is untrusted and its guide can be stale, so Go re-derives the offer before every write. Marks are decisions only; what is missing is never stored (see the backfill changelog). A missing statement between stored ones is why the balances stop joining, so "Missing statements" replaces a link to the unbalanced statement: the fix is to fetch the missing one.

## Remove committed files from the list (setting)

*Where:* `internal/appcore/files.go` (`SetHideCommitted`, `dropCommitted`), `appcore.go`, `cmd/finex/frontend/src/settings.ts`, `files.ts` · *Updated:* 2026-12-12

Settings has a switch, "Remove files from the list once committed", stored as `hide_committed` and returned as `Boot().HideCommitted`. Off by default. When it's on, Go drops a file from the Files list as soon as `CommitFile` stores it, and turning the switch on drops files already committed. The page removes the card and shows a toast instead: `Committed <name>.`, plus `N already stored` when there are any, and the usual categorized and paired counts. Bulk commit re-reads the list, so committed cards leave it the same way. A committed file dropped again is still recognised as already in the ledger.

**Why:** the user wants the list to hold only the files still waiting. A switch lets anyone who wants the committed cards' counts on screen keep them.

## Tips: explanations that dismiss to a (?)

*Where:* `cmd/finex/frontend/src/tips.ts`, `internal/appcore/tips.go` · *Updated:* 2026-12-15

A static explanation (text that never changes) is a tip: `tip(id, short, text)` returns a boxed note with a Got it button. After Got it it is the short label with a (?) button, named "About <short>", that opens the same text in a native popover (`popover` and `popovertarget`), so click, Enter, Space, Escape, light dismiss and focus return come from the browser. A keyboard user who tabs onto the button sees the text at once; hover does not open it. With a heading as its fourth argument, the (?) goes inside that heading, next to the section title, and the popover sets its own font so it doesn't take the heading's. Settings › Tips has "Show tips again". State messages, counts and any text built from data stay plain `.hint` text. The tips are the Categorize match line, Settings' Export history and Start over lines, Transfers' Questions and Unpaired transfers lines, the Wallets row-sum note and the mirrored-wallet line on the account form.

Go keeps the dismissed IDs as a JSON list under the `tips_dismissed` setting (`DismissedTips`, `DismissTip`, `ResetTips`). `DismissTip` refuses an empty ID and one not in Go's `tipIDs`, since the page is untrusted; a test reads the page's `tip("…")` calls and fails when the two lists differ. Start over empties the setting with the rest, so tips show again.

**Why:** a hint that never changes is read once and then costs a line of space every visit. The popover keeps it one click away without script for focus and Escape. Hover was left out: it needs a close delay and a pointer path onto the box, and touch has no hover.
