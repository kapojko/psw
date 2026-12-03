package harness

import (
	"fmt"
	"strings"

	"github.com/kapojko/psw/internal/powershell"
	"github.com/kapojko/psw/internal/tools"
)

// CommandResolver lazily resolves command names that are absent from the
// shipped tier-1 corpus (PLAN D13): it receives all unknown names from one
// submitted command at once and returns, keyed by lower-cased name, the
// commands resolvable on this machine (existence + parameter names).
// A nil resolver means "corpus universe only" (pre-D13 behavior).
type CommandResolver func(names []string) map[string]tools.Command

// ValidateCommand checks a command against the corpus universe and returns
// human-readable problems (empty slice = valid). Provisional validator
// (PLAN §1.4): syntax parse + cmdlet existence + parameter existence, each
// with a nearest-match suggestion so repair is usually a one-shot fix.
// Names outside the tier-1 corpus are plain "Unknown command" rejections
// here — use ValidateCommandWithResolver for the D13 lazy machine fallback.
func ValidateCommand(command string, idx *tools.CorpusIndex) []string {
	return ValidateCommandWithResolver(command, idx, nil)
}

// ValidateCommandWithResolver is ValidateCommand plus the PLAN D13 lazy
// fallback: names missing from the tier-1 corpus are reflected on the
// machine (batched, one resolver call per submit) and, when resolvable, are
// accepted with their parameters checked against the reflected metadata.
// Unresolvable names degrade to a plain "Unknown command" — no
// nearest-match suggestions for tier-2 names (D13).
func ValidateCommandWithResolver(command string, idx *tools.CorpusIndex, resolver CommandResolver) []string {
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

	var unknown []string
	seenUnknown := map[string]bool{}
	for _, cu := range analysis.Commands {
		if cu.Name == "" {
			continue
		}
		if _, ok := idx.FindCommand(cu.Name); !ok {
			if looksLikeCmdlet(cu.Name) && !seenUnknown[strings.ToLower(cu.Name)] {
				seenUnknown[strings.ToLower(cu.Name)] = true
				unknown = append(unknown, cu.Name)
			}
		}
	}

	// Lazy tier-2 resolution (PLAN D13): one batched reflection per submit.
	resolved := map[string]tools.Command{}
	if len(unknown) > 0 && resolver != nil {
		for name, rc := range resolver(unknown) {
			resolved[strings.ToLower(name)] = rc
		}
	}

	var problems []string
	for _, cu := range analysis.Commands {
		if cu.Name == "" {
			continue
		}
		if cmd, ok := idx.FindCommand(cu.Name); ok {
			addParamProblems(&problems, cmd, cu.Params)
			continue
		}
		if !looksLikeCmdlet(cu.Name) {
			continue // variable / function / path — not a cmdlet
		}
		if rc, ok := resolved[strings.ToLower(cu.Name)]; ok {
			addParamProblems(&problems, rc, cu.Params)
			continue
		}
		if closest := idx.ClosestCommands(cu.Name, 3); len(closest) > 0 {
			problems = append(problems, fmt.Sprintf("Unknown command '%s'. Closest: %s.", cu.Name, strings.Join(closest, ", ")))
		} else {
			problems = append(problems, fmt.Sprintf("Unknown command '%s'.", cu.Name))
		}
	}
	return problems
}

func addParamProblems(problems *[]string, cmd tools.Command, used []string) {
	for _, p := range used {
		if cmd.HasParam(p) {
			continue
		}
		if closest := cmd.ClosestParams(p, 3); len(closest) > 0 {
			*problems = append(*problems, fmt.Sprintf("%s has no parameter -%s. Closest: %s.", cmd.Name, p, strings.Join(closest, ", ")))
		} else {
			*problems = append(*problems, fmt.Sprintf("%s has no parameter -%s.", cmd.Name, p))
		}
	}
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
