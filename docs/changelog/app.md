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

`styles.css` holds every colour, radius and small-text size as a `:root` token: surfaces (`--bg`, `--surface`), text (`--fg`, `--muted`), lines, the accent, and three tone pairs: `--ok-*`, `--bad-*` and `--warn-*`. Screen stylesheets use the tokens and hold no colour values. `styles.css` also sets the shared parts: a 20/16/14px heading scale; one table style (muted semibold headers, ruled rows, and `.num` for right-aligned tabular amounts); a `.pill` that screens tint with a tone; and `.error` text in `--bad-fg`. Every `select`, `textarea`, `button` and text or date input gets one look from a zero-specificity `:where(...)` rule: white surface, 1px line, 4px radius, 30px minimum height, a darker border on hover, a pressed fill on active, and half opacity when disabled. Screen rules override it where a control should not look like a box (tabs, queue rows, blocker links). Every focusable control and `summary` shows a 2px accent outline on keyboard focus. Checkboxes and text selection use the accent. The files stylesheet is scoped to `#files`, so its class names reach no other screen. The page is light only (`color-scheme: light`).

**Why:** one person checks money to the cent here, so the same state must look the same on every screen. For example, a statement that doesn't add up is `--bad` both as a file pill and as a wallet pill. Tokens also leave a dark theme as one override block.
