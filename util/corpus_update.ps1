# corpus_update.ps1 - maintains the curated PowerShell knowledge corpus (PLAN_local_bundle.md 1.1)
#
# The corpus is the repo-resident, machine-independent CURATED SOURCE (util/corpus/*.jsonl).
# The per-machine runtime cache (reflection + curated merge + machine state) is a later step
# (PLAN 1.2) and is NOT built here. No LLM anywhere except the explicit `author` subcommand.
#
# Subcommands:
#   update    (default) reflect Get-Command on this machine; add missing cmdlets as skeleton
#             records with empty description slots; refresh skeletons without losing curation;
#             sync recipe seeds. Purely mechanical, offline.
#   check     report how many items/slots are unfilled.
#   validate  mechanical gates on filled items: text gates (every mentioned cmdlet/parameter
#             name must resolve), static command checks under PowerShell 7 (pwsh)
#             (util/validate.ps1), and sandboxed execution of safe examples/recipes.
#   author    fill unfilled items with an LLM via the pi harness (must be in PATH):
#             pi -p --model <M>, one cmdlet card (or recipe) per run, result.json contract,
#             script-side re-validation is the hard gate. Requires -Limit and -Model.
#
# Examples:
#   pwsh -File util/corpus_update.ps1 update
#   pwsh -File util/corpus_update.ps1 check
#   pwsh -File util/corpus_update.ps1 validate -TempDir D:\Temp
#   pwsh -File util/corpus_update.ps1 author -Limit 2 -Model minimax/MiniMax-M3.1-Flash -Only Get-Date,Get-ChildItem -TempDir D:\Temp
#   pwsh -File util/corpus_update.ps1 author -Limit 3 -Model minimax/MiniMax-M3.1-Flash -Recipes -TempDir D:\Temp
#   pwsh -File util/corpus_update.ps1 author -Limit 100 -RetryFailed -Model minimax/MiniMax-M3.1-Flash -TempDir D:\Temp
#
# Runs under pwsh 7 or Windows PowerShell 5.1. All verdicts (syntax/execution) are produced
# by pwsh.exe (PowerShell 7) - the target engine (PLAN decision D11: 5.1 support dropped).
# author and validate require -TempDir <dir> (short, predictable paths for the pi harness).
param(
    [Parameter(Position = 0)][ValidateSet('update', 'check', 'validate', 'author')][string]$Subcommand = 'update',
    [int]$Limit = 0,
    [string]$Model = '',
    [string[]]$Only,
    [switch]$Recipes,
    [switch]$Force,
    [switch]$RetryFailed,
    [switch]$IncludeNonBuiltin,
    [int]$TimeoutSec = 600,
    [int]$ExampleTimeoutSec = 30,
    [string]$Thinking = '',
    [string]$TempDir = '',
    [switch]$Clean
)

$ErrorActionPreference = 'Stop'
$CorpusDir = Join-Path $PSScriptRoot 'corpus'
$CmdletsFile = Join-Path $CorpusDir 'cmdlets.jsonl'
$RecipesFile = Join-Path $CorpusDir 'recipes.jsonl'
$SeedsFile = Join-Path $CorpusDir 'recipe_seeds.jsonl'
$LogFile = Join-Path $CorpusDir 'author_log.jsonl'
$ValidateScript = Join-Path $PSScriptRoot 'validate.ps1'
$TempRoot = $null # set from -TempDir in main (author/validate only)
$Utf8Bom = New-Object System.Text.UTF8Encoding($true)

# ---------------------------------------------------------------- common parameters (boilerplate, no LLM)
$CommonParamDescriptions = [ordered]@{
    'Verbose'           = 'Shows detailed messages about what the command is doing.'
    'Debug'             = 'Shows programmer-level debug messages.'
    'ErrorAction'       = 'Controls the response to a non-terminating error (e.g. SilentlyContinue, Stop).'
    'WarningAction'     = 'Controls the response to a warning message.'
    'InformationAction' = 'Controls the response to an information message.'
    'ProgressAction'    = 'Controls the response to a progress record.'
    'ErrorVariable'     = 'Stores error objects in the specified variable.'
    'WarningVariable'   = 'Stores warning messages in the specified variable.'
    'InformationVariable' = 'Stores information messages in the specified variable.'
    'OutVariable'       = 'Stores output objects in the specified variable.'
    'OutBuffer'         = 'Buffers output objects before passing them down the pipeline.'
    'PipelineVariable'  = 'Stores the current pipeline element in the specified variable.'
}
$RiskParams = @('WhatIf', 'Confirm')

# ---------------------------------------------------------------- execution safety (hard gate, script-enforced)
# Examples/recipes execute ONLY if they cannot touch anything outside a fresh sandbox dir.
$DenyVerbs = @('Remove', 'Stop', 'Restart', 'Suspend', 'Resume', 'Reset', 'Clear', 'Disable', 'Enable',
    'Unregister', 'Register', 'Revoke', 'Grant', 'Block', 'Uninstall', 'Install', 'Send', 'Invoke',
    'Start', 'Publish', 'Save', 'Backup', 'Restore', 'Checkpoint', 'Switch', 'Update', 'Watch',
    'Trace', 'Debug', 'Use', 'Optimize', 'Repair', 'Resize', 'Initialize', 'Complete', 'Confirm',
    'Approve', 'Deny', 'Protect', 'Unprotect', 'Lock', 'Unlock', 'Hide', 'Show')
$AllowSet = @('Set-Content', 'Set-Location', 'Set-Variable', 'Set-Item', 'Set-Alias', 'Set-PSBreakpoint')
$AllowClear = @('Clear-Content', 'Clear-Variable', 'Clear-History', 'Clear-Host', 'Clear-Item', 'Clear-ItemProperty')
$AllowNew = @('New-Item', 'New-Object', 'New-TimeSpan', 'New-Guid', 'New-Variable', 'New-Alias')
$AllowAdd = @('Add-Content', 'Add-Member')
$AllowWrite = @('Write-Output', 'Write-Host', 'Write-Verbose', 'Write-Warning', 'Write-Error', 'Write-Debug', 'Write-Information', 'Write-Progress')
$AllowFormat = @('Format-Table', 'Format-List', 'Format-Wide', 'Format-Custom', 'Format-Hex')
$AllowExport = @('Export-Csv', 'Export-Clixml')
$AllowImport = @('Import-Csv', 'Import-Clixml')

