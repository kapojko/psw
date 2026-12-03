package powershell

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
)

// ReflectedParam is one reflected parameter of a tier-2 command.
type ReflectedParam struct {
	Name    string   `json:"name"`
	Aliases []string `json:"aliases"`
}

// ReflectedCommand is the lazy resolution of a command name that is absent
// from the shipped tier-1 corpus (PLAN D13): existence plus the reflected
// parameters (names + aliases).
type ReflectedCommand struct {
	Name   string           `json:"name"`
	Params []ReflectedParam `json:"params"`
}

// ReflectCommands resolves names outside the tier-1 corpus with a targeted
// per-name Get-Command in ONE shell process (PLAN D13 lazy validator
// fallback — these names are never part of the searchable corpus).
// Names that do not resolve are simply absent from the result. Parameter
// metadata can be empty when the module reports none (degraded path);
// callers then skip parameter checking rather than false-rejecting.
func ReflectCommands(names []string) (map[string]ReflectedCommand, error) {
	if len(names) == 0 {
		return map[string]ReflectedCommand{}, nil
	}
	script := fmt.Sprintf(`$ErrorActionPreference = 'SilentlyContinue'
$names = @(%s)
$out = @()
foreach ($n in $names) {
    $c = Get-Command -Name $n -CommandType Cmdlet, Function, ExternalScript -ErrorAction SilentlyContinue
    if ($c) {
        $params = @()
        foreach ($k in $c.Parameters.Keys) {
            $params += ,([pscustomobject]@{ name = $k; aliases = @($c.Parameters[$k].Aliases) })
        }
        $out += ,([pscustomobject]@{ name = $n; params = $params })
    }
}
ConvertTo-Json -InputObject $out -Depth 4 -Compress
`, strings.Join(psQuoted(names), ", "))
	out, err := exec.Command(Shell(), "-NoProfile", "-NoLogo", "-Command", script).Output()
	if err != nil {
		return nil, fmt.Errorf("reflect commands: %w", err)
	}
	var rows []ReflectedCommand
	if err := json.Unmarshal(out, &rows); err != nil {
		return nil, fmt.Errorf("parse reflected commands JSON: %w (raw: %s)", err, strings.TrimSpace(string(out)))
	}
	res := make(map[string]ReflectedCommand, len(rows))
	for _, r := range rows {
		res[strings.ToLower(r.Name)] = r
	}
	return res, nil
}

// psQuoted renders Go strings as PowerShell single-quoted literals.
func psQuoted(items []string) []string {
	out := make([]string, len(items))
	for i, s := range items {
		out[i] = "'" + strings.ReplaceAll(s, "'", "''") + "'"
	}
	return out
}
