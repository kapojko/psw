package cli

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/fatih/color"
	"github.com/spf13/cobra"

	"github.com/kapojko/psw/internal/config"
	"github.com/kapojko/psw/internal/harness"
	"github.com/kapojko/psw/internal/llm"
	"github.com/kapojko/psw/internal/powershell"
	"github.com/kapojko/psw/internal/prompt"
)

var (
	commandColor        = color.New(color.FgHiMagenta) // orange (bright yellow)
	descriptionColor    = color.New(color.FgWhite)     // dark grey
	copiedColor         = color.New(color.FgHiBlue)    // medium grey
	invalidCommandColor = color.New(color.FgRed)       // red for invalid syntax
	traceColor          = color.New(color.FgHiBlack)   // grey for verbose model traces
)

// NewRootCommand creates the root cobra command
func NewRootCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "psw [flags] [prompt...]",
		Short:   "PowerShell assistant - ask questions about PowerShell commands",
		Version: Version,
		Long: `psw (powershell what?) is a CLI tool that helps with PowerShell commands.
It sends your question to an LLM and returns the appropriate PowerShell command.

Examples:
  psw "./dir1" get used size
  psw list all files in current directory
  psw -c "list files in current directory"
  psw -c                    # Copy last command to clipboard
  psw -q "what is GOPATH?"
  psw -m openrouter/anthropic/claude-3.5-sonnet how to zip a folder
  psw -e "list files"       # Get command and optionally execute it`,
		Args: cobra.ArbitraryArgs,
		RunE: runRoot,
	}

	cmd.Flags().StringVarP(&flags.Model, "model", "m", "", "Override default model (format: provider/model)")
	cmd.Flags().BoolVarP(&flags.Setup, "setup", "s", false, "Run interactive setup wizard")
	cmd.Flags().BoolVarP(&flags.Copy, "copy", "c", false, "Copy command to clipboard")
	cmd.Flags().BoolVarP(&flags.Question, "question", "q", false, "General question mode (not PowerShell-specific)")
	cmd.Flags().BoolVarP(&flags.Exec, "exec", "e", false, "Execute the command after syntax check")
	cmd.Flags().BoolVarP(&flags.Verbose, "verbose", "v", false, "Verbose output: grey model trace (thinking, tool calls, rejects) + debug info")
	cmd.Flags().StringVarP(&flags.Mode, "mode", "", "", "Operation mode: harness (default), command, or question")
	cmd.Flags().StringVarP(&flags.Device, "device", "d", "", "Inference device for the builtin engine: 'auto' (default, pick by memory + priority), 'cpu', or a Vulkan device name (see --list-devices)")
	cmd.Flags().BoolVar(&flags.ListDevices, "list-devices", false, "List devices available to the builtin engine (Vulkan build) and exit")

	// Add --help flag for compatibility
	cmd.Flags().BoolP("help", "h", false, "Help for psw")

	cmd.AddCommand(newEngineCommand())

	return cmd
}

