package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"time"

	"github.com/spf13/cobra"

	"github.com/kapojko/psw/internal/config"
	"github.com/kapojko/psw/internal/engine"
)

// loadBuiltinEngine loads config and builds an Engine from the builtin provider.
func loadBuiltinEngine(verbose bool) (*engine.Engine, *config.Config, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, err
	}
	bc := cfg.Providers.Builtin
	if bc == nil || !bc.IsEnabled() {
		return nil, nil, fmt.Errorf("builtin provider is not enabled. Set builtin.enabled=true and builtin.model_dir in config (or run 'psw -s' to configure it interactively)")
	}
	eng, err := engine.New(bc, verbose)
	if err != nil {
		return nil, nil, err
	}
	return eng, cfg, nil
}

func newEngineCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "engine <start|stop|status|run>",
		Short: "Manage the builtin offline llama.cpp engine",
		Long: `Manage the builtin (in-repo) offline llama.cpp engine.

The engine serves an external GGUF model from the configured model_dir on a
local port. Use 'psw engine start' to warm it before a query, 'status' to see
whether it is running, and 'stop' to unload it.`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			return c.Help()
		},
	}
	cmd.AddCommand(newEngineStartCommand())
	cmd.AddCommand(newEngineStopCommand())
	cmd.AddCommand(newEngineStatusCommand())
	cmd.AddCommand(newEngineRunCommand())
	return cmd
}

func newEngineStartCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "start [model]",
		Short: "Start (or attach to) the builtin engine",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			eng, cfg, err := loadBuiltinEngine(false)
			if err != nil {
				return err
			}
			modelSel := cfg.Providers.Builtin.GetModel()
			if len(args) == 1 {
				modelSel = args[0]
			}
			prog := newProgress()
			prog.begin("starting engine (model load can take a minute)")
			res, err := eng.Ensure(context.Background(), modelSel)
			prog.stop()
			if err != nil {
				return err
			}
			e := res.Endpoint
			if res.StartedByUs {
				fmt.Printf("builtin engine started: %s\n", e.BaseURL)
			} else {
				fmt.Printf("builtin engine already running: %s\n", e.BaseURL)
			}
			fmt.Printf("  model: %s\n  pid:   %d\n  port:  %d\n", e.ModelID, e.PID, e.Port)
			return nil
		},
	}
}

func newEngineStopCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "stop",
		Short: "Stop the builtin engine",
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, args []string) error {
			eng, _, err := loadBuiltinEngine(false)
			if err != nil {
				return err
			}
			if err := eng.Stop(); err != nil {
				return err
			}
			if st, _ := eng.Status(); st != nil && st.Running {
				fmt.Println("engine may still be running (it was started externally)")
			} else {
				fmt.Println("builtin engine stopped")
			}
			return nil
		},
	}
}

func newEngineStatusCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show the builtin engine status",
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, args []string) error {
			eng, _, err := loadBuiltinEngine(false)
			if err != nil {
				return err
			}
			st, err := eng.Status()
			if err != nil {
				return err
			}
			if !st.Running {
				fmt.Println("builtin engine: not running")
				return nil
			}
			fmt.Println("builtin engine: running")
			fmt.Printf("  model:       %s\n", st.ModelID)
			fmt.Printf("  model file:  %s\n", st.ModelFile)
			fmt.Printf("  pid:         %d\n", st.PID)
			fmt.Printf("  port:        %d\n", st.Port)
			fmt.Printf("  health:      %v\n", st.HealthOK)
			fmt.Printf("  started:     %s\n", st.StartedAt.Local().Format(time.RFC3339))
			fmt.Printf("  last active: %s\n", st.LastActive.Local().Format(time.RFC3339))
			return nil
		},
	}
}

func newEngineRunCommand() *cobra.Command {
	var ttl time.Duration
	cmd := &cobra.Command{
		Use:   "run",
		Short: "Run the engine with an idle-TTL watchdog",
		Long: `Start (or attach to) the builtin engine and enforce the idle TTL while you
work: every successful psw request refreshes the engine's idle clock, and
when it has served no request for --ttl the watchdog stops the engine and
exits. With --ttl omitted, builtin.ttl_seconds from the config is used.

Ctrl+C stops the engine and exits.`,
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, args []string) error {
			eng, cfg, err := loadBuiltinEngine(false)
			if err != nil {
				return err
			}
			bc := cfg.Providers.Builtin
			if ttl <= 0 {
				ttl = time.Duration(bc.GetTTLSeconds()) * time.Second
			}
			ctx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt)
			defer stopSignals()

			prog := newProgress()
			prog.begin("starting engine (model load can take a minute)")
			res, err := eng.Ensure(ctx, bc.GetModel())
			prog.stop()
			if err != nil {
				return err
			}
			// A fresh `run` session gets a fresh idle clock, not whatever the
			// previous session left behind.
			if err := eng.MarkActive(); err != nil {
				return fmt.Errorf("refresh last_active: %w", err)
			}
			if res.StartedByUs {
				fmt.Printf("builtin engine started: %s\n", res.Endpoint.BaseURL)
			} else {
				fmt.Printf("builtin engine already running: %s\n", res.Endpoint.BaseURL)
			}
			fmt.Printf("watching idle ttl=%s (Ctrl+C stops the engine)\n", ttl)

			stoppedByUs, err := eng.Watch(ctx, ttl)
			switch {
			case err != nil && !errors.Is(err, context.Canceled):
				return err
			case ctx.Err() != nil:
				// Ctrl+C: stop the engine too (decided in the Milestone D session).
				fmt.Print("stopping engine... ")
				if serr := eng.Stop(); serr != nil {
					fmt.Printf("failed: %v\n", serr)
					return serr
				}
				fmt.Println("engine stopped")
			case stoppedByUs:
				fmt.Println("engine idle for ttl — unloaded")
			default:
				fmt.Println("engine is no longer running — watchdog exited")
			}
			return nil
		},
	}
	cmd.Flags().DurationVar(&ttl, "ttl", 0, "idle time before the watchdog stops the engine (e.g. 30m; default: builtin.ttl_seconds from config)")
	return cmd
}
