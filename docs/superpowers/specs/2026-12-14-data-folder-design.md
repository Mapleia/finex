# Data folder chosen at install — design

**Status:** awaiting the user's approval, 2026-12-14.

## Why

The user installs apps on a drive other than Windows' for space. finex's data — the ledger, backups, logs and the WebView2 cache, which can grow to hundreds of MB — always goes to `%LOCALAPPDATA%\finex` on C:.

## Decisions (the user's)

- **Install scope: just for the current user** (a per-user MSI, no admin prompt). The user chose this over also offering "all users": an all-users install would mean one shared ledger, or data that can't leave C:. Anyone else on the PC installs their own copy.
- **Install folder:** chosen in the installer and fixed afterwards. Default `%LOCALAPPDATA%\Programs\finex`.
- **Data folder:** chosen in the installer too, on a second folder screen that defaults to `<install folder>\data\`. It's fixed afterwards: no Settings option to move it, and no first-run prompt.
- **Uninstall** deletes the data folder; an upgrade keeps it.
- **Settings** has a button that opens the data folder in Explorer.
- **Dropped:** the periodic backup copy, moving data from Settings, and choosing on first run.

## Approaches considered

- **A (chosen):** pick the data folder in the installer, fixed. It solves the space problem when drives are already being chosen, and there's no live-data move.
- **B:** pick on first run, movable from Settings. More flexible, but it needs a safe move of a live database and recovery from a half-done move. Not chosen.

## Design

- **Installer** (`installer/finex.wxs`, WiX 6):
  - **Screens:** licence, then install folder, then a new data-folder screen ("Keep finex's data in:", default `[INSTALLFOLDER]data\`, Change… opens the standard browse dialog), then install. This is a custom UI built from the standard WixUI dialogs.
  - **Scope:** `Scope="perUser"`. finex has had no release yet, so leaving per-machine needs no migration.
  - **Registry:** the installer writes `HKCU\Software\finex`, values `InstallDir` and `DataDir`, both with a trailing backslash.
  - **Fixed after the first install:** on a major upgrade, a RegistrySearch preloads both folders from those values and the two folder screens are skipped.
  - **Permissions:** none changed. The installer creates the data folder; the user can only pick folders they can already write to, and the data stays private to their account.
  - **Uninstall:** a real uninstall (`REMOVE="ALL" AND NOT UPGRADINGPRODUCTCODE`) deletes the data folder recorded in the registry, with `util:RemoveFolderEx`, and the registry key. An upgrade deletes nothing.
  - **No more `%LOCALAPPDATA%\finex` clean-up:** the installed app never uses that folder.
  - `internal/repocheck` keeps checking the uninstall condition and the folder it names.
- **The app** (`cmd/finex`):
  - **Data folder:** read at startup from `HKCU\Software\finex\DataDir` (`golang.org/x/sys/windows/registry`).
  - **When the value is present:** the path must be absolute and an existing, writable folder. Otherwise finex shows a clear error and stops, and never falls back somewhere else, since a silent fallback would start an empty ledger.
  - **When the key is absent** (a local build with no install): `%LOCALAPPDATA%\finex`, as today.
  - **What lives there:** the database, `backups\`, `logs\` and the WebView2 user data (`webview\`).
- **Settings:** an "Open data folder" button, next to the debug log's open-folder button if that reads well, showing the folder's path. It opens Explorer there through the existing `explorer` helper in `cmd/finex/app.go`, the one `OpenLogs` uses.
- **README:**
  - choosing both folders at install, and that they can't be changed later;
  - uninstall deletes the data folder;
  - a one-time step for anyone with an existing local-build ledger: copy `finex.db` from `%LOCALAPPDATA%\finex` into the new data folder before first use.

## Left to the builder

- The custom UI's exact dialog sequence.
- How to show a startup error before the page loads: a native message box is fine.
- The button's label and placement within Settings.