function Test-ExampleSafety {
    # Returns '' when safe to execute in a sandbox, otherwise a reason (forces static_only).
    param([string]$CommandText)
    if ($CommandText -match '[A-Za-z]:[\\/]' -or $CommandText -match '\\\\' -or $CommandText -match '\.\.[\\/]') { return 'absolute or parent-relative path' }
    if ($CommandText -match '(?i)\$env:|\$HOME|\$PROFILE|~[\\/]') { return 'environment/user path reference' }
    if ($CommandText -match '(?i)\b(env|cert|hklm|hkcu|wsman|alias|function|variable|registry):') { return 'provider-drive qualified path' }
    if ($CommandText -match '\[(System\.)?(IO|Net|Diagnostics|ServiceProcess|Management\.Automation\.Runspaces)\.') { return '.NET type with side effects' }
    if ($CommandText -match '(?i)New-Object\s+(System\.)?(Net|IO|Diagnostics|ServiceProcess)\.') { return '.NET object with side effects' }
    if ($CommandText -match '(?i)\b(netsh|reg|cmd|shutdown|taskkill|sc|net|diskpart|bcdedit|powershell|pwsh|curl|wget)\b(\.exe)?\s') { return 'native system command' }
    $names = [regex]::Matches($CommandText, '\b([A-Z][A-Za-z0-9]*-[A-Z][A-Za-z0-9]*)\b') | ForEach-Object { $_.Value }
    foreach ($n in $names) {
        $verb = $n.Split('-')[0]
        if ($DenyVerbs -contains $verb) {
            $allowed = $false
            if ($verb -eq 'Set' -and $AllowSet -contains $n) { $allowed = $true }
            if ($verb -eq 'Clear' -and $AllowClear -contains $n) { $allowed = $true }
            if ($verb -eq 'New' -and $AllowNew -contains $n) { $allowed = $true }
            if ($verb -eq 'Add' -and $AllowAdd -contains $n) { $allowed = $true }
            if ($verb -eq 'Write' -and $AllowWrite -contains $n) { $allowed = $true }
            if ($verb -eq 'Format' -and $AllowFormat -contains $n) { $allowed = $true }
            if ($verb -eq 'Export' -and $AllowExport -contains $n) { $allowed = $true }
            if ($verb -eq 'Import' -and $AllowImport -contains $n) { $allowed = $true }
            if (-not $allowed) { return "unsafe cmdlet: $n" }
        }
    }
    return ''
}

# ---------------------------------------------------------------- jsonl helpers (UTF-8 BOM so PS 5.1 reads correctly)
function Read-Jsonl {
    param([string]$Path)
    if (-not (Test-Path -LiteralPath $Path)) { return @() }
    return @(Get-Content -LiteralPath $Path -Encoding UTF8 | Where-Object { $_.Trim() } | ForEach-Object { $_ | ConvertFrom-Json })
}
function Write-JsonlAtomic {
    param([string]$Path, $Rows)
    $dir = Split-Path -Parent $Path
    if (-not (Test-Path -LiteralPath $dir)) { New-Item -ItemType Directory -Path $dir -Force | Out-Null }
    $lines = @($Rows | ForEach-Object { ConvertTo-Json $_ -Compress -Depth 12 })
    $tmp = "$Path.tmp"
    [System.IO.File]::WriteAllLines($tmp, [string[]]$lines, $Utf8Bom)
    Move-Item -LiteralPath $tmp -Destination $Path -Force
}
# ---------------------------------------------------------------- reflection skeleton
function Get-BuiltinFlag {
    # Tier-1 whitelist (PLAN D12): the modules whose commands are curated and shipped.
    # = the pwsh-shipped modules + the in-box Windows networking query modules. Deliberately NOT
    # listed: NetAdapter (78 commands) and NetSecurity (106) - configuration/RDMA/QoS/firewall
    # surfaces, rarely the answer to a "give me the command" question; they stay tier-2 (runtime
    # name-only reflection lines). Promoting a module = add its name here, run `update`, then
    # author the new empty cards.
    param([string]$ModuleName)
    if ($ModuleName -like 'Microsoft.PowerShell.*') { return $true }
    return @('CimCmdlets', 'Microsoft.WSMan.Management', 'PSReadLine', 'PackageManagement', 'PowerShellGet', 'ThreadJob', 'PSDiagnostics',
        'NetTCPIP', 'NetConnection', 'DnsClient') -contains $ModuleName
}

function Get-MachineSkeleton {
    # Tier-1 whitelist (Get-BuiltinFlag, PLAN D12): pwsh-shipped modules plus the in-box Windows
    # networking query modules are curated/shipped.
    # Everything else - exotic Windows modules, dev tools, profile/session functions, this
    # script's own functions - is excluded at the source. Runtime reflection covers local
    # modules with name-only lines (coverage fallback). Module-less junk (A:, oss, script
    # functions) drops out by definition, no origin-chasing needed.
    $aliasesByTarget = @{}
    Get-Command -CommandType Alias -ErrorAction SilentlyContinue | ForEach-Object {
        $target = $null
        if ($_.ResolvedCommand) { $target = $_.ResolvedCommand.Name }
        if ($target) {
            if (-not $aliasesByTarget.ContainsKey($target)) { $aliasesByTarget[$target] = @() }
            $aliasesByTarget[$target] += $_.Name
        }
    }
    $out = @()
    Get-Command -CommandType Cmdlet, Function -ErrorAction SilentlyContinue |
        Where-Object { Get-BuiltinFlag $_.Source } |
        Sort-Object Name | ForEach-Object {
        $info = $_
        $module = ''
        if ($info.Source) { $module = $info.Source }
        $moduleVersion = ''
        if ($info.Module) { $moduleVersion = [string]$info.Module.Version }
        $params = @()
        $paramMap = $null
        try { $paramMap = $info.Parameters } catch { $paramMap = $null }
        if (($null -eq $paramMap -or $paramMap.Count -eq 0) -and $info.Source) {
            # Bulk enumeration of not-yet-imported modules yields empty parameter metadata;
            # per-name lookup auto-loads the module and fills it in. It also exposes PHANTOMS:
            # names listed in a stale manifest but absent from the PS7 binary (CimCmdlets'
            # Export/Import-BinaryMiLog) - unresolvable after autoload, they can never execute
            # under PS7 and must not enter the corpus.
            try { $fresh = Get-Command -Name $info.Name -ErrorAction Stop } catch { return }
            if (-not $fresh) { return }
            $f = @($fresh)[0] # a name can resolve to several commands (module path duplicates)
            if ($null -ne $f.Parameters -and $f.Parameters.Count -gt 0) {
                $paramMap = $f.Parameters
                if ($f.Module) { $moduleVersion = [string]$f.Module.Version }
            }
        }
        if ($paramMap) {
            foreach ($key in ($paramMap.Keys | Sort-Object)) {
                $pm = $paramMap[$key]
                $typeName = ''
                try { $typeName = $pm.ParameterType.Name } catch { $typeName = '?' }
                $pal = @()
                try { $pal = @($pm.Aliases) } catch { $pal = @() }
                $isCommon = $CommonParamDescriptions.Contains($key)
                $desc = ''
                if ($isCommon) { $desc = $CommonParamDescriptions[$key] }
                $params += [pscustomobject][ordered]@{
                    name = $key; type = $typeName; aliases = $pal; common = $isCommon; description = $desc
                }
            }
        }
        $al = @()
        if ($aliasesByTarget.ContainsKey($info.Name)) { $al = @($aliasesByTarget[$info.Name] | Sort-Object) }
        $out += [pscustomobject][ordered]@{
            name = $info.Name
            command_type = [string]$info.CommandType
            module = $module
            module_version = $moduleVersion
            builtin = (Get-BuiltinFlag $module)
            aliases = $al
            description = ''
            parameters = $params
            examples = @()
            status = 'empty'
            filled_by = ''
            filled_at = ''
            problems = @()
        }
    }
    # same command can appear twice (pwsh + Windows PowerShell module paths); keep richest metadata
    $dedup = @{}
    foreach ($s in $out) {
        if (-not $dedup.ContainsKey($s.name) -or @($s.parameters).Count -gt @($dedup[$s.name].parameters).Count) { $dedup[$s.name] = $s }
    }
    return @($dedup.Keys | Sort-Object | ForEach-Object { $dedup[$_] })
}

