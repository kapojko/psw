package tools

import (
	"os"
	"path/filepath"

	"github.com/kapojko/psw/internal/llm"
)

// jschema and jprop are minimal JSON-schema builders for tool parameters.
type jschema struct {
	Type       string           `json:"type"`
	Properties map[string]jprop `json:"properties"`
	Required   []string         `json:"required,omitempty"`
}

type jprop struct {
	Type        string `json:"type"`
	Description string `json:"description,omitempty"`
}

// Definitions returns the two harness tools (PLAN §1.3): search +
// submit_command. The schema is the frozen D4-verified shape.
func Definitions() []llm.ToolSpec {
	return []llm.ToolSpec{
		{
			Name:        "search",
			Description: "Regex search over the PowerShell knowledge base: cmdlet names, aliases, descriptions, parameters and recipes. Case-insensitive. A pattern matching one cmdlet (name or alias) returns its parameter card; use | for several.",
			Parameters: jschema{
				Type: "object",
				Properties: map[string]jprop{
					"pattern": {Type: "string", Description: "Regular expression to search for (case-insensitive)."},
					"before":  {Type: "integer", Description: "Context lines before each match (default 0)."},
					"after":   {Type: "integer", Description: "Context lines after each match (default 0)."},
				},
				Required: []string{"pattern"},
			},
		},
		{
			Name:        "submit_command",
			Description: "Deliver the final PowerShell command. The harness validates it; if there are problems they are returned so you can fix and resubmit. Call this to finish.",
			Parameters: jschema{
				Type: "object",
				Properties: map[string]jprop{
					"command":     {Type: "string", Description: "The complete PowerShell command to deliver."},
					"explanation": {Type: "string", Description: "One brief sentence describing what the command does."},
				},
				Required: []string{"command"},
			},
		},
	}
}

// LocateCorpusDir returns the directory holding the shipped corpus, searching
// <psw.exe dir>/util/corpus then the current working directory.
func LocateCorpusDir() (string, error) {
	candidates := []string{"util/corpus"}
	if exe, err := os.Executable(); err == nil {
		candidates = append([]string{filepath.Join(filepath.Dir(exe), "util", "corpus")}, candidates...)
	}
	for _, d := range candidates {
		if _, err := os.Stat(filepath.Join(d, "cmdlets.jsonl")); err == nil {
			return d, nil
		}
	}
	return "", os.ErrNotExist
}
