package powershell

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
)

// CommandUse is one command invocation found in the parsed command text.
type CommandUse struct {
	Name   string   `json:"name"`
	Params []string `json:"params"` // named parameter names used (as typed, no dash)
}

// Analysis is the result of parsing a command for validation.
type Analysis struct {
	SyntaxOK  bool         `json:"syntax"`
	SyntaxErr []string     `json:"syntax_errors"`
	Commands  []CommandUse `json:"commands"`
}

// Analyze parses a PowerShell command via the Parser API and reports syntax
// validity plus every command invocation with its named parameters. It is the
// foundation of the harness repair loop's provisional validator (PLAN §1.4):
// the corpus universe (not this function) decides what exists.
//
// Uses CommandAst.CommandElements[0] (works in Windows PowerShell 5.1 and PS7)
// rather than GetCommandElement() which only exists in PS7+. stdout is read via
// .Output() so PowerShell error text (stderr) can never corrupt the JSON.
// Runs under the resolved shell (Shell(), PLAN D14): pwsh preferred so PS7-only
// syntax is not false-rejected; the 5.1-safe AST access keeps the fallback working.
func Analyze(command string) (*Analysis, error) {
	script := "$cmd = " + psStringLiteral(command) + `
$errors = $null
$ast = [System.Management.Automation.Language.Parser]::ParseInput($cmd, [ref]$null, [ref]$errors)
$results = @()
$all = $ast.FindAll({ param($n) $n -is [System.Management.Automation.Language.CommandAst] }, $true)
foreach ($c in $all) {
    $name = $null
    if ($c.CommandElements.Count -gt 0) {
        $el = $c.CommandElements[0]
        if ($el -is [System.Management.Automation.Language.CommandExpressionAst]) { $name = $el.Value }
        elseif ($el -is [System.Management.Automation.Language.StringConstantExpressionAst]) { $name = $el.Value }
    }
    $params = @()
    foreach ($el in $c.CommandElements) {
        if ($el -is [System.Management.Automation.Language.CommandParameterAst]) { $params += $el.ParameterName }
    }
    if ($name) { $results += [pscustomobject]@{ name = $name; params = $params } }
}
[pscustomobject]@{
    syntax        = ($errors.Count -eq 0)
    syntax_errors = @($errors | ForEach-Object { $_.Message })
    commands      = $results
} | ConvertTo-Json -Depth 6 -Compress
`
	out, err := exec.Command(Shell(), "-NoProfile", "-NoLogo", "-Command", script).Output()
	if err != nil {
		return nil, fmt.Errorf("analyze failed: %w", err)
	}
	var a Analysis
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(out))), &a); err != nil {
		return nil, fmt.Errorf("parse analysis JSON: %w (raw: %s)", err, strings.TrimSpace(string(out)))
	}
	return &a, nil
}
