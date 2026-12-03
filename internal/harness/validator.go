package harness

import (
	"fmt"
	"strings"

	"github.com/kapojko/psw/internal/powershell"
	"github.com/kapojko/psw/internal/tools"
)

// ValidateCommand checks a command against the corpus universe and returns
// human-readable problems (empty slice = valid). Provisional validator (PLAN
// §1.4): syntax parse + cmdlet existence + parameter existence, each with a
// nearest-match suggestion so repair is usually a one-shot fix.
func ValidateCommand(command string, idx *tools.CorpusIndex) []string {
	analysis, err := powershell.Analyze(command)
	if err != nil {
		return []string{"validator error: " + err.Error()}
	}
	if !analysis.SyntaxOK {
		if len(analysis.SyntaxErr) == 0 {
			return []string{"syntax error (no detail)"}
		}
		return analysis.SyntaxErr
	}
	var problems []string
	for _, cu := range analysis.Commands {
		if cu.Name == "" {
			continue
		}
		cmd, ok := idx.FindCommand(cu.Name)
		if !ok {
			if !looksLikeCmdlet(cu.Name) {
				continue // variable / function / path — not a cmdlet
			}
			if closest := idx.ClosestCommands(cu.Name, 3); len(closest) > 0 {
				problems = append(problems, fmt.Sprintf("Unknown command '%s'. Closest: %s.", cu.Name, strings.Join(closest, ", ")))
			} else {
				problems = append(problems, fmt.Sprintf("Unknown command '%s'.", cu.Name))
			}
			continue
		}
		for _, p := range cu.Params {
			if cmd.HasParam(p) {
				continue
			}
			if closest := cmd.ClosestParams(p, 3); len(closest) > 0 {
				problems = append(problems, fmt.Sprintf("%s has no parameter -%s. Closest: %s.", cu.Name, p, strings.Join(closest, ", ")))
			} else {
				problems = append(problems, fmt.Sprintf("%s has no parameter -%s.", cu.Name, p))
			}
		}
	}
	return problems
}

// looksLikeCmdlet is a cheap heuristic: cmdlets are Verb-Noun (contain a dash)
// and never start with '$'. Single-word names (variables, functions, paths)
// are skipped so the provisional validator does not false-positive on them.
func looksLikeCmdlet(name string) bool {
	if strings.HasPrefix(name, "$") {
		return false
	}
	return strings.Contains(name, "-")
}