# ---------------------------------------------------------------- update
function Invoke-Update {
    $existing = Read-Jsonl $CmdletsFile
    $byName = @{}
    foreach ($r in $existing) { $byName[$r.name] = $r }
    $skeleton = Get-MachineSkeleton
    if (@($skeleton).Count -eq 0) { throw 'update: reflection returned no commands - aborting, corpus untouched' }
    $added = 0; $refreshed = 0
    foreach ($s in $skeleton) {
        if (-not $byName.ContainsKey($s.name)) {
            $byName[$s.name] = $s
            $added++
            continue
        }
        $cur = $byName[$s.name]
        $cur.command_type = $s.command_type
        $cur.module = $s.module
        $cur.module_version = $s.module_version
        $cur.builtin = $s.builtin
        $cur.aliases = $s.aliases
        # union parameters: keep curated descriptions by name; keep params absent on this machine
        $oldParams = @{}
        foreach ($p in $cur.parameters) { $oldParams[$p.name] = $p }
        $merged = @()
        foreach ($p in $s.parameters) {
            if ($oldParams.ContainsKey($p.name)) {
                $old = $oldParams[$p.name]
                $old.type = $p.type
                $old.aliases = $p.aliases
                $old.common = $p.common
                if ($p.common) { $old.description = $p.description }
                $merged += $old
                $oldParams.Remove($p.name)
            } else { $merged += $p }
        }
        foreach ($key in ($oldParams.Keys | Sort-Object)) { $merged += $oldParams[$key] }
        $cur.parameters = @($merged | Sort-Object { $_.name })
        $refreshed++
    }
    # prune: records absent from the whitelisted PS7-available skeleton are out-of-scope,
    # junk or phantoms. All allowlisted modules ship with pwsh on Windows, so absence means
    # genuinely unavailable - safe to drop (curated tier-1 content always survives).
    $skNames = New-Object 'System.Collections.Generic.HashSet[string]' ([System.StringComparer]::OrdinalIgnoreCase)
    foreach ($s in $skeleton) { [void]$skNames.Add($s.name) }
    $pruned = @($byName.Keys | Where-Object { -not $skNames.Contains($_) } | Sort-Object)
    foreach ($k in $pruned) { $byName.Remove($k) }
    $rows = @($byName.Keys | Sort-Object | ForEach-Object { $byName[$_] })
    Write-JsonlAtomic $CmdletsFile $rows
    # sync recipe seeds (preserve filled records by id)
    $seeds = Read-Jsonl $SeedsFile
    $curRecipes = Read-Jsonl $RecipesFile
    $recipeById = @{}
    foreach ($r in $curRecipes) { $recipeById[$r.id] = $r }
    $recipeRows = @()
    foreach ($seed in $seeds) {
        if ($recipeById.ContainsKey($seed.id)) {
            $cur = $recipeById[$seed.id]
            $cur.family = $seed.family
            $cur.task = $seed.task
            $recipeRows += $cur
        } else {
            $recipeRows += [pscustomobject][ordered]@{
                id = $seed.id; family = $seed.family; task = $seed.task
                command = ''; fixture = ''; assert = ''; explanation = ''
                static_only = [bool]$seed.static_only
                status = 'empty'; filled_by = ''; filled_at = ''; problems = @()
            }
        }
    }
    Write-JsonlAtomic $RecipesFile $recipeRows
    "update: +$added new, $refreshed refreshed, -$($pruned.Count) pruned, $($rows.Count) cmdlets total; $($recipeRows.Count) recipes"
    if ($pruned.Count -gt 0 -and $pruned.Count -le 20) { "  pruned: $($pruned -join ', ')" }
    elseif ($pruned.Count -gt 20) { "  pruned (first 20): $(($pruned | Select-Object -First 20) -join ', ') ..." }
}

# ---------------------------------------------------------------- check
function Invoke-Check {
    $cmdlets = Read-Jsonl $CmdletsFile
    $recipes = Read-Jsonl $RecipesFile
    $builtin = @($cmdlets | Where-Object { $_.builtin })
    "cmdlets: $($cmdlets.Count) total, $($builtin.Count) built-in Microsoft"
    foreach ($set in @(@('all', $cmdlets), @('built-in', $builtin))) {
        $label = $set[0]; $rows = $set[1]
        $byStatus = $rows | Group-Object status | Sort-Object Name
        $line = ($byStatus | ForEach-Object { "$($_.Name)=$($_.Count)" }) -join ' '
        "  [$label] status: $line"
        $emptyIndex = @($rows | Where-Object { -not $_.description }).Count
        $emptyParams = 0; $totalParams = 0
        foreach ($r in $rows) {
            foreach ($p in $r.parameters) {
                if ($p.common) { continue }
                $totalParams++
                if (-not $p.description) { $emptyParams++ }
            }
        }
        $exCount = @($rows | ForEach-Object { @($_.examples).Count } | Measure-Object -Sum).Sum
        "  [$label] unfilled: index=$emptyIndex parameters=$emptyParams/$totalParams; examples=$exCount"
    }
    $rByStatus = $recipes | Group-Object status | Sort-Object Name
    "recipes: $($recipes.Count) total; " + (($rByStatus | ForEach-Object { "$($_.Name)=$($_.Count)" }) -join ' ')
}

# ---------------------------------------------------------------- text gates (mechanical, no LLM)
function Get-KnownNames {
    param($Cmdlets)
    $set = New-Object 'System.Collections.Generic.HashSet[string]' ([System.StringComparer]::OrdinalIgnoreCase)
    foreach ($r in $Cmdlets) {
        [void]$set.Add($r.name)
        foreach ($a in $r.aliases) { [void]$set.Add($a) }
    }
    return $set
}
function Test-TextGates {
    # Every Verb-Noun token with an approved verb must resolve; every -Param mention must
    # resolve against the owning cmdlet, common/risk params, or a cmdlet mentioned in the text.
    param([string]$Text, [string]$Context, $OwnRecord, $CmdletsByName, $KnownNames, $ApprovedVerbs)
    $problems = @()
    if (-not $Text) { return $problems }
    if ($Text -match "[\r\n]") { $problems += "$Context : description must be one line" }
    if ($Text.Length -gt 200) { $problems += "$Context : description too long ($($Text.Length) > 200 chars)" }
    $allowedParams = New-Object 'System.Collections.Generic.HashSet[string]' ([System.StringComparer]::OrdinalIgnoreCase)
    foreach ($k in $CommonParamDescriptions.Keys) { [void]$allowedParams.Add($k) }
    foreach ($k in $RiskParams) { [void]$allowedParams.Add($k) }
    if ($OwnRecord) { foreach ($p in $OwnRecord.parameters) { [void]$allowedParams.Add($p.name) } }
    $mentioned = [regex]::Matches($Text, '\b([A-Z][A-Za-z0-9]*-[A-Z][A-Za-z0-9]*)\b') | ForEach-Object { $_.Value }
    foreach ($m in $mentioned) {
        if ($KnownNames.Contains($m)) {
            if ($CmdletsByName.ContainsKey($m)) {
                foreach ($p in $CmdletsByName[$m].parameters) { [void]$allowedParams.Add($p.name) }
            }
        } elseif ($ApprovedVerbs.Contains($m.Split('-')[0])) {
            $problems += "$Context : unresolved cmdlet name in text: $m"
        }
    }
    $paramMentions = [regex]::Matches($Text, '(?<![A-Za-z0-9_])-([A-Z][A-Za-z0-9]*)\b') | ForEach-Object { $_.Groups[1].Value }
    foreach ($pm in $paramMentions) {
        if (-not $allowedParams.Contains($pm)) { $problems += "$Context : unresolved parameter mention: -$pm" }
    }
    return $problems
}

