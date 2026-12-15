# finex data folder Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use the repo skill `finex-waves` to execute this plan wave by wave.

**Goal:** The installer picks a fixed data folder, the app reads it from the registry, and Settings can open it.

**Architecture:** Two file-disjoint tasks in one wave. They meet at one fixed interface: the registry value `HKCU\Software\finex\DataDir` (REG_SZ, absolute path, trailing backslash), written by the MSI and read by the app.

**Tech Stack:** Go 1.26, `golang.org/x/sys/windows/registry`, WiX 6.0.2 (UI and Util extensions), TypeScript page.

**Spec:** `docs/superpowers/specs/2026-12-14-data-folder-design.md` (binding).

## Global Constraints

- **Dependencies:** CLAUDE.md's list. No new modules: `golang.org/x/sys` is already in go.mod.
- **Registry:** the key is `HKCU\Software\finex`, with values `InstallDir` and `DataDir`.
- **Never install, upgrade or uninstall the MSI on this PC.** Uninstalling deletes data. Check by `wix build` and by reading the built MSI's tables; the `msiexec /a` admin extract is fine.
- **Never read, print or touch the user's real `%LOCALAPPDATA%\finex`.** Tests use temp folders and fake registry readers.
- **TDD** (RED in the report). Reuse list in every report.

## Review Focus

1. **`DataDir` present but the folder is missing or read-only.** Expected: an error naming the folder; no fallback, no empty ledger. Test: T1.
2. **`DataDir` relative or empty.** Expected: rejected (CLAUDE.md: an empty field matches nothing). Test: T1.
3. **The key is absent.** Expected: `%LOCALAPPDATA%\finex`, as today. Test: T1.
4. **A major upgrade.** Expected: folder screens skipped, folders reused, nothing deleted. Test: T2's repocheck asserts the upgrade condition, and the MSI's tables show the RegistrySearch.
5. **Uninstall.** Expected: deletes exactly the recorded data folder. Test: T2's repocheck asserts that RemoveFolderEx uses the property filled from `DataDir`.

---

### Task 1: The app reads the data folder; Settings opens it (sonnet)

Owns: `cmd/finex/paths.go`, `cmd/finex/main.go`, `cmd/finex/app.go` or `settings.go` (the new binding), the page's Settings files (`cmd/finex/frontend/src/settings.ts`, `index.html` if needed, `api.d.ts`), their tests, and `docs/architecture.md` (the paragraph naming `%LOCALAPPDATA%\finex`). Also write the matching changelog entry under `docs/changelog/`, in the area file that covers Settings and app startup. Grep the headings to find it.

- **Data folder:** a testable function chooses it from:
  - a registry lookup, injected: present with a value, present but empty, or key absent;
  - the LocalAppData fallback.

  It validates a present value: absolute, an existing directory, and writable (create and remove a temp file in it). On failure, `main` shows a native error box (`windows.MessageBox`) naming the folder and exits. It never falls back.
- **The WebView2 user data path** follows the chosen folder.
- **`OpenDataFolder()` binding:** opens Explorer at the data folder through the existing `explorer` helper. Expose the folder's path to the page too; reuse an existing call if Boot or Settings already returns paths.
- **Settings button:** "Open data folder", showing the path.
- **Page tests:** for any new pure helper, in the existing `*-state.test.ts` style.

### Task 2: Installer data-folder screen, registry, permissions, uninstall (sonnet)

Owns: `installer/finex.wxs`, `internal/repocheck/installer_test.go`, `README.md` (Install section), `docs/changelog/build.md` (the MSI entry), `docs/building.md` if the wix line changes.

- **Custom UI:** licence, install folder, data folder (default `[INSTALLFOLDER]data\`, Browse), verify, install.
  - The data folder's default follows a changed install folder unless the user changed the data folder.
  - On a major upgrade (`WIX_UPGRADE_DETECTED`), both folder screens are skipped.
- **Registry and upgrades:**
  - `Scope="perUser"`: no admin, default install folder `%LOCALAPPDATA%\Programs\finex`, a per-user Start-menu shortcut. Meet the per-user ICE rules (HKCU key paths, RemoveFolder for profile folders).
  - `RegistrySearch` preloads `INSTALLFOLDER` and `DATAFOLDER` from `HKCU\Software\finex`.
  - A component writes both values.
  - The data folder is created (`CreateFolder`); no permission changes.
- **Uninstall:**
  - `util:RemoveFolderEx` on the data folder.
  - The property is set only on `REMOVE="ALL" AND NOT UPGRADINGPRODUCTCODE`, from the registry value.
  - The registry key is removed.
  - The old `%LOCALAPPDATA%\finex` clean-up goes.
- **repocheck test:** rewrite it for the new property and source, keeping the upgrade-condition assertion.
- **Verify:**
  - `wix build` with a stand-in pdftotext.
  - Read the built tables: AppSearch/RegLocator rows, the dialog sequence (the upgrade skip condition), the Registry rows, the permission rows, and that the SetProperty comes before `Wix4RemoveFoldersEx_X64`.
  - Do an admin extract and list the files.
  - Report all of it.
- **README:** both folders are chosen at install and fixed; uninstall deletes the data folder; the one-time copy of `finex.db` from `%LOCALAPPDATA%\finex` for an existing local-build ledger.
