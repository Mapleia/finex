# Packaging — design

**Status:** approved in chat, 2026-12-14. Plan 6.

## Why

finex is to be given to other people as a normal Windows app, under a licence that keeps it, and every version of it, free and open.

## Decisions (the user's)

- **Licence:** GPL-3.0-or-later, "Copyright (C) 2026 Mapleia". The user chose the GPL over a noncommercial licence: anyone may charge, but must pass on the source under the same licence.
- **Form:** an MSI built with WiX 6.0.2 (UI and Util extensions), like vid-to-gif. WiX is a build tool only and joins CLAUDE.md's list.

## Design

- **Licence files:**
  - `LICENSE`: the GPL-3.0 text.
  - **README:** a licence note and install instructions.
  - `THIRD-PARTY-NOTICES.txt`: xpdf pdftotext 4.06 (GPL, with where its source is), Wails, `modernc.org/sqlite` and its dependencies, `golang.org/x/*`, and Go itself. Each gets its licence text or the notice its licence asks for.
- **Pinned pdftotext:**
  - `deps.json` records xpdf 4.06's Windows zip URL (`https://dl.xpdfreader.com/xpdf-tools-win-4.06.zip`), the path inside it (`xpdf-tools-win-4.06/bin64/pdftotext.exe`) and the sha256 of that extracted exe: `11fdcebb19c91c7733d6067105a5b1c08f0dc4110de20dc11a66e7936b65d968`.
  - A Go program, `build/fetchtools` (stdlib only), downloads the zip, extracts that one file to `bin\pdftotext.exe`, and refuses it, leaving nothing behind, unless the sha256 matches. When `bin\pdftotext.exe` already has the right hash, it doesn't download.
  - The network is used only when building, never by the app.
- **Version:**
  - One tag (`v0.1.0`) sets `main.version` (via `-ldflags -X`).
  - The debug log reports it.
  - `release.ps1` passes it to go-winres for the file properties.
  - `winres.json` no longer hard-codes a version.
  - A dev build reports `dev`.
- **MSI** (`installer/finex.wxs`):
  - **Installs:** per machine, into `Program Files\finex`: `finex.exe`, `bin\pdftotext.exe`, `LICENSE` and `THIRD-PARTY-NOTICES.txt`.
  - **Adds:** a Start-menu shortcut, an uninstall entry with the app icon, and a major upgrade, so a new version replaces the old one.
  - **Never touches** `%LOCALAPPDATA%\finex`.
  - **Uses** Windows' built-in WebView2.
- **`release.ps1`:**
  - Asks for the tag; an a.b.c tag is needed for the MSI.
  - Clears `dist\`, runs fetchtools, regenerates the resources with the version, and builds `finex.exe` and `finex-<ver>.msi`.
  - Writes `checksums.txt` (sha256sum format).
  - Pushes the tag and publishes the GitHub release with `gh` only after the user types `y`.
  - It mirrors vid-to-gif's `release.ps1`.

## Not included

Code signing (SmartScreen will warn "unknown publisher"), auto-update, a version shown inside the app, other platforms.