# ---------------------------------------------------------------- static + execution batches (verdicts under PS7)
function Invoke-StaticBatch {
    # $Tasks: [{id, command}]. Returns hashtable id -> string[] problems. Engine: pwsh.exe (PS7).
    param($Tasks, [string]$Engine = 'pwsh.exe')
    $result = @{}
    if (@($Tasks).Count -eq 0) { return $result }
    $dir = Join-Path $TempRoot ('static-' + [guid]::NewGuid().ToString('N').Substring(0, 8))
    New-Item -ItemType Directory -Path $dir -Force | Out-Null
    $rowsFile = Join-Path $dir 'rows.jsonl'
    Write-JsonlAtomic $rowsFile @($Tasks | ForEach-Object { [pscustomobject]@{ id = $_.id; command = $_.command } })
    $exe = (Get-Command $Engine -ErrorAction Stop).Source
    $out = & $exe -NoProfile -File $ValidateScript -Results $rowsFile -Json 2>$null
    foreach ($line in $out) {
        if (-not $line.Trim()) { continue }
        $v = $line | ConvertFrom-Json
        $result[$v.id] = @($v.problems)
    }
    Remove-Item -LiteralPath $dir -Recurse -Force -ErrorAction SilentlyContinue
    return $result
}

function Invoke-ExecutionBatch {
    # $Tasks: [{id, command, fixture?, assert?}]. Each runs in a fresh sandbox dir under PS7,
    # inside a job with a timeout. Returns hashtable id -> @{ok; error}.
    param($Tasks, [int]$PerItemTimeoutSec = 30, [int]$Attempt = 1)
    $result = @{}
    if (@($Tasks).Count -eq 0) { return $result }
    $runDir = Join-Path $TempRoot ('exec-' + [guid]::NewGuid().ToString('N').Substring(0, 8))
    New-Item -ItemType Directory -Path $runDir -Force | Out-Null
    $tasksFile = Join-Path $runDir 'tasks.jsonl'
    $withDirs = @()
    $i = 0
    foreach ($t in $Tasks) {
        $i++
        $safeId = ($t.id -replace '[^A-Za-z0-9_.-]', '_')
        $d = Join-Path $runDir ("$i-$safeId")
        $m = Join-Path $runDir ("meta-$i-$safeId")
        $row = [ordered]@{ id = $t.id; dir = $d; meta = $m; command = $t.command }
        if ($t.PSObject.Properties['fixture']) { $row['fixture'] = $t.fixture }
        if ($t.PSObject.Properties['assert']) { $row['assert'] = $t.assert }
        $withDirs += [pscustomobject]$row
    }
    Write-JsonlAtomic $tasksFile $withDirs
    $wrapper = Join-Path $runDir 'wrapper.ps1'
    $wrapperText = @'
param([string]$TasksFile, [int]$TimeoutSec = 30)
$ErrorActionPreference = 'Stop'
$rows = Get-Content -LiteralPath $TasksFile -Encoding UTF8 | Where-Object { $_.Trim() } | ForEach-Object { $_ | ConvertFrom-Json }
foreach ($r in $rows) {
    $dir = [string]$r.dir
    $meta = [string]$r.meta
    New-Item -ItemType Directory -Path $dir -Force | Out-Null
    New-Item -ItemType Directory -Path $meta -Force | Out-Null
    # plumbing lives OUTSIDE the sandbox: _output.txt held open by redirection would otherwise
    # be picked up by examples enumerating the working dir (e.g. Get-ChildItem -Filter '*.txt')
    $verdict = Join-Path $meta '_verdict.txt'
    $outFile = Join-Path $meta '_output.txt'
    $cmdFile = Join-Path $meta '_command.ps1'
    Set-Content -LiteralPath $cmdFile -Value ([string]$r.command) -Encoding UTF8
    $fixFile = $null; $assFile = $null
    if ($r.PSObject.Properties['fixture'] -and $r.fixture) {
        $fixFile = Join-Path $meta '_fixture.ps1'
        Set-Content -LiteralPath $fixFile -Value ([string]$r.fixture) -Encoding UTF8
    }
    if ($r.PSObject.Properties['assert'] -and $r.assert) {
        $assFile = Join-Path $meta '_assert.ps1'
        Set-Content -LiteralPath $assFile -Value ([string]$r.assert) -Encoding UTF8
    }
    $job = Start-Job -ScriptBlock {
        param($d, $cf, $ff, $af, $vf, $of)
        Set-Location -LiteralPath $d
        $ErrorActionPreference = 'Stop'
        try {
            if ($ff) {
                $LASTEXITCODE = 0
                & $ff *> $of
                if ($LASTEXITCODE -ne 0) { throw "fixture exit $LASTEXITCODE" }
            }
            $LASTEXITCODE = 0
            & $cf *>> $of
            if ($LASTEXITCODE -ne 0) { throw "command exit $LASTEXITCODE" }
            if ($af) {
                $LASTEXITCODE = 0
                & $af *>> $of
                if ($LASTEXITCODE -ne 0) { throw "assert exit $LASTEXITCODE" }
            }
            Set-Content -LiteralPath $vf -Value 'OK' -Encoding UTF8
        } catch {
            Set-Content -LiteralPath $vf -Value ('ERR: ' + $_.Exception.Message) -Encoding UTF8
        }
    } -ArgumentList $dir, $cmdFile, $fixFile, $assFile, $verdict, $outFile
    $done = Wait-Job $job -Timeout $TimeoutSec
    if (-not $done) {
        Stop-Job $job -ErrorAction SilentlyContinue
        Set-Content -LiteralPath $verdict -Value 'ERR: timeout' -Encoding UTF8
    }
    Remove-Job $job -Force -ErrorAction SilentlyContinue
    $v = 'ERR: no verdict'
    if (Test-Path -LiteralPath $verdict) { $v = (Get-Content -LiteralPath $verdict -Raw -Encoding UTF8).Trim() }
    [pscustomobject]@{ id = [string]$r.id; ok = ($v -eq 'OK'); error = $(if ($v -eq 'OK') { '' } else { $v }) } | ConvertTo-Json -Compress
}
'@
    [System.IO.File]::WriteAllText($wrapper, $wrapperText, $Utf8Bom)
    $exe = (Get-Command 'pwsh.exe' -ErrorAction Stop).Source
    $out = & $exe -NoProfile -File $wrapper -TasksFile $tasksFile -TimeoutSec $PerItemTimeoutSec 2>$null
    foreach ($line in $out) {
        if (-not $line.Trim()) { continue }
        $v = $line | ConvertFrom-Json
        $result[$v.id] = @{ ok = [bool]$v.ok; error = [string]$v.error }
    }
    # transient file locks (AV/indexer on freshly created sandbox files): retry once in fresh dirs
    if ($Attempt -lt 2) {
        $retry = @($Tasks | Where-Object { $result.ContainsKey($_.id) -and -not $result[$_.id].ok -and $result[$_.id].error -match 'being used by another process' })
        if ($retry.Count -gt 0) {
            Start-Sleep -Seconds 2
            $again = Invoke-ExecutionBatch -Tasks $retry -PerItemTimeoutSec $PerItemTimeoutSec -Attempt 2
            foreach ($id in $again.Keys) { $result[$id] = $again[$id] }
        }
    }
    # keep sandbox dirs for inspection; they live in %TEMP%
    return $result
}