func runRoot(cmd *cobra.Command, args []string) error {
	if flags.Setup {
		return RunConfig()
	}

	// --list-devices: print the Vulkan engine's devices and exit (no builtin
	// provider required; the engine binary just has to be present).
	if flags.ListDevices {
		return runListDevices()
	}

	// Validate mutually exclusive flags
	if flags.Copy && flags.Exec {
		return fmt.Errorf("cannot use --copy (-c) and --exec (-e) together")
	}

	// Load config
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	// -d/--device applies to the builtin provider for this run only; the
	// field is json:"-" so it is never persisted. Empty means auto.
	if flags.Device != "" && cfg.Providers.Builtin != nil {
		cfg.Providers.Builtin.Device = flags.Device
	}

	// Handle -c with empty prompt: copy last command
	userPrompt := strings.Join(args, " ")
	if flags.Copy && userPrompt == "" {
		if cfg.LastRequest == nil || cfg.LastRequest.Command == "" {
			return fmt.Errorf("no previous request found. Run a query first")
		}
		if err := CopyToClipboard(cfg.LastRequest.Command); err != nil {
			return fmt.Errorf("failed to copy to clipboard: %w", err)
		}
		printOutput(cfg.LastRequest.Command, "", true, true, nil)
		return nil
	}

	if userPrompt == "" {
		return fmt.Errorf("no prompt provided. Usage: psw [flags] [prompt...]")
	}

	// Determine model to use
	var modelRef config.ModelRef
	if flags.Model != "" {
		modelRef, err = config.ParseModelRef(flags.Model)
		if err != nil {
			return fmt.Errorf("invalid model flag: %w", err)
		}
	} else if cfg.DefaultModel != nil {
		modelRef = *cfg.DefaultModel
	} else {
		return fmt.Errorf("no model specified and no default model configured. Run 'psw -s' to set up")
	}

	if flags.Verbose {
		log.Printf("[DEBUG] Using model: %s/%s", modelRef.Provider, modelRef.ModelID)
	}

	// Get provider config
	providerCfg := cfg.Providers.GetProvider(modelRef.Provider)
	if providerCfg == nil {
		return fmt.Errorf("provider %s not configured", modelRef.Provider)
	}

	if !providerCfg.IsEnabled() {
		return fmt.Errorf("provider %s is not enabled. Run 'psw -s' to enable it", modelRef.Provider)
	}

	// Create LLM client
	client, err := llm.NewClient(providerCfg, cfg.Proxy, flags.Verbose)
	if err != nil {
		return fmt.Errorf("failed to create LLM client: %w", err)
	}

	// Clean-exit lifecycle for the builtin engine (PLAN §1.2 E2): if this run
	// started the engine and clean-exit is selected (the default), stop it
	// when psw exits.
	if bc, ok := providerCfg.(*config.BuiltinConfig); ok && bc.GetKillOnExit() {
		if tc, ok := client.(interface{ Teardown() error }); ok {
			defer func() {
				if terr := tc.Teardown(); terr != nil && flags.Verbose {
					log.Printf("[DEBUG] builtin engine teardown: %v", terr)
				}
			}()
		}
	}

	ctx := context.Background()

	// Resolve effective mode: explicit -mode > -q > default harness.
	mode := flags.Mode
	switch {
	case mode == "" && flags.Question:
		mode = "question"
	case mode == "":
		mode = "harness"
	case mode != "harness" && mode != "command" && mode != "question":
		return fmt.Errorf("invalid mode %q (use harness, command, or question)", mode)
	}

	// PS7 expectation (PLAN D14): warn once when only Windows PowerShell 5.1 is
	// available — parsing/execution degrade, but PS5-style commands still work.
	if mode != "question" {
		if w := powershell.ShellWarning(); w != "" {
			fmt.Fprintln(os.Stderr, "Warning: "+w)
		}
	}

	// One-time notice when the builtin engine needs a cold start: the model
	// load dominates the first request's latency (PLAN Phase 5 CLI UX).
	if bc, ok := client.(*llm.BuiltinClient); ok && !bc.EngineRunning() {
		fmt.Fprintln(os.Stderr, "local engine is not running — starting it (model load can take a minute)")
	}

	// Harness mode (default): tool-calling search -> compose -> submit -> repair loop.
	if mode == "harness" {
		tc, ok := client.(llm.ToolCallingClient)
		if ok {
			prog := newProgress()
			prog.begin("model thinking")
			opts := harness.Options{
				EnvBlock:    powershell.EnvironmentBlock(),
				MaxSearches: 3,
				MaxRepairs:  2,
				Note:        prog.setLabel,
			}
			if flags.Verbose {
				opts.Trace = printTrace
			}
			res, err := harness.Run(ctx, tc, modelRef.ModelID, userPrompt, opts)
			prog.stop()
			if err != nil {
				return fmt.Errorf("harness: %w", err)
			}
			cfg.LastRequest = &config.LastRequest{Prompt: userPrompt, Command: res.Command}
			if saveErr := cfg.Save(); saveErr != nil {
				fmt.Fprintf(os.Stderr, "Warning: failed to save last request: %v\n", saveErr)
			}
			if flags.Verbose {
				log.Printf("[DEBUG] harness: %d searches, %d repairs, accepted=%v fallback=%v", res.Searches, res.Repairs, res.Accepted, res.Fallback)
			}
			return deliver(res.Command, res.Explanation, res.Accepted, res.Problems)
		}
		fmt.Fprintln(os.Stderr, "Note: harness mode is not supported by this provider; falling back to command mode.")
		mode = "command"
	}

	// Command / question mode (existing single-shot path).
	var messages []llm.Message
	if mode == "question" {
		messages = prompt.BuildQuestionMessages(userPrompt)
	} else {
		messages = prompt.BuildMessages(userPrompt)
	}

	prog := newProgress()
	prog.begin("model thinking")
	response, err := client.ChatCompletion(ctx, modelRef.ModelID, messages)
	prog.stop()
	if err != nil {
		return fmt.Errorf("LLM request failed: %w", err)
	}

	if mode == "question" {
		fmt.Println(response)
		return nil
	}

	command, explanation := prompt.ParseResponse(response)
	cfg.LastRequest = &config.LastRequest{Prompt: userPrompt, Command: command}
	if saveErr := cfg.Save(); saveErr != nil {
		fmt.Fprintf(os.Stderr, "Warning: failed to save last request: %v\n", saveErr)
	}
	syntaxValid, syntaxErrors := powershell.CheckSyntax(command)
	return deliver(command, explanation, syntaxValid, syntaxErrors)
}

