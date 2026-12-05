package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/kapojko/psw/internal/config"
	"github.com/kapojko/psw/internal/engine"
)

// loadBuiltinEngine loads config and builds an Engine from the builtin provider.
// device is the -d/--device selection (empty = config default = CPU); the
// backend (CPU vs Vulkan engine build) is resolved from it.
func loadBuiltinEngine(verbose bool, device string) (*engine.Engine, *config.Config, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, err
	}
	bc := cfg.Providers.Builtin
	if bc == nil || !bc.IsEnabled() {
		return nil, nil, fmt.Errorf("builtin provider is not enabled. Set builtin.enabled=true and builtin.model_dir in config (or run 'psw -s' to configure it interactively)")
	}
	eng, err := engine.New(bc, verbose, device)
	if err != nil {
		return nil, nil, err
	}
	return eng, cfg, nil
}

// runListDevices probes the Vulkan engine's devices live (no cache: devices
// and free memory come from the same ~220 ms probe) and prints them with
// their auto-selection class, plus what auto would pick for the configured
// model.
func runListDevices() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}
	bc := cfg.Providers.Builtin
	devices, err := engine.ProbeDevices(bc)
	if err != nil {
		return err
	}
	if len(devices) == 0 {
		fmt.Println("no Vulkan devices found; auto selection will use the CPU engine")
		return nil
	}
	for _, d := range devices {
		fmt.Printf("%s: %s [%s] %d MiB total, %d MiB free\n", d.Name, d.Desc, d.Class, d.TotalMiB, d.FreeMiB)
	}
	if bc == nil {
		return nil
	}
	// What auto would pick for the configured model (best effort: skip the
	// recommendation when the model is not on disk).
	modelSel := bc.GetModel()
	modelID, modelPath, derr := engine.DiscoverModel(bc.ModelDir, modelSel)
	if derr != nil {
		return nil
	}
	needed := engine.EstimateVRAMMiB(modelID, modelPath)
	dev, onGPU, reason := engine.AutoSelect(devices, needed, bc.GetDevicePriority())
	target := "the CPU engine"
	if onGPU {
		target = fmt.Sprintf("%s (%s)", dev.Name, dev.Desc)
	}
	fmt.Printf("auto for model %s (needs ~%d MiB, priority %s): %s — %s\n",
		modelSel, needed, strings.Join(bc.GetDevicePriority(), " > "), target, reason)
	return nil
}

func newEngineCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "engine <start|stop|status|run|list-devices>",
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
	cmd.AddCommand(newEngineListDevicesCommand())
	return cmd
}

// deviceFlag registers -d/--device on an engine subcommand.
func deviceFlag(cmd *cobra.Command) {
	cmd.Flags().StringP("device", "d", "", "Inference device: 'auto' (default, pick by builtin.device_priority), 'cpu', or a Vulkan device name (see 'psw engine list-devices')")
}

// deviceValue reads the -d/--device flag value from a command (empty = default).
func deviceValue(cmd *cobra.Command) string {
	v, _ := cmd.Flags().GetString("device")
	return v
}

func newEngineStartCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "start [model]",
		Short: "Start (or attach to) the builtin engine",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			device := deviceValue(c)
			eng, cfg, err := loadBuiltinEngine(false, device)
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
			fmt.Printf("  model: %s\n  pid:   %d\n  port:  %d\n  backend: %s (%s)\n", e.ModelID, e.PID, e.Port, eng.Backend(), eng.Device())
			return nil
		},
	}
	deviceFlag(cmd)
	return cmd
}

func newEngineStopCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "stop",
		Short: "Stop the builtin engine",
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, args []string) error {
			eng, _, err := loadBuiltinEngine(false, "")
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
			eng, _, err := loadBuiltinEngine(false, "")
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
			if st.Backend != "" {
				fmt.Printf("  backend:     %s (%s)\n", st.Backend, st.Device)
			}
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
			device := deviceValue(c)
			eng, cfg, err := loadBuiltinEngine(false, device)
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
	deviceFlag(cmd)
	return cmd
}

func newEngineListDevicesCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "list-devices",
		Short: "List devices available to the Vulkan engine build",
		Long: `Probe the offload devices (GPU/iGPU) seen by the bundled Vulkan engine build
(engine/win-x64-vk) and print them with their auto-selection class (dgpu /
igpu), total and free memory, plus the device auto selection would pick for
the configured model. The CPU engine build has no offload devices. Use a
device name with 'psw engine start -d <name>' or the global '-d <name>' flag
to pin a device instead of auto selection.`,
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, args []string) error {
			return runListDevices()
		},
	}
}