# ---------------------------------------------------------------- validate pipeline (shared by validate + author)
function Invoke-CorpusValidation {
    # Mutates records: status filled->verified on clean pass, problems recorded otherwise.
    # Returns a summary object. Caller saves the corpus files.
    param($Cmdlets, $RecipeRows)
    $allCmdlets = Read-Jsonl $CmdletsFile
    $byName = @{}
    foreach ($r in $allCmdlets) { $byName[$r.name] = $r }
    $known = Get-KnownNames $allCmdlets
    $verbs = New-Object 'System.Collections.Generic.HashSet[string]' ([System.StringComparer]::OrdinalIgnoreCase)
    Get-Verb | ForEach-Object { [void]$verbs.Add($_.Verb) }

    $problemsById = @{}
    $addProblem = {
        param($id, $msg)
        if (-not $problemsById.ContainsKey($id)) { $problemsById[$id] = @() }
        $problemsById[$id] += $msg
    }
    # safety forcing is a normal outcome (note), not a defect - it must not block 'verified'
    $notesById = @{}
    $addNote = {
        param($id, $msg)
        if (-not $notesById.ContainsKey($id)) { $notesById[$id] = @() }
        $notesById[$id] += $msg
    }

    $staticTasks = @()
    $execTasks = @()
    $checkedCmdlets = @($Cmdlets | Where-Object { $_.status -ne 'empty' -or $_.description })
    foreach ($r in $checkedCmdlets) {
        $id = 'cmdlet:' + $r.name
        foreach ($p in @(Test-TextGates -Text $r.description -Context "$($r.name) index" -OwnRecord $r -CmdletsByName $byName -KnownNames $known -ApprovedVerbs $verbs)) { & $addProblem $id $p }
        foreach ($p in $r.parameters) {
            if ($p.common) { continue }
            if ($r.status -ne 'empty' -and [string]::IsNullOrWhiteSpace($p.description)) { & $addProblem $id "unfilled parameter description: -$($p.name)" }
            foreach ($msg in @(Test-TextGates -Text $p.description -Context "$($r.name) -$($p.name)" -OwnRecord $r -CmdletsByName $byName -KnownNames $known -ApprovedVerbs $verbs)) { & $addProblem $id $msg }
        }
        if ($r.status -ne 'empty' -and @($r.examples).Count -eq 0) { & $addProblem $id 'no examples' }
        $i = 0
        foreach ($ex in $r.examples) {
            $i++
            $exId = "ex:$($r.name):$i"
            $staticTasks += [pscustomobject]@{ id = $exId; command = $ex.command }
            $reason = Test-ExampleSafety $ex.command
            if ($reason -and -not $ex.static_only) {
                $ex.static_only = $true
                & $addNote $id "example $i forced static_only ($reason)"
            }
            $fixReason = ''
            if ($ex.PSObject.Properties['fixture'] -and $ex.fixture) { $fixReason = Test-ExampleSafety $ex.fixture }
            if ($fixReason -and -not $ex.static_only) {
                $ex.static_only = $true
                & $addNote $id "example $i fixture forced static_only ($fixReason)"
            }
            if (-not $ex.static_only -and -not $reason -and -not $fixReason) {
                $t = [pscustomobject]@{ id = $exId; command = $ex.command }
                if ($ex.PSObject.Properties['fixture'] -and $ex.fixture) { $t | Add-Member -NotePropertyName fixture -NotePropertyValue $ex.fixture }
                $execTasks += $t
            }
        }
    }
    $checkedRecipes = @($RecipeRows | Where-Object { $_.status -ne 'empty' -or $_.command })
    foreach ($r in $checkedRecipes) {
        $id = 'recipe:' + $r.id
        foreach ($p in @(Test-TextGates -Text $r.explanation -Context "recipe $($r.id)" -OwnRecord $null -CmdletsByName $byName -KnownNames $known -ApprovedVerbs $verbs)) { & $addProblem $id $p }
        if (-not $r.command) { & $addProblem $id 'empty command'; continue }
        $staticTasks += [pscustomobject]@{ id = "rc:$($r.id)"; command = $r.command }
        $reason = Test-ExampleSafety $r.command
        if ($reason) {
            if (-not $r.static_only) { $r.static_only = $true; & $addNote $id "forced static_only ($reason)" }
        } elseif (-not $r.static_only) {
            if (-not $r.fixture -or -not $r.assert) { & $addProblem $id 'executable recipe needs fixture and assert' }
            else { $execTasks += [pscustomobject]@{ id = "rc:$($r.id)"; command = $r.command; fixture = $r.fixture; assert = $r.assert } }
        }
    }

    $static = Invoke-StaticBatch $staticTasks
    foreach ($id in $static.Keys) {
        $owner = $id
        if ($id -like 'ex:*') { $owner = 'cmdlet:' + ($id -split ':')[1] }
        if ($id -like 'rc:*') { $owner = 'recipe:' + ($id -split ':')[1] }
        foreach ($msg in $static[$id]) { & $addProblem $owner $msg }
    }
    # map example/rc ids back to owning item for reporting
    $exec = Invoke-ExecutionBatch $execTasks $ExampleTimeoutSec
    foreach ($id in $exec.Keys) {
        if (-not $exec[$id].ok) {
            $owner = $id
            if ($id -like 'ex:*') { $owner = 'cmdlet:' + ($id -split ':')[1] }
            if ($id -like 'rc:*') { $owner = 'recipe:' + ($id -split ':')[1] }
            & $addProblem $owner "execution failed [$id]: $($exec[$id].error)"
        }
    }

    $verified = 0; $failed = 0
    foreach ($r in $checkedCmdlets) {
        $id = 'cmdlet:' + $r.name
        $plist = @()
        if ($problemsById.ContainsKey($id)) { $plist = @($problemsById[$id]) }
        $r.problems = $plist
        if ($plist.Count -eq 0) {
            if ($r.status -eq 'filled') { $r.status = 'verified' }
            $verified++
        } else {
            if ($r.status -eq 'verified') { $r.status = 'filled' }
            $failed++
        }
    }
    foreach ($r in $checkedRecipes) {
        $id = 'recipe:' + $r.id
        $plist = @()
        if ($problemsById.ContainsKey($id)) { $plist = @($problemsById[$id]) }
        $r.problems = $plist
        if ($plist.Count -eq 0) {
            if ($r.status -eq 'filled') { $r.status = 'verified' }
            $verified++
        } else {
            if ($r.status -eq 'verified') { $r.status = 'filled' }
            $failed++
        }
    }
    return [pscustomobject]@{ Checked = @($checkedCmdlets).Count + @($checkedRecipes).Count; Clean = $verified; WithProblems = $failed; ProblemsById = $problemsById; NotesById = $notesById }
}

