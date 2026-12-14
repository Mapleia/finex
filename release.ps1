# Interactive release: build finex.exe and the MSI (with the pinned xpdf pdftotext inside), write checksums.txt, publish a GitHub release via gh.
# The release creates its tag on the pushed HEAD; push the commit first.
# Needs Go, npm, gh and WiX: dotnet tool install --global wix --version 6.0.2
#   wix extension add --global WixToolset.UI.wixext/6.0.2
# The first run downloads xpdf (about 20 MB, pinned by sha256 in deps.json).
$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot

# gh acts as Mapleia, the repo's owner, for this run only; the active gh account is left alone
$env:GH_TOKEN = gh auth token --user Mapleia
if ($LASTEXITCODE -or -not $env:GH_TOKEN) { throw "gh isn't logged in as Mapleia (gh auth login)" }
try {
    $tag = Read-Host 'Git tag (e.g. v0.1.0)'
    if ($tag -notmatch '^v?\d+\.\d+\.\d+$') { throw "'$tag' isn't a version tag like v0.1.0" }
    $released = gh release list --limit 1000 --json tagName --jq '.[].tagName'
    if ($LASTEXITCODE) { throw 'gh release list failed (is gh installed and logged in?)' }
    if ($released -contains $tag) { throw "A release for $tag already exists on GitHub" }
    # gh creates the tag at HEAD, so HEAD must already be on the remote
    if (-not (git branch -r --contains HEAD)) { throw 'HEAD is not pushed to origin; push it, then run this again' }
    if (git status --porcelain) { Write-Warning 'Working tree has uncommitted changes; the release is tagged at the last commit without them.' }

    $dist = Join-Path $PSScriptRoot 'dist'
    # a running dist\finex.exe can't be deleted; the error names it and stops the release here
    if (Test-Path $dist) { Remove-Item $dist -Recurse -Force }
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

    # the exe's icon and version info; rewrites the committed rsrc_windows_amd64.syso,
    # which is restored afterwards so a dev build never carries a release version
    Write-Host 'Building finex.exe...'
    try {
        go run github.com/tc-hib/go-winres@v0.3.3 make --in cmd/finex/winres.json --out cmd/finex/rsrc --arch amd64 --file-version $ver --product-version $ver
        if ($LASTEXITCODE) { throw 'go-winres failed' }
        # main.version is what the app reports as its version
        go build -trimpath -tags desktop,production -ldflags "-H windowsgui -s -w -X main.version=$ver" -o "$dist\finex.exe" ./cmd/finex
        if ($LASTEXITCODE) { throw 'go build failed' }
    } finally { git checkout -- cmd/finex/rsrc_windows_amd64.syso }

    Write-Host "Building finex-$ver.msi..."
    wix build installer\finex.wxs -ext WixToolset.UI.wixext -arch x64 -pdbtype none -d Version=$ver -d AppExe=dist\finex.exe -d AppIcon=cmd\finex\icon.ico -d ToolsDir=bin -o "dist\finex-$ver.msi"
    if ($LASTEXITCODE) { throw 'wix build failed (is WiX installed? see the top of this script)' }

    # sha256sum format; LF endings, no BOM
    $sums = Get-ChildItem $dist -File | ForEach-Object { "$((Get-FileHash $_.FullName -Algorithm SHA256).Hash.ToLower())  $($_.Name)" }
    [IO.File]::WriteAllText("$dist\checksums.txt", ($sums -join "`n") + "`n")
    $sums | Write-Host

    if ((Read-Host "Publish release $tag? [y/N]") -ne 'y') { Write-Host 'Aborted; artifacts are in dist/.'; return }

    gh release create $tag (Get-ChildItem $dist -File).FullName --title $tag --generate-notes --target (git rev-parse HEAD)
    if ($LASTEXITCODE) { throw 'gh release create failed' }
} finally { Remove-Item Env:GH_TOKEN -ErrorAction SilentlyContinue }
