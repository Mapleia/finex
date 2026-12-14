# finex packaging Implementation Plan (plan 6)

> **For agentic workers:** REQUIRED SUB-SKILL: Use the repo skill `finex-waves` to execute this plan wave by wave.

**Goal:** A tagged release builds `finex.exe` and an MSI that bundles a sha256-checked pdftotext, under GPL-3.0-or-later with third-party notices.

**Architecture:** Three file-disjoint tasks in one wave: licence files; pinned tool fetch plus version wiring; the WiX installer plus `release.ps1`. They meet at fixed names: `deps.json`, `go run ./build/fetchtools deps.json bin`, `bin\pdftotext.exe`, `-X main.version=<ver>`, and `dist\finex.exe`.

**Tech Stack:** Go 1.26 stdlib; WiX 6.0.2 with the UI and Util extensions (build tool); PowerShell 5.1; go-winres v0.3.3.

**Spec:** `docs/superpowers/specs/2026-12-14-packaging-design.md` (binding). Reference implementation: `C:\Users\kaede\Documents\Code\vid-to-gif`, read-only (`release.ps1`, `deps.json`, `build/installtools`, `installer/vid2gif.wxs`, `THIRD-PARTY-NOTICES.txt`).

## Global Constraints

- **Dependencies:** CLAUDE.md's list, which now includes WiX 6.0.2 as a build tool. Nobody touches `go.mod` or `package.json`.
- **Nobody downloads anything while building this plan.** Tests use a synthetic zip and a local `httptest` server. The real xpdf download happens only when the user runs `release.ps1`.
- **Nobody runs `release.ps1`'s publish step, `gh release` or `git push`.**
- **Pinned values:**
  - URL: `https://dl.xpdfreader.com/xpdf-tools-win-4.06.zip`
  - entry: `xpdf-tools-win-4.06/bin64/pdftotext.exe`
  - sha256: `11fdcebb19c91c7733d6067105a5b1c08f0dc4110de20dc11a66e7936b65d968`
  - Licence: GPL-3.0-or-later, "Copyright (C) 2026 Mapleia".
- **The app stays offline:** no network code in `cmd/finex` or `internal`.
- **TDD for Go code** (RED in the report). Scripts and WiX are checked by building them: `wix build` must succeed on a locally built exe with a stand-in `bin\pdftotext.exe`, which may be a copy of the installed one at `C:\Program Files\xpdf-tools-win-4.06\bin64\pdftotext.exe`.
- **Reuse:** every report has a Reuse section (CLAUDE.md).
- **Changelog:** write `docs/changelog/build.md`. T2 owns the fetchtools and version entries, and T3 the installer and release entries. T1 owns the licence entry and README.
- **Git:** commit on your worktree branch. Commit messages end with the session's attribution line.

## Review Focus

1. **A wrong or tampered download.** Expected: fetchtools refuses it, leaves no `bin\pdftotext.exe`, and exits non-zero. Test: `TestFetchRefusesBadHash` (T2).
2. **`bin\pdftotext.exe` already present with the right hash.** Expected: no download. With a wrong hash: replaced or refused, never trusted. Test: `TestFetchSkipsGoodExisting`, `TestFetchReplacesBadExisting` (T2).
3. **A pre-release tag** (`v0.2.0-rc1`). Expected: exes are built, no MSI, and a warning. (T3, in the script.)
4. **Upgrade over an older install.** Expected: one entry in Programs and Features, and the ledger untouched. (T3: MajorUpgrade, and no component under LocalAppData.)
5. **The debug log names the version.** Expected: `finex 0.1.0 …`, or `finex dev` in a dev build. Test: T2.

---

### Task 1: Licence and notices (sonnet)

Owns: `LICENSE`, `THIRD-PARTY-NOTICES.txt`, `README.md`.

