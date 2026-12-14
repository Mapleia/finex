# Interactive release: build finex.exe and the MSI (with the pinned xpdf pdftotext inside), write checksums.txt, publish a GitHub release via gh.
# Needs Go, npm, gh and WiX: dotnet tool install --global wix --version 6.0.2
#   wix extension add --global WixToolset.UI.wixext/6.0.2
# The first run downloads xpdf (about 20 MB, pinned by sha256 in deps.json).
$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot

$tag = Read-Host 'Git tag (e.g. v0.1.0)'
if ($tag -notmatch '^v?\d+\.\d+\.\d+(-[\w.]+)?$') { throw "'$tag' doesn't look like a version tag" }
# A tag left over from a failed release (local, remote or both) is fine; only a published release blocks it.
$released = gh release list --limit 1000 --json tagName --jq '.[].tagName'
if ($LASTEXITCODE) { throw 'gh release list failed (is gh installed and logged in?)' }
if ($released -contains $tag) { throw "A release for $tag already exists on GitHub" }
$localTag = [bool](git tag -l $tag)
$remoteTag = [bool](git ls-remote --tags origin "refs/tags/$tag")
if ($localTag -or $remoteTag) { Write-Warning "Tag $tag already exists (local: $localTag, remote: $remoteTag) with no release; it will be reused where it points, and the files are built from the working tree." }
if (git status --porcelain) { Write-Warning 'Working tree has uncommitted changes; the release is tagged at the last commit without them.' }

$dist = Join-Path $PSScriptRoot 'dist'
# no SilentlyContinue: a running dist\finex.exe can't be deleted, and that should stop the release here
if (Test-Path $dist) {
    try { Remove-Item $dist -Recurse -Force -ErrorAction Stop }
    catch { throw "Can't clear dist\ ($($_.Exception.Message)). Close finex.exe if it is running from dist\ and retry." }
}
New-Item -ItemType Directory $dist | Out-Null

$env:GOOS = 'windows'; $env:GOARCH = 'amd64'
$ver = $tag.TrimStart('v')

# the MSI carries pdftotext: fetch the pinned one into bin\ (a no-op if already there)
Write-Host 'Fetching pdftotext...'
go run ./build/fetchtools deps.json bin
if ($LASTEXITCODE) { throw 'fetching pdftotext failed' }

Write-Host 'Building the page...'
Push-Location cmd/finex/frontend
try {
    npm ci
    if ($LASTEXITCODE) { throw 'npm ci failed' }
    npm run build
    if ($LASTEXITCODE) { throw 'npm run build failed' }
} finally { Pop-Location }

# the exe's icon and version info; rewrites the committed rsrc_windows_amd64.syso
Write-Host 'Building finex.exe...'
go run github.com/tc-hib/go-winres@v0.3.3 make --in cmd/finex/winres.json --out cmd/finex/rsrc --arch amd64 --file-version $ver --product-version $ver
if ($LASTEXITCODE) { throw 'go-winres failed' }
# main.version is what the app reports as its version
go build -trimpath -tags desktop,production -ldflags "-H windowsgui -s -w -X main.version=$ver" -o "$dist\finex.exe" ./cmd/finex
if ($LASTEXITCODE) { throw 'go build failed' }

# MSI versions are a.b.c only, so a pre-release tag (v0.1.0-rc1) ships the exe without an MSI
if ($ver -match '^\d+\.\d+\.\d+$') {
    Write-Host "Building finex-$ver.msi..."
    wix build installer\finex.wxs -ext WixToolset.UI.wixext -arch x64 -d Version=$ver -d AppExe=dist\finex.exe -d AppIcon=cmd\finex\icon.ico -d ToolsDir=bin -o "dist\finex-$ver.msi"
    if ($LASTEXITCODE) { throw 'wix build failed (is WiX installed? see the top of this script)' }
    Remove-Item "$dist\*.wixpdb"
} else {
    Write-Warning "'$tag' is not a.b.c, so no MSI is built for it."
}

# sha256sum format; LF endings, no BOM
$sums = Get-ChildItem $dist -File | ForEach-Object { "$((Get-FileHash $_.FullName -Algorithm SHA256).Hash.ToLower())  $($_.Name)" }
[IO.File]::WriteAllText("$dist\checksums.txt", ($sums -join "`n") + "`n")
$sums | Write-Host

if ((Read-Host "Push tag and publish release $tag? [y/N]") -ne 'y') { Write-Host 'Aborted; artifacts are in dist/.'; return }

# a remote-only tag is left alone: tagging here would put a second, different tag at HEAD
if (-not ($localTag -or $remoteTag)) { git tag $tag }
if (-not $remoteTag) {
    git push origin $tag
    if ($LASTEXITCODE) { throw 'git push failed' }
}
gh release create $tag (Get-ChildItem $dist -File).FullName --title $tag --generate-notes
if ($LASTEXITCODE) { throw 'gh release create failed' }
