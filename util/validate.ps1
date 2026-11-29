# validate.ps1 - automated quality filter for util/bench results
#
# Checks each generated command with the SAME parser psw uses for its own validation, plus
# cmdlet/parameter existence (catches the classic small-model failure: invented parameters).
# It is a filter, not a judge: semantics still need a human.
#
#   pwsh -File util/validate.ps1 -Results util/results/cpu-4b-ptq1.jsonl
param(
    [Parameter(Mandatory = $true)][string]$Results,
    [switch]$ShowCommands
)

$rows = Get-Content -LiteralPath $Results | Where-Object { $_.Trim() } | ForEach-Object { $_ | ConvertFrom-Json }
if (-not $rows) { Write-Error "no rows in $Results"; exit 1 }

$clean = 0; $total = 0; $bad = @()
foreach ($r in $rows) {
    $total++
    $cmd = [string]$r.command
    $problems = [System.Collections.Generic.List[string]]::new()

    if (-not $cmd.Trim()) {
        $problems.Add('empty command')
    } else {
        $tokens = $null; $errs = $null
        $ast = [System.Management.Automation.Language.Parser]::ParseInput($cmd, [ref]$tokens, [ref]$errs)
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
    }

    $status = if ($problems.Count -eq 0) { 'ok'; $clean++ } else { 'FAIL'; }
    if ($problems.Count -gt 0) { $bad += [pscustomobject]@{ id = $r.id; problems = ($problems -join '; ') } }
    "{0,-20} {1,-4} {2}" -f $r.id, $status, $(if ($problems.Count) { $problems -join '; ' } else { '' })
    if ($ShowCommands) { "    " + ($cmd -replace "`r?`n", ' ' ) }
}

""
"automated checks: {0}/{1} clean" -f $clean, $total
if ($bad.Count) {
    ""
    "failing prompts:"
    $bad | Format-Table -AutoSize -Wrap
}