function Invoke-Validate {
    $cmdlets = Read-Jsonl $CmdletsFile
    $recipeRows = Read-Jsonl $RecipesFile
    $summary = Invoke-CorpusValidation -Cmdlets $cmdlets -RecipeRows $recipeRows
    Write-JsonlAtomic $CmdletsFile $cmdlets
    Write-JsonlAtomic $RecipesFile $recipeRows
    "validate: $($summary.Checked) items checked, $($summary.Clean) clean, $($summary.WithProblems) with problems"
    foreach ($id in ($summary.NotesById.Keys | Sort-Object)) {
        foreach ($msg in $summary.NotesById[$id]) { "  note: $id - $msg" }
    }
    foreach ($id in ($summary.ProblemsById.Keys | Sort-Object)) {
        "  $id"
        foreach ($msg in $summary.ProblemsById[$id]) { "    - $msg" }
    }
}

# ---------------------------------------------------------------- author (LLM via pi harness, dev-time only)
function Get-HelpTextEnUS {
    param([string]$Name)
    $old = [System.Threading.Thread]::CurrentThread.CurrentUICulture
    try {
        [System.Threading.Thread]::CurrentThread.CurrentUICulture = New-Object System.Globalization.CultureInfo('en-US')
        $h = Get-Help $Name -ErrorAction SilentlyContinue
        if (-not $h) { return '' }
        $sb = New-Object System.Text.StringBuilder
        if ($h.Synopsis) { [void]$sb.AppendLine('SYNOPSIS: ' + ($h.Synopsis -join ' ')) }
        if ($h.description) {
            $descText = ($h.description | ForEach-Object { $_.Text }) -join ' '
            if ($descText) { [void]$sb.AppendLine('DESCRIPTION: ' + $descText) }
        }
        if ($h.parameters -and $h.parameters.parameter) {
            foreach ($p in $h.parameters.parameter) {
                $pt = ($p.description | ForEach-Object { $_.Text }) -join ' '
                if ($pt) { [void]$sb.AppendLine("-$($p.name): $pt") }
            }
        }
        $text = $sb.ToString()
        if ($text.Length -gt 6000) { $text = $text.Substring(0, 6000) + '...[truncated]' }
        return $text
    } catch { return '' } finally {
        [System.Threading.Thread]::CurrentThread.CurrentUICulture = $old
    }
}

function New-AuthorWorkDir {
    param([string]$Kind, [string]$Name)
    $safe = $Name -replace '[^A-Za-z0-9_.-]', '_'
    $dir = Join-Path $TempRoot ("author-$Kind-$safe-" + (Get-Date -Format 'yyyyMMdd-HHmmss'))
    New-Item -ItemType Directory -Path $dir -Force | Out-Null
    New-Item -ItemType Directory -Path (Join-Path $dir 'sandbox') -Force | Out-Null
    return $dir
}

