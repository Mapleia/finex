# Installer test: builds the MSI as 0.0.1 and 0.0.2, then installs, upgrades and
# uninstalls it per user and checks what each step leaves behind.
#
# FOR A THROWAWAY MACHINE ONLY (GitHub's runner, or Windows Sandbox): it really
# installs and uninstalls finex and reads and deletes HKCU\Software\finex. Do not
# run it on a PC you use. It refuses to run if finex is already installed or
# HKCU\Software\finex exists.
#
# Needs, from the repo root: dist\finex.exe, bin\pdftotext.exe (go run
# ./build/fetchtools deps.json bin) and `wix` 6.0.2 with WixToolset.UI.wixext and
# WixToolset.Util.wixext (docs/building.md). The installer screens aren't tested.
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot
$dist = Join-Path $root 'dist'
$exe = Join-Path $dist 'finex.exe'
$regKey = 'HKCU:\Software\finex'
$upgradeCode = if ((Get-Content "$PSScriptRoot\finex.wxs" -Raw) -match 'UpgradeCode="([^"]+)"') { $Matches[1] } else { throw 'FAIL: no UpgradeCode in finex.wxs' }
$msiApi = New-Object -ComObject WindowsInstaller.Installer
$checks = 0
$log = $null

function Versions { @($msiApi.RelatedProducts("{$upgradeCode}")) | ForEach-Object { $msiApi.ProductInfo($_, 'VersionString') } }
function Check($ok, $what) { if (-not $ok) { throw "FAIL: $what" }; $script:checks++; Write-Host "ok: $what" }
function Msi($argList) {
    $script:log = Join-Path $t "logs\msiexec-$((++$script:n)).log"
    $p = Start-Process msiexec.exe -ArgumentList "$argList /qn /l*v `"$script:log`"" -Wait -PassThru
    if ($p.ExitCode -notin 0, 3010) {
        Get-Content $script:log -Tail 80 -ErrorAction SilentlyContinue | Write-Host
        throw "FAIL: msiexec $argList exited $($p.ExitCode)"
    }
}
function Build($v, $appExe) {
    $out = Join-Path $dist "finex-$v.msi"
    wix build "$PSScriptRoot\finex.wxs" -ext WixToolset.UI.wixext -ext WixToolset.Util.wixext -arch x64 -pdbtype none -d Version=$v -d AppExe=$appExe -d AppIcon="$root\cmd\finex\icon.ico" -d ToolsDir="$root\bin" -o $out
    if ($LASTEXITCODE) { throw "FAIL: wix build $v" }
    $out
}
# What the app makes in the data folder (cmd\finex\main.go, internal\appcore,
# internal\ledger\backup.go, internal\debuglog, cmd\finex\paths.go).
$finexFiles = 'finex.db', 'finex.db-wal', 'finex.db-shm', 'finex.db-journal', '.finex-write-check-123'
$finexDirs = 'backups', 'logs', 'webview'
function Use($data) {
    New-Item -ItemType Directory "$data\backups", "$data\logs", "$data\webview\EBWebView\Default" -Force | Out-Null
    foreach ($f in $finexFiles) { Set-Content "$data\$f" "data $f" }
    Set-Content "$data\backups\finex-reset-20260102-030405.db" 'backup'
    Set-Content "$data\logs\finex-20260102-030405.log" 'log'
    Set-Content "$data\webview\EBWebView\Default\Cache" 'cache'
}
# Every file under a folder as "relative path = hash", to compare before and after.
function Snapshot($dir) {
    @(Get-ChildItem $dir -Recurse -Force -File | ForEach-Object { "$($_.FullName.Substring($dir.Length)) = $((Get-FileHash $_.FullName).Hash)" } | Sort-Object) -join "`n"
}
function RegValue($name) { (Get-ItemProperty $regKey -ErrorAction Stop).$name.TrimEnd('\') }

if (@(Versions).Count -or (Test-Path $regKey)) {
    throw 'finex is already installed on this machine (or HKCU\Software\finex exists). This test installs and uninstalls finex; run it only on a throwaway machine.'
}
if (-not (Test-Path $exe)) { throw "FAIL: $exe is missing; build it first (docs/building.md)" }
if (-not (Test-Path "$root\bin\pdftotext.exe")) { throw 'FAIL: bin\pdftotext.exe is missing; run go run ./build/fetchtools deps.json bin' }

# 0.0.2 gets a different exe (one byte appended; Windows ignores it), so the
# upgrade check can tell the files apart by hash
$exe2 = Join-Path $dist 'finex-test2.exe'
Copy-Item $exe $exe2
[IO.File]::AppendAllText($exe2, "`n")
$msi1 = Build '0.0.1' $exe
$msi2 = Build '0.0.2' $exe2

$t = Join-Path ([IO.Path]::GetTempPath()) "finex-msi-test-$([guid]::NewGuid().ToString('N').Substring(0, 8))"
$n = 0
try {
    New-Item -ItemType Directory "$t\logs" | Out-Null
    $dir = Join-Path $t 'a b\finex'
    $data = Join-Path $t 'my data'

    # 1. install 0.0.1 into chosen folders (one with a space)
    Msi "/i `"$msi1`" INSTALLFOLDER=`"$dir`" DATAFOLDER=`"$data`""
    Check (@(Versions).Count -eq 1 -and @(Versions)[0] -eq '0.0.1') 'one installed product, 0.0.1'
    foreach ($f in 'finex.exe', 'LICENSE', 'THIRD-PARTY-NOTICES.txt', 'bin\pdftotext.exe', 'bin\xpdf-README.txt', 'bin\xpdf-COPYING.txt', 'bin\xpdf-COPYING3.txt', 'bin\xpdf-pdftotext.txt') {
        Check (Test-Path "$dir\$f") "install: $f"
    }
    Check ((Get-FileHash "$dir\bin\pdftotext.exe").Hash -eq (Get-FileHash "$root\bin\pdftotext.exe").Hash) 'install: pdftotext.exe is the pinned build'
    Check (Test-Path $data -PathType Container) 'install: data folder exists'
    Check ((RegValue 'InstallDir') -eq $dir) 'install: registry InstallDir'
    Check ((RegValue 'DataDir') -eq $data) 'install: registry DataDir'

    # 3. what the app and the user leave in the data folder
    Use $data
    Set-Content "$data\keep-me.txt" 'not finex''s'
    New-Item -ItemType Directory "$data\other" | Out-Null
    Set-Content "$data\other\note.txt" 'not finex''s'
    $before = Snapshot $data

    # 4. upgrade to 0.0.2 without naming the folders: the registry supplies them
    Msi "/i `"$msi2`""
    Check (@(Versions).Count -eq 1 -and @(Versions)[0] -eq '0.0.2') 'upgrade: one installed product, 0.0.2'
    Check ((Get-FileHash "$dir\finex.exe").Hash -eq (Get-FileHash $exe2).Hash) 'upgrade: new exe in the same folder'
    foreach ($f in 'LICENSE', 'bin\pdftotext.exe') { Check (Test-Path "$dir\$f") "upgrade: $f still installed" }
    Check ((Snapshot $data) -eq $before) 'upgrade: every file in the data folder untouched (RemoveFile rows skipped)'
    Check ((RegValue 'InstallDir') -eq $dir -and (RegValue 'DataDir') -eq $data) 'upgrade: registry values unchanged'

    # 5. uninstall: finex's files go, the user's stay, so the data folder stays
    Msi "/x `"$msi2`""
    Check (@(Versions).Count -eq 0) 'uninstall: no product left'
    Check (-not (Test-Path $dir)) 'uninstall: install folder removed'
    foreach ($f in $finexFiles) { Check (-not (Test-Path "$data\$f")) "uninstall: $f removed" }
    foreach ($d in $finexDirs) { Check (-not (Test-Path "$data\$d")) "uninstall: $d\ removed" }
    Check ((Test-Path "$data\keep-me.txt") -and (Test-Path "$data\other\note.txt")) 'uninstall: unrelated file and folder survive'
    Check (Test-Path $data) 'uninstall: data folder stays, it isn''t empty'
    Check (-not (Test-Path $regKey)) 'uninstall: HKCU\Software\finex removed'

    # 6. a data folder holding only finex's files goes with them
    $dir2 = Join-Path $t 'finex2'
    $data2 = Join-Path $t 'data2'
    Msi "/i `"$msi2`" INSTALLFOLDER=`"$dir2`" DATAFOLDER=`"$data2`""
    Use $data2
    Msi "/x `"$msi2`""
    Check (-not (Test-Path $data2)) 'uninstall: data folder with only finex''s files is removed'
    Check (-not (Test-Path $dir2) -and -not (Test-Path $regKey)) 'uninstall: install folder and registry key removed'

    Write-Host "PASS: $checks checks"
} catch {
    if ($log) { Write-Host "last msiexec log: $log" }
    throw
} finally {
    # nothing was installed before the test (checked above), so any finex
    # product now is the test's own
    foreach ($code in @($msiApi.RelatedProducts("{$upgradeCode}"))) {
        $p = Start-Process msiexec.exe -ArgumentList "/x $code /qn" -Wait -PassThru
        if ($p.ExitCode -notin 0, 3010) { Write-Host "could not uninstall the test install $code (exit $($p.ExitCode))" -ForegroundColor Red }
    }
    Remove-Item $t -Recurse -Force -ErrorAction SilentlyContinue
}
