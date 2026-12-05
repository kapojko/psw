package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/kapojko/psw/internal/llm"
	"github.com/kapojko/psw/internal/powershell"
	"github.com/kapojko/psw/internal/tools"
)

const maxRounds = 8

// systemPrompt is the fully procedural harness prompt (PLAN §1.3).
const baseSystemPrompt = `You are psw. Output: one PowerShell command.

Tools:
- search(pattern): regex grep over the PowerShell knowledge base (cmdlet names, aliases, descriptions, parameters, recipes). Case-insensitive. Searching one cmdlet name or alias returns its full parameter card.
- submit_command(command): deliver the command. The harness validates it. Problems -> fix and submit again. OK -> stop.

Steps:
1. Choose the cmdlets for the task.
2. search each of them. Use names and parameters from the results.
3. Write one command. No filters the user did not ask for.
4. submit_command.

Think in 1-3 sentences before acting. Max 3 searches.`

// Result is the outcome of a harness run.
type Result struct {
	Command     string
	Explanation string
	Accepted    bool
	Problems    []string
	Searches    int
	Repairs     int
	Fallback    bool
}

// Options configures a harness run.
type Options struct {
	CorpusDir   string
	EnvBlock    string
	MaxSearches int
	MaxRepairs  int
	// Resolver lazily resolves command names outside the tier-1 corpus
	// (PLAN D13). When nil, the harness reflects them on the machine via
	// powershell.ReflectCommands (batched, cached per run).
	Resolver CommandResolver
	// Note, when non-nil, receives short human-readable phase labels ("model
	// thinking", "searching corpus (2/3)", ...) for progress indication.
	// The harness never prints anything itself.
	Note func(label string)
	// Trace, when non-nil, receives fine-grained run events for verbose
	// output: kind is "thinking" (model text), "tool-call" (rendered tool
	// invocation) or "rejected" (validator problems). The harness never
	// prints anything itself.
	Trace func(kind, text string)
}

// Run drives the search -> compose -> submit -> repair loop to completion.
func Run(ctx context.Context, client llm.ToolCallingClient, model, userRequest string, opts Options) (*Result, error) {
	corpusDir := opts.CorpusDir
	if corpusDir == "" {
		var err error
		corpusDir, err = tools.LocateCorpusDir()
		if err != nil {
			return nil, fmt.Errorf("locate corpus: %w", err)
		}
	}
	idx, err := tools.LoadCorpus(corpusDir)
	if err != nil {
		return nil, err
	}
	spec := tools.Definitions()

	maxSearches := opts.MaxSearches
	if maxSearches <= 0 {
		maxSearches = 3
	}
	maxRepairs := opts.MaxRepairs
	if maxRepairs <= 0 {
		maxRepairs = 2
	}

	// Machine knowledge (PLAN D13): per-machine state lines (installed
	// modules, drives, services) join the searchable baseline under the
	// same hit cap. Best-effort — a reflection failure degrades to the
	// shipped baseline, never to a failed run.
	if ms, merr := powershell.EnsureMachineStateFile(); merr == nil {
		exclude := map[string]bool{}
		for _, c := range idx.Commands {
			exclude[strings.ToLower(c.Module)] = true
		}
		idx.AttachMachineLines(powershell.MachineStateLines(ms, exclude))
	}

	// Lazy tier-2 validator fallback (PLAN D13), cached per run so repair
	// rounds do not re-reflect the same names.
	resolver := opts.Resolver
	if resolver == nil {
		cache := map[string]tools.Command{}
		resolver = func(names []string) map[string]tools.Command {
			todo := make([]string, 0, len(names))
			for _, n := range names {
				if _, ok := cache[n]; !ok {
					todo = append(todo, n)
				}
			}
			if len(todo) > 0 {
				if refl, rerr := powershell.ReflectCommands(todo); rerr == nil {
					for _, n := range todo {
						rc, ok := refl[strings.ToLower(n)]
						if !ok {
							continue
						}
						cmds := make([]tools.Param, 0, len(rc.Params))
						for _, p := range rc.Params {
							cmds = append(cmds, tools.Param{Name: p.Name, Aliases: p.Aliases})
						}
						cache[n] = tools.Command{Name: rc.Name, Params: cmds}
					}
				}
			}
			out := make(map[string]tools.Command, len(names))
			for _, n := range names {
				if c, ok := cache[n]; ok {
					out[n] = c
				}
			}
			return out
		}
	}

	sys := baseSystemPrompt
	if strings.TrimSpace(opts.EnvBlock) != "" {
		sys += "\n\n" + opts.EnvBlock
	}
	messages := []llm.Message{
		{Role: "system", Content: sys},
		{Role: "user", Content: userRequest},
	}

	searches, repairs := 0, 0
	lastCommand, lastExplain := "", ""
	lastProblems := []string{}
	sawSubmit := false
	note := func(label string) {
		if opts.Note != nil {
			opts.Note(label)
		}
	}
	trace := func(kind, text string) {
		if opts.Trace != nil {
			opts.Trace(kind, text)
		}
	}

	for round := 0; round < maxRounds; round++ {
		note("model thinking")
		resp, err := client.ChatCompletionWithTools(ctx, model, messages, spec)
		if err != nil {
			return nil, err
		}
		if resp.Timings != nil {
			trace("timings", formatTimings(resp.Timings))
		}
		if strings.TrimSpace(resp.Reasoning) != "" {
			trace("thinking", resp.Reasoning)
		}

		asst := llm.Message{Role: "assistant", Content: resp.Content, Reasoning: resp.Reasoning}
		for _, tc := range resp.ToolCalls {
			asst.ToolCalls = append(asst.ToolCalls, tc)
			trace("tool-call", formatToolCall(tc))
		}
		messages = append(messages, asst)

		if len(resp.ToolCalls) == 0 {
			// No tool call: the model produced a final text answer.
			if sawSubmit {
				return finish(lastCommand, lastExplain, lastProblems, searches, repairs), nil
			}
			cmd := strings.TrimSpace(resp.Content)
			problems := ValidateCommandWithResolver(cmd, idx, resolver)
			if len(problems) > 0 {
				trace("rejected", renderRejected(problems))
			}
			return &Result{Command: cmd, Explanation: resp.Content, Accepted: len(problems) == 0, Problems: problems, Searches: searches, Repairs: repairs, Fallback: len(problems) > 0}, nil
		}

		// With tool calls, the text content is the model's reasoning.
		if strings.TrimSpace(resp.Content) != "" {
			trace("thinking", strings.TrimSpace(resp.Content))
		}

		for _, tc := range resp.ToolCalls {
			switch tc.Name {
			case "search":
				var args struct {
					Pattern string `json:"pattern"`
					Before  int    `json:"before"`
					After   int    `json:"after"`
				}
				if err := json.Unmarshal([]byte(tc.Arguments), &args); err != nil {
					messages = append(messages, llm.Message{Role: "tool", ToolCallID: tc.ID, Content: "invalid search arguments"})
					continue
				}
				if searches >= maxSearches {
					messages = append(messages, llm.Message{Role: "tool", ToolCallID: tc.ID, Content: "Search limit (3) reached. Compose your command from what you have and call submit_command now."})
					continue
				}
				searches++
				note(fmt.Sprintf("searching corpus (%d/%d)", searches, maxSearches))
				messages = append(messages, llm.Message{Role: "tool", ToolCallID: tc.ID, Content: idx.Search(args.Pattern)})
			case "submit_command":
				var args struct {
					Command     string `json:"command"`
					Explanation string `json:"explanation"`
				}
				if err := json.Unmarshal([]byte(tc.Arguments), &args); err != nil {
					messages = append(messages, llm.Message{Role: "tool", ToolCallID: tc.ID, Content: "invalid submit_command arguments"})
					continue
				}
				sawSubmit = true
				lastCommand, lastExplain = args.Command, args.Explanation
				note("validating command")
				problems := ValidateCommandWithResolver(args.Command, idx, resolver)
				lastProblems = problems
				if len(problems) == 0 {
					messages = append(messages, llm.Message{Role: "tool", ToolCallID: tc.ID, Content: "OK: command accepted."})
					return &Result{Command: args.Command, Explanation: args.Explanation, Accepted: true, Searches: searches, Repairs: repairs}, nil
				}
				if repairs >= maxRepairs {
					return finish(args.Command, args.Explanation, problems, searches, repairs), nil
				}
				repairs++
				note(fmt.Sprintf("repairing (%d/%d)", repairs, maxRepairs))
				rejected := renderRejected(problems)
				trace("rejected", rejected)
				messages = append(messages, llm.Message{Role: "tool", ToolCallID: tc.ID, Content: rejected})
			default:
				messages = append(messages, llm.Message{Role: "tool", ToolCallID: tc.ID, Content: "unknown tool: " + tc.Name})
			}
		}
	}

	return finish(lastCommand, lastExplain, lastProblems, searches, repairs), nil
}

