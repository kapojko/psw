package tools

import (
	"sort"
	"strings"
)

// FindCommand looks up a command by name or alias (case-insensitive).
func (c *CorpusIndex) FindCommand(name string) (Command, bool) {
	if cmd, ok := c.byName[name]; ok {
		return cmd, true
	}
	for _, cmd := range c.Commands {
		if strings.EqualFold(cmd.Name, name) {
			return cmd, true
		}
		for _, a := range cmd.Aliases {
			if strings.EqualFold(a, name) {
				return cmd, true
			}
		}
	}
	return Command{}, false
}

// HasParam reports whether cmd has a parameter named p (name or alias,
// case-insensitive).
func (cmd Command) HasParam(p string) bool {
	for _, pp := range cmd.Params {
		if strings.EqualFold(pp.Name, p) {
			return true
		}
		for _, a := range pp.Aliases {
			if strings.EqualFold(a, p) {
				return true
			}
		}
	}
	return false
}

// ClosestCommands returns up to n command names nearest to name by
// edit distance (very different names are not suggested).
func (c *CorpusIndex) ClosestCommands(name string, n int) []string {
	type scored struct {
		name string
		d    int
	}
	res := make([]scored, 0, len(c.Commands))
	for _, cmd := range c.Commands {
		res = append(res, scored{cmd.Name, levenshtein(strings.ToLower(name), strings.ToLower(cmd.Name))})
	}
	sort.Slice(res, func(i, j int) bool { return res[i].d < res[j].d })
	out := make([]string, 0, n)
	for i := 0; i < len(res) && i < n; i++ {
		if res[i].d > 6 {
			break
		}
		out = append(out, res[i].name)
	}
	return out
}

// ClosestParams returns up to n parameter names of cmd nearest to p.
func (cmd Command) ClosestParams(p string, n int) []string {
	type scored struct {
		name string
		d    int
	}
	res := make([]scored, 0, len(cmd.Params))
	for _, pp := range cmd.Params {
		res = append(res, scored{pp.Name, levenshtein(strings.ToLower(p), strings.ToLower(pp.Name))})
	}
	sort.Slice(res, func(i, j int) bool { return res[i].d < res[j].d })
	out := make([]string, 0, n)
	for i := 0; i < len(res) && i < n; i++ {
		if res[i].d > 4 {
			break
		}
		out = append(out, "-"+res[i].name)
	}
	return out
}

func levenshtein(a, b string) int {
	la, lb := len(a), len(b)
	prev := make([]int, lb+1)
	cur := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		cur[0] = i
		for j := 1; j <= lb; j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, min(cur[j-1]+1, prev[j-1]+cost))
		}
		prev, cur = cur, prev
	}
	return prev[lb]
}
