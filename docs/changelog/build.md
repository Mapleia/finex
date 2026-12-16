# Build and dependencies

## Allowed dependencies

*Where:* `go.mod` · *Updated:* 2026-11-28

The project uses only:

- the Go standard library and `golang.org/x/*`
- `modernc.org/sqlite`, the pure-Go SQLite driver
- `github.com/wailsapp/wails/v2`, the desktop window
- xpdf `pdftotext` 4.06, an external program
- `github.com/tc-hib/go-winres` v0.3.3, a build-time tool that embeds the icon (see "The exe's icon"); it is not in `go.mod`
- `typescript` from npm, a dev-only compiler, pinned exactly in `cmd/finex/frontend/package-lock.json`
- WiX 6.0.2 with its UI and Util extensions, a build-time tool for the MSI (a dotnet global tool, not in `go.mod`)

Adding anything else needs the user's approval first. Go versions are pinned in `go.sum`, and `go mod verify` must pass. Nothing from npm ships in the app: `typescript` is a devDependency, and the app embeds only its output. Excel files are read with `archive/zip` and `encoding/xml`.

**Why:** the app handles financial statements, so every dependency is a security risk. The user asked for well-known, high-visibility packages only. The Go ones are the same ones the user's vid-to-gif app already ships, and none of them needs a C compiler. The user approved `typescript` on 2026-11-27 so the page can be type-checked against the Go types; it runs only at build time. The user approved WiX 6.0.2 on 2026-12-14 for the installer, the same version vid-to-gif uses; it ships nothing of its own.

## PDF text comes from xpdf `pdftotext` 4.06

*Where:* `internal/pdftext` · *Updated:* 2026-11-26

PDFs are turned into text by xpdf's `pdftotext` 4.06. It is run as `pdftotext -enc UTF-8 -eol unix <mode> file.pdf -`, where the mode is `-raw` for most statements and `-table` for Amex PDF. The exe is bundled with the app and pinned by sha256. It is found through `FINEX_PDFTOTEXT`, then `bin\pdftotext.exe` next to the app, then `PATH`.

**Why:** every PDF layout was verified against this tool's output during design, so its exact text is what the parsers expect. Poppler's `pdftotext` lays out text differently. xpdf is a single exe with no DLLs, which keeps bundling simple. Its `-table` mode keeps each Amex PDF row on one line, so the Amex parser doesn't need text positions.

## Line endings are normalized to LF, except test fixtures

*Where:* `.gitattributes` · *Updated:* 2026-11-26

`.gitattributes` sets `* text=auto eol=lf`, so files are stored and checked out with LF on Windows, whatever `core.autocrlf` says. Files under any `testdata/` folder are marked `-text` and are never converted.

**Why:** Without it, Windows autocrlf rewrites line endings and makes diffs noisy. Fixtures must stay byte-exact because parsers are tested against the exact text of a statement, and a changed line ending could change what a test proves.

## Wails v2.17.0, built without the CLI

*Where:* `go.mod`, `cmd/finex` · *Updated:* 2026-11-27

The window is `github.com/wailsapp/wails/v2` v2.17.0, the version vid-to-gif ships. The app is built with plain `go build -tags desktop,production -ldflags "-H windowsgui"` (full command in `docs/building.md`); the `wails` CLI isn't installed or used.

**Why:** the page's only build step is `tsc`, which npm runs, so the CLI would add a tool and nothing else. One version across both apps means one set of Wails behaviour to know.

## The page is compiled with `tsc`; the app embeds only what it loads

*Where:* `cmd/finex/frontend`, `cmd/finex/main.go` · *Updated:* 2026-11-27

`npm ci` then `npm run build` in `cmd/finex/frontend` runs `tsc`, which compiles `src/*.ts` to `js/`, except the `*.test.ts` files and `src/dev/` (the contrast check, used only by its test), and it emits nothing for the type-only `models.d.ts` and `api.d.ts`; `js/` holds only the modules the page loads. `js/` and `node_modules/` are git-ignored. `main.go` embeds `index.html`, `*.css` and `js/` only, never `src/`, `node_modules/` or the package files, so a Go build without `js/` fails at the embed pattern instead of shipping an empty page. `tsc` has `noEmitOnError`, so a type error leaves `js/` unchanged. `typescript` 7.0.2 installs its own native binary as an optional package for the platform (`@typescript/typescript-win32-x64` on Windows); `package-lock.json` lists one per platform.