function Get-CmdletTaskText {
    param($Record, [string]$HelpText)
    $skeleton = [pscustomobject][ordered]@{
        name = $Record.name
        module = $Record.module
        aliases = $Record.aliases
        parameters = @($Record.parameters | Where-Object { -not $_.common } | ForEach-Object {
            [pscustomobject]@{ name = $_.name; type = $_.type; aliases = $_.aliases }
        })
    }
    $skeletonJson = ConvertTo-Json $skeleton -Depth 8
    $helpBlock = '(no local help available - rely on your knowledge of the official Microsoft documentation)'
    if ($HelpText) { $helpBlock = $HelpText }
    return @"
# Corpus authoring task: $($Record.name)

You are authoring one card of an OFFLINE PowerShell knowledge corpus that a small local
model will grep at runtime. Your output is frozen curated text shipped to other machines.

## Description rules (mechanically enforced, violations are rejected)
- English only. One line per description. Plain text, no markdown, no quotes wrapping the whole line.
- Index description: what the cmdlet does, as a lowercase verb phrase, <= 120 chars.
  Style example: "gets files and folders in a location".
- Parameter descriptions: what the parameter does and when to prefer it, <= 120 chars.
  Style example: "server-side wildcard filter, faster than -Include".
- Mention ONLY real cmdlet names (Verb-Noun) and real parameter names of THIS cmdlet
  (or common parameters). Invented names are rejected by a mechanical gate, and so is a name
  outside the curated index (e.g. a NetAdapter/NetSecurity cmdlet): prefer describing the
  operation over naming an uncurated cmdlet.
- Target PowerShell 7 (pwsh). Modern syntax is fine.
- If a skeleton parameter does not exist in Windows PowerShell 5.1 (e.g. AsUTC, UnixTimeSeconds),
  start its description with "PowerShell 7 only:" (informational for readers on older systems).

## Example rules
- Write 1-3 short canonical one-liners showing typical use of this cmdlet.
- Each example must be safe to execute in an EMPTY sandbox directory: relative paths only,
  no absolute paths, no '..', no `$env: references, no network, no system state changes.
- Forbidden in executable examples: Remove-*, Stop-*, Start-*, Invoke-*, Restart-*, Set-*
  (except Set-Content/Set-Location/Set-Variable/Set-Item), New-* (except New-Item/New-Object/
  New-TimeSpan/New-Guid/New-Variable), and anything touching services/processes/registry.
  If the best example is inherently unsafe, set "static_only": true for it.
- NEVER define your own helper function or alias inside an example and call it: every command
  name in an example must be a real cmdlet, because the static gate resolves names against the
  real cmdlet index (a self-defined function is rejected as "unknown command").
- If THIS cmdlet's job is to declare an error (Write-Error and friends), its examples can never
  execute: the sandbox runs with `$ErrorActionPreference = 'Stop'`, so the call terminates and is
  scored as a failed execution. Mark every such example "static_only": true.
- If an example needs input files, put their creation in the example's "fixture" field
  (script text, relative paths, New-Item/Set-Content). The command itself stays a clean
  idiomatic one-liner; examples without a fixture must work in an empty directory.
- TEST every non-static example ONCE before finishing, efficiently: create fixtures and run
  ALL example commands in a SINGLE shell call (pwsh -NoProfile -Command "..."), working ONLY
  inside .\sandbox. Do not re-test passing examples, do not re-read result.json to check it.
  Examples must succeed under PowerShell 7.

## Skeleton (reflection from a real machine - authoritative for names and types)
$skeletonJson

## Local Get-Help text (may be a stub or missing; do not copy localized text)
$helpBlock

## Output contract
Write a file result.json (UTF-8) in the CURRENT directory with exactly this shape:
{
  "name": "$($Record.name)",
  "description": "<index description>",
  "parameters": { "<ParamName>": "<description>", ... },
  "examples": [ { "title": "<short title>", "command": "<one-liner>", "fixture": "<optional setup script>", "static_only": false } ]
}
- Cover EVERY parameter listed in the skeleton (common parameters are already handled).
- fixture is optional; omit it when the example needs no input files.
- Do not invent parameters; use exactly the skeleton names.
- Do not modify anything outside the current directory. When result.json is written and
  examples are tested, stop.
"@
}

function Get-RecipeTaskText {
    param($Seed)
    $staticNote = 'This recipe is STATIC-ONLY: do not execute it; fixture/assert may be empty strings.'
    if (-not $Seed.static_only) {
        $staticNote = @'
This recipe must EXECUTE and PASS its assert in a sandbox:
- fixture: PowerShell script text that creates the needed state in the CURRENT directory
  (relative paths only; New-Item/Set-Content allowed; no system changes, no network).
- assert: PowerShell script text that verifies the command did the right thing;
  it must call "exit 0" on success and "exit 1" on failure. Key on invariant names,
  never on localized output text.
- TEST the whole chain yourself before finishing in a SINGLE shell call: run fixture, then
  the command, then assert, using your shell tool, working ONLY inside .\sandbox. All must
  succeed under PowerShell 7. Do not re-test a passing chain.
- The command itself: relative paths only, no absolute paths, no '..', no $env:, no
  network, no Remove-*/Stop-*/Start-*/Invoke-* etc. If impossible, set static_only true.
'@
    }
    return @"
# Recipe authoring task: $($Seed.id) (family: $($Seed.family))

You are authoring one canonical recipe of an OFFLINE PowerShell knowledge corpus.
Recipes fix IDIOM failures of small models (wrong property names, inverted date
comparisons, mangled Sort-Object syntax) - not syntax teaching. One clean, correct,
PS 7 one-liner (a short pipeline is fine; avoid multi-statement scripts).

## User task the recipe must solve
$($Seed.task)

## Rules
- English. The command must be valid PowerShell 7.
- Use only real cmdlets/parameters/properties (e.g. FileInfo.Length, never .Size;
  PSIsContainer, never PSIsDirectory; Get-Date .AddDays(-7), never -DayOffset).
- explanation: one line, <= 200 chars, says what the recipe does and the key idiom.
  Mention only real cmdlet/parameter names, and only cmdlets from the curated index - naming an
  uncurated cmdlet (a NetAdapter/NetSecurity one, say) fails the text gate even though it exists.
$staticNote

## Output contract
Write a file result.json (UTF-8) in the CURRENT directory with exactly this shape:
{
  "id": "$($Seed.id)",
  "command": "<the one-liner>",
  "fixture": "<fixture script text, or empty>",
  "assert": "<assert script text with exit 0/1, or empty>",
  "explanation": "<one line>",
  "static_only": $(if ($Seed.static_only) { 'true' } else { 'false' })
}
Do not modify anything outside the current directory. When result.json is written and
the chain is tested, stop.
"@
}

function Get-PiUsage {
    # Token accounting from pi --mode json events: assistant message_end carries
    # usage.input / usage.output / usage.reasoning / usage.cost.total (per turn; summed = billed).
    param([string]$EventsFile)
    $tin = 0; $tout = 0; $treason = 0; $cost = 0.0
    if (-not (Test-Path -LiteralPath $EventsFile)) { return @{ input = 0; output = 0; reasoning = 0; cost = 0.0 } }
    foreach ($line in (Get-Content -LiteralPath $EventsFile -Encoding UTF8)) {
        if (-not $line.Trim()) { continue }
        $e = $null
        try { $e = $line | ConvertFrom-Json } catch { continue }
        if ($e.type -ne 'message_end') { continue }
        if (-not $e.message -or $e.message.role -ne 'assistant') { continue }
        $u = $e.message.usage
        if (-not $u) { continue }
        $tin += [int]$u.input
        $tout += [int]$u.output
        if ($u.PSObject.Properties['reasoning']) { $treason += [int]$u.reasoning }
        if ($u.cost -and $u.cost.PSObject.Properties['total']) { $cost += [double]$u.cost.total }
    }
    return @{ input = $tin; output = $tout; reasoning = $treason; cost = [math]::Round($cost, 5) }
}

function Invoke-PiAuthor {
    # Runs pi in $WorkDir with task.md attached; returns @{exit; timedOut; seconds}.
    param([string]$WorkDir, [string]$ModelName, [string]$Message, [int]$Timeout, [string]$ThinkingLevel)
    $piCmd = (Get-Command 'pi.cmd' -ErrorAction Stop).Source
    $piArgs = @('-p', '--model', $ModelName, '--no-session', '--no-context-files',
        '--no-skills', '--no-prompt-templates', '--no-mcp', '--mode', 'json')
    if ($ThinkingLevel) { $piArgs += @('--thinking', $ThinkingLevel) }
    $piArgs += @('@task.md', $Message)
    $outFile = Join-Path $WorkDir 'pi-events.jsonl'
    $errFile = Join-Path $WorkDir 'pi-stderr.txt'
    $sw = [System.Diagnostics.Stopwatch]::StartNew()
    $proc = Start-Process -FilePath $piCmd -ArgumentList $piArgs -WorkingDirectory $WorkDir `
        -NoNewWindow -PassThru -RedirectStandardOutput $outFile -RedirectStandardError $errFile
    $exited = $proc.WaitForExit($Timeout * 1000)
    if (-not $exited) {
        & taskkill.exe /T /F /PID $proc.Id 2>$null | Out-Null
        $proc.WaitForExit(10000) | Out-Null
    }
    $sw.Stop()
    return @{ exit = $(if ($exited) { $proc.ExitCode } else { -1 }); timedOut = (-not $exited); seconds = [math]::Round($sw.Elapsed.TotalSeconds, 1) }
}

