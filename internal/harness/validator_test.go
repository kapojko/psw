package harness

import (
	"strings"
	"testing"

	"github.com/kapojko/psw/internal/tools"
)

func loadTestCorpus(t *testing.T) *tools.CorpusIndex {
	t.Helper()
	idx, err := tools.LoadCorpus("../../util/corpus")
	if err != nil {
		t.Fatalf("load corpus: %v", err)
	}
	if len(idx.Commands) == 0 {
		t.Fatal("corpus loaded 0 commands")
	}
	return idx
}

// TestValidateCommand_Valid is the happy path: a correct pipeline should pass.
func TestValidateCommand_Valid(t *testing.T) {
	idx := loadTestCorpus(t)
	cmd := "Get-Process | Sort-Object WorkingSet64 -Descending | Select-Object -First 5"
	if problems := ValidateCommand(cmd, idx); len(problems) != 0 {
		t.Fatalf("expected valid, got problems: %v", problems)
	}
}

// TestValidateCommand_UnknownParam is the REPORT §8 failure family: a real
// cmdlet with a hallucinated parameter must be rejected with a suggestion.
func TestValidateCommand_UnknownParam(t *testing.T) {
	idx := loadTestCorpus(t)
	problems := ValidateCommand("Get-Process -Top 5", idx)
	if len(problems) == 0 {
		t.Fatal("expected -Top to be rejected")
	}
	if !strings.Contains(problems[0], "-Top") {
		t.Fatalf("expected -Top in problem, got: %q", problems[0])
	}
}

// TestValidateCommand_UnknownCommand must flag a typo'd cmdlet and suggest the
// nearest match.
func TestValidateCommand_UnknownCommand(t *testing.T) {
	idx := loadTestCorpus(t)
	problems := ValidateCommand("Get-Procresses", idx)
	if len(problems) == 0 {
		t.Fatal("expected unknown command rejection")
	}
	if !strings.Contains(problems[0], "Unknown command") {
		t.Fatalf("expected unknown command message, got: %q", problems[0])
	}
}

// mockResolver resolves one tier-2 name (PLAN D13 lazy fallback) with
// parameter metadata, mimicking powershell.ReflectCommands output.
func mockResolver() CommandResolver {
	return func(names []string) map[string]tools.Command {
		out := map[string]tools.Command{}
		for _, n := range names {
			if strings.ToLower(n) == "get-aduser" {
				out[n] = tools.Command{
					Name:   n,
					Params: []tools.Param{{Name: "Identity"}, {Name: "Server"}, {Name: "LDAPFilter"}},
				}
			}
		}
		return out
	}
}

// TestValidateCommand_ResolverTier2Accepted: a module cmdlet outside the
// tier-1 corpus must be accepted via lazy resolution (the unrepairable
// false-rejection D13 removes).
func TestValidateCommand_ResolverTier2Accepted(t *testing.T) {
	idx := loadTestCorpus(t)
	problems := ValidateCommandWithResolver("Get-ADUser -Identity testuser", idx, mockResolver())
	if len(problems) != 0 {
		t.Fatalf("expected accepted, got problems: %v", problems)
	}
}

// TestValidateCommand_ResolverTier2BadParam: parameters of a lazily
// resolved tier-2 command are checked against the reflected metadata.
func TestValidateCommand_ResolverTier2BadParam(t *testing.T) {
	idx := loadTestCorpus(t)
	problems := ValidateCommandWithResolver("Get-ADUser -Top 5", idx, mockResolver())
	if len(problems) == 0 {
		t.Fatal("expected -Top on a tier-2 command to be rejected")
	}
	if !strings.Contains(problems[0], "-Top") {
		t.Fatalf("expected -Top in problem, got: %q", problems[0])
	}
}

// TestValidateCommand_ResolverUnresolvedPlain: a name the resolver cannot
// resolve degrades to a plain "Unknown command" rejection.
func TestValidateCommand_ResolverUnresolvedPlain(t *testing.T) {
	idx := loadTestCorpus(t)
	problems := ValidateCommandWithResolver("Get-ZzzNope -Whatever", idx, mockResolver())
	found := false
	for _, p := range problems {
		if strings.Contains(p, "Unknown command 'Get-ZzzNope'") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected plain unknown command for Get-ZzzNope, got: %v", problems)
	}
}

// TestValidateCommand_NilResolverKeepsOldBehavior: without a resolver,
// tier-2 names are plain unknown-command rejections.
func TestValidateCommand_NilResolverKeepsOldBehavior(t *testing.T) {
	idx := loadTestCorpus(t)
	problems := ValidateCommand("Get-ADUser -Identity x", idx)
	if len(problems) == 0 {
		t.Fatal("expected unknown command rejection without resolver")
	}
}