**Why:** a page that crashes on a renamed Go field or a null list only fails at run time; typed against `models.d.ts` it fails at `npm run check`. Embedding named paths keeps build tooling out of the exe. No bundler: the browser loads the ES modules as `tsc` writes them.

## The exe's icon is embedded with go-winres

*Where:* `cmd/finex/icon.svg`, `icon-small.svg`, `icon.ico`, `winres.json`, `rsrc_windows_amd64.syso`, `main.go` · *Updated:* 2026-12-14

The icon is the "f over the rule" monogram. `icon.svg` is the full design (48, 64 and 256 px); `icon-small.svg` is the simplified one (16, 24 and 32 px). `icon.ico` packs all six sizes as PNG entries. `winres.json` embeds it as icon group 3, the group Wails loads for the window icon (`winc.AppIconID`), and as 32512 (`IDI_APPLICATION`, the window class icon); Explorer shows the first group, 3. It also sets the version info: product name `finex`, a plain description, no company, and version 0.0.0 as the dev default; a release build overrides both versions with `--file-version` and `--product-version` (see "The version comes from the release build"). The `//go:generate` line in `main.go` runs `go-winres` v0.3.3 through `go run pkg@version`, so `go.mod` and `go.sum` don't change. The generated `rsrc_windows_amd64.syso` is committed, and the Go linker picks it up on a plain `go build`.

**Why:** the exe and the window showed the default icon. go-winres is the tool vid-to-gif already uses for the same job, and it runs only at build time, so nothing from it ships. The user approved it on 2026-11-28.

## finex is GPL-3.0-or-later

*Where:* `LICENSE`, `README.md`, `THIRD-PARTY-NOTICES.txt`, `installer/license.rtf` · *Updated:* 2026-12-14

finex is "Copyright (C) 2026 Mapleia", under the GNU General Public License version 3 or, at the user's option, any later version. `LICENSE` is the bare GPL-3.0 text, which grants version 3 only, so the "or any later version" grant and the copyright line are stated in the README's Licence section, at the top of `THIRD-PARTY-NOTICES.txt` and in `installer/license.rtf`. `THIRD-PARTY-NOTICES.txt` lists the bundled xpdf `pdftotext` and the Go modules linked into the exe, each with its licence, and reproduces every licence text. `license.rtf` is a short hand-written notice (copyright, the grant, "the full text is `LICENSE` in the install folder", the bundled xpdf); it holds no copy of the GPL, so there is nothing to regenerate when `LICENSE` changes.

**Why:** the user chose a copyleft licence: anyone may use, share and even charge for finex, but whoever passes it on must give the source under the same licence. The MSI installs `LICENSE`, so the licence dialog doesn't need a second 680-line copy.

## pdftotext is pinned in `deps.json` and fetched by `build/fetchtools`

*Where:* `deps.json`, `build/fetchtools` · *Updated:* 2026-12-14

`deps.json` pins xpdf `pdftotext` 4.06: the Windows zip's https URL, the path of the exe inside it, and the sha256 of that extracted exe (not of the zip). `go run ./build/fetchtools deps.json bin` skips the download when `bin\pdftotext.exe` already has that hash; an existing file with another hash is removed before the download, so a failed fetch leaves no `pdftotext.exe`. The zip is read into memory (at most 128 MB; the real one is about 20 MB), the entry is read from it (at most 32 MB; the real one is about 2 MB), the hash is checked, and only then is the exe written to a temp file in `bin` and renamed into place. The zip isn't hash-pinned, so the caps are what stop a swapped download from filling the disk before the hash check; reading past a cap is an error. A URL that isn't https is refused before any request, and so is a redirect to anything but https. A `deps.json` that lists no tools is an error, so a misspelled key can't pass with nothing checked. The program is stdlib only and is run by the release workflow; the app never downloads anything. Tests use a synthetic zip on a local `httptest` TLS server, never the real URL.