function Invoke-Author {
    if ($Limit -le 0) { throw 'author requires -Limit N (N > 0)' }
    if (-not $Model) { throw 'author requires -Model <provider/model>' }
    Get-Command 'pi.cmd' -ErrorAction Stop | Out-Null
    $cmdlets = Read-Jsonl $CmdletsFile
    $recipeRows = Read-Jsonl $RecipesFile
    $logRows = @()
    $done = 0; $okCount = 0; $failCount = 0; $totalSec = 0.0; $totalIn = 0; $totalOut = 0; $totalReason = 0; $totalCost = 0.0

    if ($Recipes) {
        $candidates = @($recipeRows | Where-Object {
            $r = $_
            $statusOk = ($r.status -eq 'empty') -or ($Force -and $r.status -ne 'reviewed')
            $retryOk = $r.status -eq 'filled' -and @($r.problems | Where-Object { $_ }).Count -gt 0
            $pickOk = $(if ($RetryFailed) { $retryOk } else { $statusOk })
            $nameOk = (-not $Only) -or (@($Only | Where-Object { $r.id -like $_ }).Count -gt 0)
            $pickOk -and $nameOk
        })
    } else {
        $candidates = @($cmdlets | Where-Object {
            $r = $_
            $statusOk = ($r.status -eq 'empty') -or ($Force -and $r.status -ne 'reviewed')
            $retryOk = $r.status -eq 'filled' -and (@($r.problems | Where-Object { $_ }).Count -gt 0 -or @($r.parameters | Where-Object { -not $_.common -and [string]::IsNullOrWhiteSpace($_.description) }).Count -gt 0)
            $pickOk = $(if ($RetryFailed) { $retryOk } else { $statusOk })
            $scopeOk = $r.builtin -or $IncludeNonBuiltin -or $Only
            $nameOk = (-not $Only) -or (@($Only | Where-Object { $r.name -like $_ }).Count -gt 0)
            $pickOk -and $scopeOk -and $nameOk
        } | Sort-Object { $_.name })
    }
    if (@($candidates).Count -eq 0) { 'author: nothing to fill (use -Force to re-author, -RetryFailed for problem items, -Only to target, -IncludeNonBuiltin to widen scope)'; return }
    $take = @($candidates | Select-Object -First $Limit)
    "author: $($take.Count) item(s), model=$Model"

    foreach ($item in $take) {
        $kind = $(if ($Recipes) { 'recipe' } else { 'cmdlet' })
        $itemName = $(if ($Recipes) { $item.id } else { $item.name })
        $workDir = New-AuthorWorkDir $kind $itemName
        $taskText = ''
        if ($Recipes) {
            $taskText = Get-RecipeTaskText $item
        } else {
            $helpText = Get-HelpTextEnUS $item.name
            $taskText = Get-CmdletTaskText $item $helpText
        }
        [System.IO.File]::WriteAllText((Join-Path $workDir 'task.md'), $taskText, $Utf8Bom)
        $message = 'Complete the authoring task in the attached task.md. Write result.json in the current directory. Test examples only inside .\sandbox.'
        $run = Invoke-PiAuthor $workDir $Model $message $TimeoutSec $Thinking
        $usage = Get-PiUsage (Join-Path $workDir 'pi-events.jsonl')
        $totalSec += $run.seconds; $totalIn += $usage.input; $totalOut += $usage.output; $totalReason += $usage.reasoning; $totalCost += $usage.cost
        $resultFile = Join-Path $workDir 'result.json'
        $problems = @()
        $status = 'failed'
        if ($run.timedOut) {
            $problems += "pi timeout after $TimeoutSec s"
        } elseif (-not (Test-Path -LiteralPath $resultFile)) {
            $problems += "no result.json (pi exit $($run.exit)); see $workDir"
        } else {
            $res = $null
            try { $res = Get-Content -LiteralPath $resultFile -Raw -Encoding UTF8 | ConvertFrom-Json } catch { $problems += "result.json parse error: $($_.Exception.Message)" }
            if ($res) {
                if ($Recipes) {
                    if ($res.id -ne $item.id) { $problems += "result id mismatch: $($res.id)" }
                    else {
                        $item.command = [string]$res.command
                        $item.fixture = [string]$res.fixture
                        $item.assert = [string]$res.assert
                        $item.explanation = [string]$res.explanation
                        if ($res.PSObject.Properties['static_only']) { $item.static_only = [bool]$res.static_only }
                        $item.status = 'filled'; $item.filled_by = $Model; $item.filled_at = (Get-Date -Format 'o')
                    }
                } else {
                    if ($res.name -ne $item.name) { $problems += "result name mismatch: $($res.name)" }
                    else {
                        $item.description = [string]$res.description
                        $knownParams = @{}
                        foreach ($p in $item.parameters) { $knownParams[$p.name] = $p }
                        if ($res.parameters) {
                            foreach ($prop in $res.parameters.PSObject.Properties) {
                                if ($knownParams.ContainsKey($prop.Name)) {
                                    $knownParams[$prop.Name].description = [string]$prop.Value
                                } else { $problems += "result invents parameter: $($prop.Name)" }
                            }
                        }
                        $missing = @($item.parameters | Where-Object { -not $_.common -and -not $_.description } | ForEach-Object { $_.name })
                        if ($missing.Count -gt 0) { $problems += 'unfilled parameters: ' + ($missing -join ', ') }
                        $exList = @()
                        if ($res.examples) {
                            foreach ($ex in @($res.examples)) {
                                $so = $false
                                if ($ex.PSObject.Properties['static_only']) { $so = [bool]$ex.static_only }
                                $fx = ''
                                if ($ex.PSObject.Properties['fixture']) { $fx = [string]$ex.fixture }
                                $exList += [pscustomobject][ordered]@{ title = [string]$ex.title; command = [string]$ex.command; fixture = $fx; static_only = $so }
                            }
                        }
                        $item.examples = $exList
                        $item.status = 'filled'; $item.filled_by = $Model; $item.filled_at = (Get-Date -Format 'o')
                    }
                }
            }
        }
        if ($item.status -eq 'filled' -and $problems.Count -eq 0) {
            # hard gate: script-side mechanical validation of exactly this item
            $vCmdlets = @(); $vRecipes = @()
            if ($Recipes) { $vRecipes = @($item) } else { $vCmdlets = @($item) }
            $summary = Invoke-CorpusValidation -Cmdlets $vCmdlets -RecipeRows $vRecipes
            if ($summary.WithProblems -eq 0) { $status = 'verified'; $okCount++ }
            else {
                $status = 'filled-with-problems'
                $failCount++
                foreach ($id in $summary.ProblemsById.Keys) { $problems += @($summary.ProblemsById[$id]) }
            }
        } else { $failCount++; if ($item.status -eq 'filled') { $status = 'filled-with-problems' } }
        Write-JsonlAtomic $CmdletsFile $cmdlets
        Write-JsonlAtomic $RecipesFile $recipeRows
        $done++
        $logRow = [pscustomobject][ordered]@{
            at = (Get-Date -Format 'o'); kind = $kind; name = $itemName; model = $Model
            seconds = $run.seconds; tokens_in = $usage.input; tokens_out = $usage.output; reasoning = $usage.reasoning; cost_usd = $usage.cost
            result = $status; problems = $problems; workdir = $workDir
        }
        $logRows += $logRow
        Add-Content -LiteralPath $LogFile -Value (ConvertTo-Json $logRow -Compress -Depth 8) -Encoding UTF8
        $line = "[$done/$($take.Count)] $itemName -> $status in $($run.seconds)s (tokens in=$($usage.input) out=$($usage.output) reasoning=$($usage.reasoning) cost=`$$($usage.cost))"
        $line
        foreach ($p in $problems) { "    - $p" }
        if ($Clean -and $status -eq 'verified') { Remove-Item -LiteralPath $workDir -Recurse -Force -ErrorAction SilentlyContinue }
    }
    ''
    "author summary: $done attempted, $okCount verified, $failCount failed; total $([math]::Round($totalSec,1))s, avg $([math]::Round($totalSec / [math]::Max(1,$done),1))s/item; tokens in=$totalIn out=$totalOut reasoning=$totalReason cost=`$$([math]::Round($totalCost,4))"
    "log: $LogFile"
}

# ---------------------------------------------------------------- main
# -Only may arrive as one comma-joined string when invoked via pwsh -File from another shell
if ($Only) { $Only = @($Only | ForEach-Object { $_ -split ',' } | ForEach-Object { $_.Trim() } | Where-Object { $_ }) }
if ($Subcommand -in @('author', 'validate')) {
    if (-not $TempDir) { throw "$Subcommand requires -TempDir <dir> (e.g. -TempDir D:\Temp)" }
    $TempRoot = Join-Path $TempDir 'psw-corpus'
    if (-not (Test-Path -LiteralPath $TempRoot)) { New-Item -ItemType Directory -Path $TempRoot -Force | Out-Null }
}
if (-not (Test-Path -LiteralPath $CorpusDir)) { New-Item -ItemType Directory -Path $CorpusDir -Force | Out-Null }
switch ($Subcommand) {
    'update' { Invoke-Update }
    'check' { Invoke-Check }
    'validate' { Invoke-Validate }
    'author' { Invoke-Author }
}
