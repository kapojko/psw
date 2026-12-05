# validate.ps1 - automated quality filter for util/bench results
#
# Checks each generated command with the SAME parser psw uses for its own validation, plus
# cmdlet/parameter existence (catches the classic small-model failure: invented parameters).
# It is a filter, not a judge: semantics still need a human.
#
#   pwsh -File util/validate.ps1 -Results util/results/cpu-4b-ptq1.jsonl
#   pwsh -File util/validate.ps1 -Results rows.jsonl -Json   # JSONL verdicts
#
# -Json emits one compact JSON object per row ({id, status, problems[]}) and nothing else,
# so scripts (util/corpus_update.ps1) can consume the verdicts. Run it under pwsh.exe
# (PowerShell 7) - the target engine (PLAN decision D11).
param(
    [Parameter(Mandatory = $true)][string]$Results,
    [switch]$ShowCommands,
    [switch]$Json
)

function Test-PswCommandText {
    # Returns a list of problem strings; empty list = clean. Pure static check, no execution.
    param([string]$Command)
    $problems = [System.Collections.Generic.List[string]]::new()
    if (-not $Command.Trim()) {
        $problems.Add('empty command')
        return $problems
    }
    $tokens = $null; $errs = $null
    $ast = [System.Management.Automation.Language.Parser]::ParseInput($Command, [ref]$tokens, [ref]$errs)
    if (@($errs).Count -gt 0) {
        $problems.Add('syntax: ' + ((@($errs) | Select-Object -First 2 | ForEach-Object { $_.Message }) -join ' | '))
    }
    $cmds = $ast.FindAll({ param($n) $n -is [System.Management.Automation.Language.CommandAst] }, $true)
    foreach ($ca in $cmds) {
        $name = $ca.GetCommandName()
        if (-not $name) { continue }
        $info = Get-Command $name -ErrorAction SilentlyContinue
        if (-not $info) { $problems.Add("unknown command: $name"); continue }
        if ($info -is [System.Management.Automation.AliasInfo] -and $info.ResolvedCommand) { $info = $info.ResolvedCommand }
        $known = @($info.Parameters.Keys)
        foreach ($el in $ca.CommandElements) {
            if ($el -is [System.Management.Automation.Language.CommandParameterAst]) {
                $pn = $el.ParameterName
                # PowerShell allows unambiguous prefixes (-Rec for -Recurse)
                $hit = $known | Where-Object { $_ -ieq $pn -or $_ -like "$pn*" } | Select-Object -First 1
                if (-not $hit) { $problems.Add("$name has no parameter -$pn") }
            }
        }
    }
    return $problems
}

$rows = Get-Content -LiteralPath $Results -Encoding UTF8 | Where-Object { $_.Trim() } | ForEach-Object { $_ | ConvertFrom-Json }
if (-not $rows) { Write-Error "no rows in $Results"; exit 1 }

$clean = 0; $total = 0; $bad = @()
foreach ($r in $rows) {
    $total++
    $problems = @(Test-PswCommandText -Command ([string]$r.command))
    $status = if ($problems.Count -eq 0) { 'ok'; $clean++ } else { 'FAIL' }
    if ($Json) {
        [pscustomobject]@{ id = [string]$r.id; status = $status; problems = $problems } | ConvertTo-Json -Compress -Depth 5
        continue
    }
    if ($problems.Count -gt 0) { $bad += [pscustomobject]@{ id = $r.id; problems = ($problems -join '; ') } }
    "{0,-20} {1,-4} {2}" -f $r.id, $status, $(if ($problems.Count) { $problems -join '; ' } else { '' })
    if ($ShowCommands) { "    " + ($r.command -replace "`r?`n", ' ') }
}

if (-not $Json) {
    ""
    "automated checks: {0}/{1} clean" -f $clean, $total
    if ($bad.Count) {
        ""
        "failing prompts:"
        $bad | Format-Table -AutoSize -Wrap
    }
}