**Why:** the exe is bundled into the installer, so a wrong or tampered file must never reach `bin`. Hashing the extracted exe (the file that ships) rather than the zip keeps the pin valid if xpdf repackages the zip, and a rename after verification means a crash can't leave a half-written exe that later passes for good. In-memory handling is the shortest code for two small files, and the caps keep it bounded. The same pin-and-verify approach vid-to-gif uses for ffmpeg.

## The version comes from the release build

*Where:* `cmd/finex/app.go`, `cmd/finex/winres.json` · *Updated:* 2026-12-14

`var version = "dev"` in `cmd/finex` is set by `-ldflags "-X main.version=<x.y.z>"`; the first debug-log line is `finex <version> on Windows ...`. The exe's version resource comes from `winres.json` (0.0.0 for dev builds); the release workflow runs `go-winres make --in winres.json --out rsrc --arch amd64 --file-version <x.y.z> --product-version <x.y.z>` (v0.3.3) before building, which replaces both the fixed and the string versions. The runner is discarded, so the committed `rsrc_windows_amd64.syso` is not restored.

**Why:** the version is written once, at release time, and flows to the exe's properties, the log and the installer, so nothing in the repo needs editing per release and a dev build can't pass for a release.

## The MSI installs per user, with the data folder chosen at install

*Where:* `installer/finex.wxs`, `installer/license.rtf`, `internal/repocheck/installer_test.go`, `third_party/xpdf/` · *Updated:* 2026-12-14

The MSI is `Scope="perUser"` (no admin) and installs to `%LOCALAPPDATA%\Programs\finex` by default: `finex.exe`, `LICENSE`, `THIRD-PARTY-NOTICES.txt`, and in `bin\` `pdftotext.exe` (the path the app looks in first after `FINEX_PDFTOTEXT`) with xpdf's own `xpdf-README.txt`, `xpdf-COPYING.txt`, `xpdf-COPYING3.txt` and `xpdf-pdftotext.txt` (the help text). Those four are committed unchanged in `third_party/xpdf/` (copied from the xpdf 4.06 tools zip; `.gitattributes` keeps their bytes as they are). xpdf's licence requires all of its documentation when unmodified binaries are redistributed, and the notices link the exact 4.06 source archive. The MSI adds a Start-menu shortcut and the ARP icon `cmd/finex/icon.ico`. `MajorUpgrade` replaces older versions, also one with the same version (a rebuilt release gets a new ProductCode, so without that there would be two entries in Programs and Features), and refuses a downgrade with a message.

The UpgradeCode is `BD412DC7-1086-4674-9253-7BBAF1541A06`. It identifies finex across versions and must never change. The manufacturer is `Mapleia`.

The UI is a copy of `WixUI_InstallDir`'s dialog set, inlined as `<UI Id="FinexUI">`, with one dialog added: welcome, licence, install folder, data folder (`DataDirDlg`, "Keep finex's data (ledger, backups, logs) in the folder below. It can't be changed after installing.", default `[INSTALLFOLDER]data\`, Change opens the standard browse dialog), verify, install. `INSTALLFOLDER` and `DATAFOLDER` are Directory ids, so the data folder follows the install folder until the data dialog's Next applies it. A major upgrade (`WIX_UPGRADE_DETECTED`) goes from the licence dialog straight to verify, skipping both folder dialogs. WixUI's own rows can't be overridden by condition, which is why the set is copied.

The `Settings` component writes `HKCU\Software\finex` values `InstallDir` and `DataDir` (trailing backslash), creates the data folder (`CreateFolder`) and changes no permissions. `RegistrySearch` preloads `INSTALLFOLDER` and `DATAFOLDER` from them (type raw, so a data folder the user deleted is recreated, never silently replaced by the default). A real uninstall deletes only what finex makes in the data folder: `finex.db`, `finex.db-wal`, `finex.db-shm`, `finex.db-journal` and a leftover `.finex-write-check-*` (`RemoveFile`), and `backups\`, `logs\` and `webview\` recursively (`util:RemoveFolderEx`). The data folder itself goes only if it is then empty (`RemoveFolder`), and the key goes too (`ForceDeleteOnUninstall`). Each deletion names a property (`FINEXDATA`, `FINEXBACKUPS`, `FINEXLOGS`, `FINEXWEBVIEW`) set from a third search, `FINEXDATADIR`, after AppSearch and before `Wix4RemoveFoldersEx_X64`, only when `FINEXDATADIR >> "\" AND REMOVE~="ALL" AND NOT UPGRADINGPRODUCTCODE`. An upgrade uninstalls the old version with `UPGRADINGPRODUCTCODE` set, and an unset property deletes nothing. If the user deletes `HKCU\Software\finex` by hand, an uninstall resolves `INSTALLFOLDER` to the default and leaves a custom install folder's files behind; the data is left alone. `internal/repocheck` checks the scope, the registry values and searches, the upgrade skip, that every deletion property carries that condition, that no `RemoveFolderEx` targets the data folder itself, and the exact names deleted.