func finish(command, explanation string, problems []string, searches, repairs int) *Result {
	fallback := false
	if command == "" {
		fallback = true
	}
	if len(problems) > 0 && command != "" {
		fallback = true
	}
	return &Result{
		Command:     command,
		Explanation: explanation,
		Accepted:    len(problems) == 0,
		Problems:    problems,
		Searches:    searches,
		Repairs:     repairs,
		Fallback:    fallback,
	}
}

// formatTimings renders provider-reported request timings for verbose
// traces (currently only the builtin llama-server engine reports them).
func formatTimings(t *llm.Timings) string {
	return fmt.Sprintf("prefill %.1f tok/s (%d tok / %.2fs), decode %.1f tok/s (%d tok / %.2fs)",
		t.PromptPerSecond, t.PromptN, t.PromptMs/1000,
		t.PredictedPerSecond, t.PredictedN, t.PredictedMs/1000)
}

// formatToolCall renders a tool invocation readably for verbose traces.
func formatToolCall(tc llm.ToolCall) string {
	var args struct {
		Pattern     string `json:"pattern"`
		Command     string `json:"command"`
		Explanation string `json:"explanation"`
	}
	if err := json.Unmarshal([]byte(tc.Arguments), &args); err != nil {
		return fmt.Sprintf("%s(%s)", tc.Name, tc.Arguments)
	}
	switch tc.Name {
	case "search":
		return fmt.Sprintf("search(pattern=%q)", args.Pattern)
	case "submit_command":
		if args.Explanation != "" {
			return fmt.Sprintf("submit_command(command=%q, explanation=%q)", args.Command, args.Explanation)
		}
		return fmt.Sprintf("submit_command(command=%q)", args.Command)
	default:
		return fmt.Sprintf("%s(%s)", tc.Name, tc.Arguments)
	}
}

func renderRejected(problems []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "REJECTED (%d problem%s):\n", len(problems), plural(len(problems)))
	for i, p := range problems {
		fmt.Fprintf(&b, "%d. %s\n", i+1, p)
	}
	b.WriteString("Fix and submit_command again.")
	return b.String()
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
