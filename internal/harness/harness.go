package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/kapojko/psw/internal/llm"
	"github.com/kapojko/psw/internal/tools"
)

const maxRounds = 8

// systemPrompt is the fully procedural harness prompt (PLAN §1.3).
const baseSystemPrompt = `You are psw. Output: one PowerShell command.

Tools:
- search(pattern): regex grep over the PowerShell knowledge base (commands, parameters, recipes). Case-insensitive.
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

	for round := 0; round < maxRounds; round++ {
		resp, err := client.ChatCompletionWithTools(ctx, model, messages, spec)
		if err != nil {
			return nil, err
		}

		asst := llm.Message{Role: "assistant", Content: resp.Content}
		for _, tc := range resp.ToolCalls {
			asst.ToolCalls = append(asst.ToolCalls, tc)
		}
		messages = append(messages, asst)

		if len(resp.ToolCalls) == 0 {
			// No tool call: the model produced a final text answer.
			if sawSubmit {
				return finish(lastCommand, lastExplain, lastProblems, searches, repairs), nil
			}
			cmd := strings.TrimSpace(resp.Content)
			problems := ValidateCommand(cmd, idx)
			return &Result{Command: cmd, Explanation: resp.Content, Accepted: len(problems) == 0, Problems: problems, Searches: searches, Repairs: repairs, Fallback: len(problems) > 0}, nil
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
				problems := ValidateCommand(args.Command, idx)
				lastProblems = problems
				if len(problems) == 0 {
					messages = append(messages, llm.Message{Role: "tool", ToolCallID: tc.ID, Content: "OK: command accepted."})
					return &Result{Command: args.Command, Explanation: args.Explanation, Accepted: true, Searches: searches, Repairs: repairs}, nil
				}
				if repairs >= maxRepairs {
					return finish(args.Command, args.Explanation, problems, searches, repairs), nil
				}
				repairs++
				messages = append(messages, llm.Message{Role: "tool", ToolCallID: tc.ID, Content: renderRejected(problems)})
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
