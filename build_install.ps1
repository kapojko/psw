# build_install.ps1 - build psw and install it (binary + engine + corpus + models).
#
# Requires: Windows, PowerShell 7 (pwsh), Go in PATH. Run from a cloned repo.
#
# Install:
#   pwsh build_install.ps1 [-ModelDir D:\Models] [-Copy]
#     -ModelDir  Directory scanned recursively for the models listed in models.psd1
#                (default D:\Models). At least one supported model must be found
#                and every model found is SHA256-verified against models.psd1.
#     -Copy      Copy the found models to %LOCALAPPDATA%\psw\models and point
#                the config there. Without -Copy the source -ModelDir itself is
#                configured (models are used in place, not copied).
#
# Uninstall:
#   pwsh build_install.ps1 -Uninstall
#     Removes C:\Programs\Util\psw.exe, C:\Programs\Util\engine\,
#     C:\Programs\Util\util\corpus\ and %LOCALAPPDATA%\psw\models.
#     User config (%APPDATA%\psw) is untouched.

[CmdletBinding()]
param(
    [string]$ModelDir = 'D:\Models',
    [switch]$Copy,
    [switch]$Uninstall
)

$ErrorActionPreference = 'Stop'

$scriptDir  = Split-Path -Parent $MyInvocation.MyCommand.Path
$binDir     = 'C:\Programs\Util'
$pswExe     = Join-Path $binDir 'psw.exe'
$engineSrc  = Join-Path $scriptDir 'engine\win-x64-cpu'
$engineSrcVK = Join-Path $scriptDir 'engine\win-x64-vk'
$engineDest = Join-Path $binDir 'engine\win-x64-cpu'
$engineDestVK = Join-Path $binDir 'engine\win-x64-vk'
$corpusSrc  = Join-Path $scriptDir 'util\corpus'
$corpusDest = Join-Path $binDir 'util\corpus'
$modelsDest = Join-Path $env:LOCALAPPDATA 'psw\models'
$configPath = Join-Path $env:APPDATA 'psw\config.json'

function Fail([string]$Message) {
    Write-Host "ERROR: $Message" -ForegroundColor Red
    exit 1
}

# ---------------------------------------------------------------- uninstall

if ($Uninstall) {
    # Best effort: stop an engine that was started from the installed binary.
    if (Test-Path $pswExe) {
        try {
            & $pswExe engine stop 2>$null | Out-Null
        } catch { }
    }
    Remove-Item $pswExe -Force -ErrorAction SilentlyContinue
    Remove-Item $engineDest -Recurse -Force -ErrorAction SilentlyContinue
    Remove-Item $engineDestVK -Recurse -Force -ErrorAction SilentlyContinue
    # Remove the now-empty engine\ parent as well (C:\Programs\Util itself stays:
    # other tools live there).
    $engineParent = Split-Path $engineDest -Parent
    $left = @(Get-ChildItem $engineParent -ErrorAction SilentlyContinue)
    if ($left.Count -eq 0) { Remove-Item $engineParent -Force -ErrorAction SilentlyContinue }
    Remove-Item $corpusDest -Recurse -Force -ErrorAction SilentlyContinue
    # Remove the now-empty util\ parent as well (C:\Programs\Util itself stays).
    $corpusParent = Split-Path $corpusDest -Parent
    $left = @(Get-ChildItem $corpusParent -ErrorAction SilentlyContinue)
    if ($left.Count -eq 0) { Remove-Item $corpusParent -Force -ErrorAction SilentlyContinue }
    Remove-Item $modelsDest -Recurse -Force -ErrorAction SilentlyContinue
    Write-Host "Uninstalled psw (binary, engine, corpus, models dir)."
    Write-Host "User config left untouched: $configPath"
    exit 0
}

# ------------------------------------------------------------------- models

$manifestPath = Join-Path $scriptDir 'models.psd1'
if (-not (Test-Path $manifestPath)) { Fail "manifest not found: $manifestPath" }
$manifest = Import-PowerShellDataFile $manifestPath

if (-not (Test-Path $ModelDir)) { Fail "model dir not found: $ModelDir" }

$found = @()
foreach ($m in $manifest.Models) {
    $hit = Get-ChildItem -Path $ModelDir -Recurse -File -Filter $m.Name -ErrorAction SilentlyContinue |
        Select-Object -First 1
    if ($hit) {
        $found += [pscustomobject]@{ Name = $m.Name; Path = $hit.FullName; Sha256 = $m.Sha256 }
    }
}
if ($found.Count -eq 0) {
    Fail ("no supported models found under {0} (looked for: {1})" -f
        $ModelDir, ($manifest.Models.Name -join ', '))
}

