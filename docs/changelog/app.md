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

`Boot` seeds no categories. The user builds the list on the setup screen. Exporting can add names to it, such as "Opening balance".

**Why:** categories differ per person, and they must match the user's Spendee categories. A seeded list would hold names the user has to delete first.