// printTrace renders a harness verbose-trace event in grey on stderr
// (stdout stays pipeable). One line per source line.
func printTrace(kind, text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		traceColor.Fprintf(os.Stderr, "  %-10s %s\n", kind+":", line)
	}
}

// deliver handles the shared tail for command + harness modes: copy / exec /
// print, driven by the -c / -e flags.
func deliver(command, explanation string, syntaxValid bool, syntaxErrors []string) error {
	if flags.Copy {
		if err := CopyToClipboard(command); err != nil {
			return fmt.Errorf("failed to copy to clipboard: %w", err)
		}
		printOutput(command, explanation, true, syntaxValid, syntaxErrors)
	} else if flags.Exec {
		printOutput(command, explanation, false, syntaxValid, syntaxErrors)
		if !syntaxValid {
			return nil
		}
		fmt.Print("Execute command? [e/y to execute, any other to cancel]: ")
		reader := bufio.NewReader(os.Stdin)
		input, _ := reader.ReadString('\n')
		input = strings.TrimSpace(strings.ToLower(input))
		if input == "e" || input == "y" {
			fmt.Println()
			if err := powershell.Execute(command); err != nil {
				return fmt.Errorf("execution failed: %w", err)
			}
		}
	} else {
		printOutput(command, explanation, false, syntaxValid, syntaxErrors)
	}
	return nil
}

func printOutput(command, explanation string, copied bool, syntaxValid bool, syntaxErrors []string) {
	if !syntaxValid {
		invalidCommandColor.Print("! Syntax error")
		if len(syntaxErrors) > 0 {
			invalidCommandColor.Printf(": %s", strings.TrimSpace(syntaxErrors[0]))
		}
		fmt.Println()
		invalidCommandColor.Println(command)
	} else {
		commandColor.Println(command)
	}
	if copied {
		copiedColor.Println("[Copied to clipboard]")
	}
	if explanation != "" {
		fmt.Println()
		descriptionColor.Println(explanation)
	}
}

// Execute runs the CLI
func Execute() {
	cmd := NewRootCommand()
	if err := cmd.Execute(); err != nil {
		os.Exit(1)
	}
}