Write-Host "Found $($found.Count) supported model(s) under ${ModelDir}:"
foreach ($m in $found) {
    Write-Host "  $($m.Name)  ($($m.Path))"
    Write-Host "Verifying SHA256 ..."
    $actual = (Get-FileHash -Path $m.Path -Algorithm SHA256).Hash
    if ($actual -ine $m.Sha256) {
        Fail ("SHA256 mismatch for {0}:`n  expected {1}`n  actual   {2}" -f $m.Name, $m.Sha256, $actual)
    }
    Write-Host "  OK"
}

# --------------------------------------------------------------------- build

Write-Host "Building psw.exe ..."
Push-Location $scriptDir
try {
    go build -trimpath -ldflags "-s -w" -o psw.exe ./cmd/psw
    if ($LASTEXITCODE -ne 0) { Fail 'go build failed' }
}
finally {
    Pop-Location
}

# ------------------------------------------------------- binary + engine copy

if (-not (Test-Path $binDir)) {
    New-Item -ItemType Directory -Path $binDir | Out-Null
}
Copy-Item (Join-Path $scriptDir 'psw.exe') $pswExe -Force
Write-Host "Installed $pswExe"

New-Item -ItemType Directory -Path $engineDest -Force | Out-Null
Copy-Item (Join-Path $engineSrc '*') $engineDest -Force
Write-Host "Installed engine to $engineDest"

if (Test-Path $engineSrcVK) {
    New-Item -ItemType Directory -Path $engineDestVK -Force | Out-Null
    Copy-Item (Join-Path $engineSrcVK '*') $engineDestVK -Force
    Write-Host "Installed Vulkan engine to $engineDestVK"
}
else {
    Write-Host "Warning: Vulkan engine not found at $engineSrcVK (skipped; GPU device selection will not work)"
}

# -------------------------------------------------------------------- corpus
# The harness searches the corpus at runtime; LocateCorpusDir looks in
# <exe dir>\util\corpus first, so the installed binary works from any CWD.

if (-not (Test-Path (Join-Path $corpusSrc 'cmdlets.jsonl'))) {
    Fail "corpus not found: $corpusSrc (expected cmdlets.jsonl)"
}
New-Item -ItemType Directory -Path $corpusDest -Force | Out-Null
Copy-Item (Join-Path $corpusSrc 'cmdlets.jsonl') $corpusDest -Force
# recipes.jsonl is optional at runtime (LoadCorpus tolerates its absence).
Copy-Item (Join-Path $corpusSrc 'recipes.jsonl') $corpusDest -Force -ErrorAction SilentlyContinue
Write-Host "Installed corpus to $corpusDest"

# -------------------------------------------------------------------- models

if ($Copy) {
    New-Item -ItemType Directory -Path $modelsDest -Force | Out-Null
    foreach ($m in $found) {
        Write-Host "Copying $($m.Name) to $modelsDest ..."
        Copy-Item $m.Path $modelsDest -Force
    }
    $configuredModelDir = $modelsDest
}
else {
    $configuredModelDir = $ModelDir
}

# -------------------------------------------------------------------- config
# builtin.enabled=true + builtin.model_dir (always overwritten with the
# installer's choice); the rest of the user config is preserved.

if (Test-Path $configPath) {
    $cfg = (Get-Content $configPath -Raw) | ConvertFrom-Json -AsHashtable
}
else {
    $cfg = @{}
}
if (-not $cfg.Contains('providers') -or $null -eq $cfg['providers']) { $cfg['providers'] = @{} }
$providers = $cfg['providers']
if (-not $providers.Contains('builtin') -or $null -eq $providers['builtin']) {
    $providers['builtin'] = @{}
}
$providers['builtin']['enabled'] = $true
$providers['builtin']['model_dir'] = $configuredModelDir

New-Item -ItemType Directory -Path (Split-Path $configPath -Parent) -Force | Out-Null
($cfg | ConvertTo-Json -Depth 10) | Set-Content -Path $configPath -Encoding utf8
Write-Host "Updated $configPath (builtin.enabled=true, builtin.model_dir=$configuredModelDir)"

Write-Host "Done. Try: psw `"list the top 5 processes by memory`""
