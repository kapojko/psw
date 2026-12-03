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
