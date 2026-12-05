package tools

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const maxResultLines = 20 // ~300 token cap (PLAN §1.3)

// Param is a single parameter of a command.
type Param struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Aliases     []string `json:"aliases"`
	Common      bool     `json:"common"`
	Description string   `json:"description"`
}

// Command is a command record from the corpus.
type Command struct {
	Name        string   `json:"name"`
	Module      string   `json:"module"`
	Description string   `json:"description"`
	Aliases     []string `json:"aliases"`
	Params      []Param  `json:"parameters"`
}

// Recipe is a canonical one-liner from the corpus.
type Recipe struct {
	ID      string `json:"id"`
	Family  string `json:"family"`
	Task    string `json:"task"`
	Command string `json:"command"`
}

// CorpusIndex is the searchable knowledge base loaded from util/corpus.
type CorpusIndex struct {
	Commands []Command
	Recipes  []Recipe
	// MachineLines are the small per-machine searchable lines (installed
	// modules, drives, services — PLAN D13 machine-state cache). They share
	// the same grep hit budget as the baseline.
	MachineLines []string
	byName       map[string]Command
}

// AttachMachineLines sets the per-machine searchable lines (idempotent).
func (c *CorpusIndex) AttachMachineLines(lines []string) {
	c.MachineLines = lines
}

// LoadMachineStateLines reads one machine-state line per file line from
// path (PLAN D13). A missing file is not an error: the machine simply has
// no cache yet, and the baseline corpus alone is a valid search universe.
func LoadMachineStateLines(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var lines []string
	for _, l := range strings.Split(string(data), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	return lines, nil
}

// LoadCorpus reads cmdlets.jsonl + recipes.jsonl from dir.
func LoadCorpus(dir string) (*CorpusIndex, error) {
	idx := &CorpusIndex{byName: map[string]Command{}}
	if err := loadCommands(filepath.Join(dir, "cmdlets.jsonl"), idx); err != nil {
		return nil, err
	}
	recPath := filepath.Join(dir, "recipes.jsonl")
	if _, err := os.Stat(recPath); err == nil {
		_ = loadRecipes(recPath, idx) // recipes are optional
	}
	return idx, nil
}

func loadCommands(path string, idx *CorpusIndex) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open corpus %s: %w", path, err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var c Command
		if err := json.Unmarshal([]byte(line), &c); err != nil {
			continue
		}
		idx.Commands = append(idx.Commands, c)
		idx.byName[c.Name] = c
	}
	return sc.Err()
}

func loadRecipes(path string, idx *CorpusIndex) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var r Recipe
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			continue
		}
		idx.Recipes = append(idx.Recipes, r)
	}
	return sc.Err()
}

// Search greps the corpus with a case-insensitive regex and returns plain-text
// result lines (grep-style), ranked so the shared hit cap keeps the useful
// hits: word-boundary name/alias matches outrank substring matches (short
// fragments like "ls" or "dir" otherwise flood the cap with boilerplate and
// unrelated names containing them — "Controls", "SddlString", "rmdir"). A
// pattern matching exactly one command (by name or alias) auto-expands that
// command's card at the TOP of the results — non-common parameters before
// common boilerplate — so the defining parameters survive the cap (collapsing
// "search index -> read card" into one round-trip).
// Order: expanded card, name/alias headers, substring-name/description
// headers, recipes, parameter lines (matched commands first), machine lines.
func (c *CorpusIndex) Search(pattern string) string {
	re, err := regexp.Compile("(?i)" + pattern)
	if err != nil {
		return "invalid pattern: " + err.Error()
	}
	// Word-boundary variant for name/alias ranking: "ls" must hit the alias
	// token, not "sls" or "SddlString"; "dir" not "rmdir"/"chdir".
	reName, err := regexp.Compile(`(?i)\b(?:` + pattern + `)\b`)
	if err != nil {
		reName = re
	}

	var lines []string
	seen := map[string]bool{}
	add := func(s string) {
		if !seen[s] {
			seen[s] = true
			lines = append(lines, s)
		}
	}
	header := func(cmd Command) string {
		return fmt.Sprintf("%s [%s] — %s", cmd.Name, cmd.Module, cmd.Description)
	}
	paramLine := func(cmd Command, p Param) string {
		return fmt.Sprintf("%s -%s (%s): %s", cmd.Name, p.Name, p.Type, p.Description)
	}

	nameMatches := map[string]bool{}
	for _, cmd := range c.Commands {
		if reName.MatchString(cmd.Name) {
			nameMatches[cmd.Name] = true
			continue
		}
		for _, a := range cmd.Aliases {
			if reName.MatchString(a) {
				nameMatches[cmd.Name] = true
				break
			}
		}
	}

	// Auto-expand: the pattern matched exactly one command (name or alias).
	if len(nameMatches) == 1 {
		for name := range nameMatches {
			if cmd, ok := c.byName[name]; ok {
				add(header(cmd))
				for _, common := range []bool{false, true} {
					for _, p := range cmd.Params {
						if p.Common == common {
							add(paramLine(cmd, p))
						}
					}
				}
			}
		}
	}

	// Header lines: word-boundary name/alias matches first, then substring
	// name matches and description-only matches.
	for _, cmd := range c.Commands {
		if nameMatches[cmd.Name] {
			add(header(cmd))
		}
	}
	for _, cmd := range c.Commands {
		if !nameMatches[cmd.Name] && (re.MatchString(cmd.Name) || re.MatchString(cmd.Description)) {
			add(header(cmd))
		}
	}
	for _, r := range c.Recipes {
		if re.MatchString(r.Task) || re.MatchString(r.Command) {
			add(fmt.Sprintf("[recipe %s] %s", r.ID, r.Task))
			add("    " + r.Command)
		}
	}
	// Parameter lines: matched commands first, then the rest.
	for _, matched := range []bool{true, false} {
		for _, cmd := range c.Commands {
			if nameMatches[cmd.Name] != matched {
				continue
			}
			for _, p := range cmd.Params {
				if re.MatchString(p.Name) || (p.Description != "" && re.MatchString(p.Description)) {
					add(paramLine(cmd, p))
				}
			}
		}
	}
	for _, l := range c.MachineLines {
		if re.MatchString(l) {
			add(l)
		}
	}

	if len(lines) == 0 {
		return "no matches. Refine the pattern (a shorter substring or a cmdlet name)."
	}
	if len(lines) > maxResultLines {
		more := len(lines) - maxResultLines
		lines = lines[:maxResultLines]
		lines = append(lines, fmt.Sprintf("[%d more matches — refine pattern]", more))
	}
	return strings.Join(lines, "\n")
}
