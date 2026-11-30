## Settings tab and tab order

*Where:* `cmd/finex/frontend/src/settings.ts`, `settings-state.ts`, `settings.css`, `index.html`, `app.ts` · *Updated:* 2026-11-30

The tabs run Setup, Files, Transfers, Categorize, Wallets, Settings. Settings holds the debug-log switch, the Open log folder button and Start over; the page footer that held the first two is gone. `show` re-reads the switch from `Boot().DebugLog`, so the checkbox follows Go's saved value (Start over keeps it).

Start over sits behind an in-page confirm (never `window.confirm`) that replaces the button, with Cancel focused first. The question names the backup folder from `BackupDir` and the file pattern `finex-reset-<date and time>.db`, which is the name Go gives the copy. On success a toast shows the backup's path and the page returns to Setup; on failure an error toast shows Go's text and the confirm stays open.

**Why:** the reset is irreversible, so the confirm says where the copy goes before the user commits. Setup is where an empty ledger starts, so the page lands there.