- `LICENSE` is the full GPL-3.0 text (copy it from `C:\Program Files\xpdf-tools-win-4.06\COPYING3` if that is GPL-3.0; otherwise from vid-to-gif's repo if it has it). Don't download it.
- `THIRD-PARTY-NOTICES.txt` lists every third-party component in the shipped MSI with its licence:
  - xpdf 4.06 pdftotext (GPL-2.0 or GPL-3.0, Glyph & Cog; source at xpdfreader.com);
  - every module in `go list -m all` that ends up in the binary. Use `go version -m dist/finex.exe` after a local build to list them;
  - the Go standard library (BSD-3-Clause).

  For MIT/BSD/ISC/Apache licences, include each licence text (from the module cache, `go env GOMODCACHE`). Follow vid-to-gif's notices file format.
- **README:** a short "Install" section (download the MSI from Releases; SmartScreen's "unknown publisher" warning; data lives in `%LOCALAPPDATA%\finex` and survives uninstall) and a "Licence" section.

### Task 2: Pinned pdftotext fetch and version wiring (sonnet)

Owns: `deps.json`, `build/fetchtools/` (Go, stdlib only, with tests), `cmd/finex/main.go` (version var), `cmd/finex/winres.json` (drop the hard-coded version), `internal/debuglog` (if the version is logged there), `docs/changelog/build.md` entries.

- `deps.json` holds `{"pdftotext": {"version": "4.06", "url": …, "entry": …, "sha256": …}}`.
- `go run ./build/fetchtools deps.json bin` reads it.
  - Skips when `bin\pdftotext.exe` already hashes right.
  - Otherwise downloads to a temp file, extracts the entry from the zip, checks the sha256, and only then renames it into place. On any failure it removes partial files and exits non-zero with a clear message.
  - The URL must be https.
- **Tests** (local `httptest` TLS server, synthetic zip): `TestFetchWritesVerifiedFile`, `TestFetchRefusesBadHash`, `TestFetchSkipsGoodExisting`, `TestFetchReplacesBadExisting`, `TestFetchMissingEntry`.
- **Version:**
  - `var version = "dev"` in `cmd/finex`;
  - the debug log's start line includes it;
  - `winres.json` keeps file and product version fields that `release.ps1` overrides; check go-winres v0.3.3's `make` flags (`--file-version`, `--product-version`) and use them. The dev default is 0.0.0.

### Task 3: WiX installer and release script (sonnet)

Owns: `installer/finex.wxs` (plus `installer/license.rtf` if the UI needs one), `release.ps1`, `.gitignore` (`bin/`, `dist/`, `*.wixpdb`), `docs/changelog/build.md` entries.

- **`installer/finex.wxs`:** adapt `vid2gif.wxs`.
  - New UpgradeCode GUID, stable forever; write it in the changelog.
  - Per-machine install, `ProgramFiles64Folder\finex`.
  - Files: `finex.exe`, `bin\pdftotext.exe`, `LICENSE`, `THIRD-PARTY-NOTICES.txt`.
  - A Start-menu shortcut, the ARP icon `cmd/finex/icon.ico`, and `MajorUpgrade` with a downgrade error.
  - The licence dialog shows the GPL (an RTF made from `LICENSE`).
  - Nothing under LocalAppData.
- **`release.ps1`:** adapt vid-to-gif's.
  1. Tag prompt and checks, including that no release already exists.
  2. Clear `dist\`, run `go run ./build/fetchtools deps.json bin`, then `npm ci && npm run build` in the frontend.
  3. `go generate` for the resources with the version flags, then `go build -trimpath -tags desktop,production -ldflags "-H windowsgui -s -w -X main.version=$ver" -o dist\finex.exe ./cmd/finex`.
  4. For an a.b.c tag, `wix build` to `dist\finex-$ver.msi`.
  5. `checksums.txt`, then the `y`-confirmed push and `gh release create`.
- **Verify** by building the MSI locally with a stand-in `bin\pdftotext.exe` and `dist\finex.exe` (run the `wix build` line by hand, not `release.ps1`). Report the MSI's size and that `wix build` succeeded. Don't install it.