**Why:** the user keeps apps on a non-system drive, and the data (the WebView2 cache grows to hundreds of MB) must follow. Per user avoids a shared ledger across Windows accounts; anyone else on the PC installs their own copy (decided 2026-12-14). The user wants uninstall to leave nothing finex made behind, and upgrades must never lose the ledger. The user can pick any folder, such as `D:\` or Documents, so a recursive delete of the data folder could wipe files finex doesn't own. `~=` compares case-insensitively, and the trailing-backslash check keeps `[FINEXDATADIR]logs\` from naming a sibling folder. Windows Settings uninstalls without dialogs, so there is no keep-my-data prompt; the README warns to export first. A local build (`dist\finex.exe`) with no registry key uses `%LOCALAPPDATA%\finex`, which the MSI never touches. The per-user ICE rules (ICE38, ICE43, ICE64) need an HKCU key path in every component and a `RemoveFolder` for each profile folder the package creates, so the files sit in two components (`App`, `Tools`) keyed by `HKCU\Software\finex\Components` values, with fixed GUIDs, and `Settings` removes the empty folders. `wix build` doesn't run validation; `wix msi validate` on the built MSI reports no errors (ICE91 per-user warnings, and ICE61 from same-version upgrades, are expected). The layout adapts vid-to-gif's `vid2gif.wxs`, minus its optional tool features.

**VM check, first install:** the data dialog's default should follow a changed install folder. If it shows a stale `...\Programs\finex\data\`, publish `DATAFOLDER=[INSTALLFOLDER]data\` on InstallDirDlg Next unless the user has changed the data folder.

## The installer is tested by a real install, upgrade and uninstall on CI

*Where:* `installer/test.ps1`, `.github/workflows/installer.yml` · *Updated:* 2026-12-14

The script builds the MSI as 0.0.1 and 0.0.2 (0.0.2 with a different exe), installs 0.0.1 into chosen install and data folders, creates every file and subfolder the app makes in the data folder plus an unrelated file and folder, upgrades to 0.0.2 without naming the folders, and uninstalls. It proves: the registry holds `InstallDir` and `DataDir`; the upgrade finds the folders from the registry, replaces the exe, and leaves every data file byte-identical (so the `RemoveFile` and `RemoveFolderEx` rows are skipped on upgrade); the uninstall removes the install folder, the key and only finex's files and subfolders, keeps the unrelated ones and so keeps the data folder; and in a second round a data folder holding only finex's files is removed. Each check throws on failure, and a failed `msiexec` prints the tail of its log. The script refuses to run if finex is installed or `HKCU\Software\finex` exists. The workflow builds the page and exe, fetches the pinned pdftotext, installs WiX 6.0.2 and runs the script; it has `contents: read` and the same three pinned actions as `release.yml`.

**Why:** the installer deletes user data on uninstall, which `internal/repocheck` can only check as text. A real run is the only proof of the deletion and upgrade behaviour. The user decided it runs only when `installer/**` (or the workflow) changes in a push to `main` or a pull request, or by manual dispatch, not on releases or other pushes, because the installer rarely changes and the run installs software. The installer screens aren't tested; they stay a manual check on a VM.

## A pushed version tag builds a draft release

*Where:* `.github/workflows/release.yml`, `docs/releases/` · *Updated:* 2026-12-15

Pushing a tag `vA.B.C` (MSI versions are numeric, so there are no pre-release tags) runs the workflow. It first calls `ci.yml` (see "CI runs the tests and writes a Go test summary"); the `release` job on `windows-latest` runs only if that passes. It rejects a tag that does not match `^v\d+\.\d+\.\d+$`, builds the page, fetches the pinned `pdftotext` into `bin\` (`go run ./build/fetchtools deps.json bin`), regenerates the exe's resources with the version through `go-winres`, builds `dist\finex.exe` with `-X main.version`, installs WiX 6.0.2 with `WixToolset.UI.wixext` 6.0.2, builds `dist\finex-<version>.msi` with `wix build -pdbtype none`, writes `checksums.txt` (sha256sum format, LF, no BOM) and runs `gh release create --draft --verify-tag --notes-file --generate-notes` with the exe, the MSI and the checksums. The private-sample tests skip themselves because the runner has no `FINEX_PRIVATE_SAMPLES`.

`docs/releases/vA.B.C.md` holds the notes, written by feature for users; the job stops before building when the tag's file is missing or empty. `gh` puts it above the changelog link GitHub generates.

The release is a draft: the user downloads the MSI from it, installs and tests it, and publishes the draft by hand. Only the `release` job has `contents: write`; the workflow default is `contents: read`, which the called `ci.yml` also asks for (a called workflow can't exceed its caller's permissions). There is no other permission or secret; `gh` authenticates with `github.token`. The tag reaches scripts through `env:` and is never expanded inside `run:` text, so a tag name can't inject commands. `actions/checkout`, `actions/setup-go` and `actions/setup-node` are pinned by full commit SHA, with the version in a comment; the build uses no other action, and no cache. The `release` job still builds the page (the exe embeds it) but doesn't test it again.

**Why:** the user tests the MSI before it is public, and GitHub doesn't run `release: published` workflows for drafts, so nothing downstream fires until the manual publish. Building in CI from a pushed tag means every release comes from a clean checkout of pushed code, in the order the build needs: the page before the exe, the resources before the exe, `pdftotext` before the MSI. A tag push also needs no local `gh` login or tag handling. Generated notes list only commits or a link, which doesn't tell a user what changed.

## CI runs the tests and writes a Go test summary

*Where:* `.github/workflows/ci.yml`, `build/testsummary/` · *Updated:* 2026-12-14

`ci.yml` runs on pushes to `main`, on pull requests and through `workflow_call`, so `release.yml` reuses the same steps instead of copying them. It builds and tests the page, runs `go vet`, then `go test -json -cover -count=1 ./... > gotest.json` and `go run ./build/testsummary gotest.json`. The step runs the summary even when tests fail and fails if either did. The page step adds a `Page tests: N passed, M failed` line from node's `pass` and `fail` counts and fails if they are missing.

`build/testsummary` reads the test2json events and appends Markdown to `GITHUB_STEP_SUMMARY` (stdout when unset): a header with totals, package count and mean coverage, a table with one row per package (counts, time, coverage and a ten-cell bar), a folded test list per package and the output of failed tests only. It prints one `::error` annotation per failed leaf test, with `file` and `line` taken from the first `file.go:N:` line of its output and mapped through the module path. A package that fails without a failed test (a build error) counts one failure and gets a package-level annotation. The exit status is non-zero on any failure, on a run with no test events and on unreadable input, so an empty or broken run can't pass.

**Why:** the summary is written in Go's standard library because the dependency rule allows no summary action or tool, and the only actions are the three already pinned. A failing test shows up on the run page and as an annotation without opening the log. Making the exit status check the run, not only `go test`'s, means a truncated or empty `gotest.json` fails instead of passing silently.
