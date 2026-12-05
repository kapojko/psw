package engine

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/kapojko/psw/internal/config"
)

// Backend names of the two bundled engine builds.
const (
	BackendCPU    = "cpu"
	BackendVulkan = "vulkan"

	// DeviceAuto is the device selection that triggers automatic device
	// selection: probe the Vulkan devices, classify them, and pick by the
	// configured priority (builtin.device_priority, default dgpu>igpu>cpu).
	// An empty -d/--device flag also means auto.
	DeviceAuto = "auto"
)

// Endpoint describes a running engine endpoint.
type Endpoint struct {
	BaseURL string // http://127.0.0.1:<port>/v1
	Port    int
	ModelID string
	PID     int
}

// EnsureResult is returned by Ensure.
type EnsureResult struct {
	Endpoint    *Endpoint
	StartedByUs bool // true if this call spawned the engine
}

// Engine manages the lifecycle of a single builtin llama-server.
type Engine struct {
	cfg     *config.BuiltinConfig
	backend string // BackendCPU or BackendVulkan
	device  string // device selection as resolved ("cpu" for the CPU backend)
	exePath string
	exeDir  string
	port    int
	log     *log.Logger
}

// ResolveBackend maps a device selection to a backend name. "cpu"
// (case-insensitive; empty means the default) selects the CPU build; every
// other device name selects the Vulkan build.
func ResolveBackend(device string) string {
	d := strings.TrimSpace(device)
	if d == "" || strings.EqualFold(d, "cpu") {
		return BackendCPU
	}
	return BackendVulkan
}

// NormalizeDevice trims the device selection and applies the default. An
// empty selection means "auto" (see DeviceAuto).
func NormalizeDevice(device string) string {
	if d := strings.TrimSpace(device); d != "" {
		return d
	}
	return DeviceAuto
}

// EngineDirFor returns the engine build directory for a backend. The config
// overrides (cfg.EngineDir for CPU, cfg.EngineDirVK for Vulkan) win when set;
// otherwise the defaults are <psw.exe dir>/engine/win-x64-cpu and
// <psw.exe dir>/engine/win-x64-vk.
func EngineDirFor(cfg *config.BuiltinConfig, backend string) string {
	var override, subdir string
	if backend == BackendVulkan {
		override = cfg.EngineDirVK
		subdir = filepath.Join("engine", "win-x64-vk")
	} else {
		override = cfg.EngineDir
		subdir = filepath.Join("engine", "win-x64-cpu")
	}
	if override != "" {
		return override
	}
	if exe, err := os.Executable(); err == nil {
		return filepath.Join(filepath.Dir(exe), subdir)
	}
	return subdir
}

// New creates an Engine from a builtin provider config for the given device
// selection. cfg.Device is used when device is empty; an empty selection
// means DeviceAuto. For auto, the backend and engine executable are resolved
// later by Ensure (which knows the model and its memory need); for explicit
// selections the backend/exe are resolved here as before.
func New(cfg *config.BuiltinConfig, verbose bool, device string) (*Engine, error) {
	if device == "" {
		device = cfg.Device
	}
	device = NormalizeDevice(device)
	var l *log.Logger
	if verbose {
		l = log.New(os.Stderr, "[engine] ", log.LstdFlags)
	} else {
		l = log.New(io.Discard, "", 0)
	}
	e := &Engine{
		cfg:    cfg,
		device: device,
		port:   cfg.GetPort(),
		log:    l,
	}
	if device == DeviceAuto {
		// Backend/exe stay unresolved until Ensure picks the device.
		return e, nil
	}
	e.backend = ResolveBackend(device)
	base := EngineDirFor(cfg, e.backend)
	exePath, err := FindEngineExe(base)
	if err != nil {
		return nil, err
	}
	e.exePath = exePath
	e.exeDir = filepath.Dir(exePath)
	return e, nil
}

// Backend returns the resolved backend name ("cpu" or "vulkan"). For an auto
// engine it is empty until Ensure has run.
func (e *Engine) Backend() string { return e.backend }

// Device returns the resolved device name ("cpu", "VulkanN", or "auto"
// before resolution).
func (e *Engine) Device() string { return e.device }

// listDevicesRaw runs `llama-server.exe --list-devices` on the Vulkan engine
// build and returns its raw output. GPU and iGPU devices only appear in the
// Vulkan build; the CPU build has no offload devices to list.
func listDevicesRaw(cfg *config.BuiltinConfig) (string, error) {
	exePath, err := FindEngineExe(EngineDirFor(cfg, BackendVulkan))
	if err != nil {
		return "", err
	}
	cmd := exec.Command(exePath, "--list-devices")
	cmd.Dir = filepath.Dir(exePath)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("list devices (Vulkan engine): %s", msg)
	}
	out := strings.TrimSpace(stdout.String())
	if out == "" {
		return "", fmt.Errorf("Vulkan engine reported no devices")
	}
	return out, nil
}

// Ensure makes sure the requested model is running on the builtin engine and
// returns its endpoint. If a different supported model is already loaded it is
// stopped and the requested one started (the engine is single-model).
func (e *Engine) Ensure(ctx context.Context, modelSel string) (*EnsureResult, error) {
	modelID, modelPath, err := DiscoverModel(e.cfg.ModelDir, modelSel)
	if err != nil {
		return nil, err
	}

	// Auto device selection happens here (not in New) because the fit check
	// needs the resolved model file: known models use the measured VRAM
	// table, overrides fall back to a file-size estimate (devices.go).
	if e.device == DeviceAuto {
		dev, backend, reason, aerr := AutoSelectDevice(e.cfg, modelID, modelPath)
		if aerr != nil {
			e.log.Printf("auto device selection failed (%v); using cpu", aerr)
		}
		e.device = dev
		e.backend = backend
		e.log.Printf("auto device selection: device=%s backend=%s: %s", dev, backend, reason)
		base := EngineDirFor(e.cfg, backend)
		exePath, err := FindEngineExe(base)
		if err != nil {
			return nil, err
		}
		e.exePath = exePath
		e.exeDir = filepath.Dir(exePath)
	}

	if lock, exists, err := readLock(); err == nil && exists {
		path, alive := processPath(lock.PID)
		ours := alive && samePath(path, lock.EngineExe)
		if ours {
			if samePath(lock.EngineExe, e.exePath) && lock.ModelID == modelID && healthOK(lock.Port) {
				e.log.Printf("attaching to running engine pid=%d model=%s port=%d", lock.PID, lock.ModelID, lock.Port)
				return &EnsureResult{Endpoint: &Endpoint{
					BaseURL: baseURL(lock.Port), Port: lock.Port, ModelID: lock.ModelID, PID: lock.PID,
				}}, nil
			}
			// Wrong model, different exe, or unhealthy: stop the engine we recorded.
			e.log.Printf("stopping recorded engine pid=%d model=%s before starting %s", lock.PID, lock.ModelID, modelID)
			if terr := terminate(lock.PID); terr != nil {
				e.log.Printf("terminate pid=%d: %v", lock.PID, terr)
			}
			waitProcessGone(lock.PID)
			_ = removeLock()
		} else {
			e.log.Printf("removing stale engine lock (pid=%d alive=%v path=%q)", lock.PID, alive, path)
			_ = removeLock()
		}
	}

	// A foreign server already answering on our port would make the spawn fail
	// confusingly; report it clearly.
	if healthOK(e.port) {
		return nil, fmt.Errorf("port %d already serves an OpenAI-compatible endpoint (another llama-server?). Set builtin.port to a free port or stop that server", e.port)
	}

	return e.start(modelID, modelPath)
}

func (e *Engine) start(modelID, modelPath string) (*EnsureResult, error) {
	args := e.buildArgs(modelPath)
	e.log.Printf("starting engine: %s %s", e.exePath, strings.Join(args, " "))

	logFile, err := e.openLogFile()
	if err != nil {
		return nil, fmt.Errorf("open engine log: %w", err)
	}
	logPath := e.logFilePath()

	cmd := exec.Command(e.exePath, args...)
	cmd.Dir = e.exeDir
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	// On Windows a child is not killed when its parent exits, so the engine
	// survives psw exiting (resident-warm default). Clean-exit mode terminates
	// it explicitly via Teardown instead.
	if err := cmd.Start(); err != nil {
		logFile.Close()
		return nil, fmt.Errorf("start engine: %w (last lines in %s)", err, logPath)
	}
	pid := cmd.Process.Pid
	now := time.Now()
	lock := &Lock{
		PID: pid, Port: e.port, ModelID: modelID, ModelFile: modelPath,
		EngineExe: e.exePath, Backend: e.backend, Device: e.device,
		StartedAt: now, LastActive: now,
	}
	if err := writeLock(lock); err != nil {
		_ = terminate(pid)
		logFile.Close()
		return nil, fmt.Errorf("write engine lock: %w", err)
	}

	if err := e.waitReady(e.port, pid); err != nil {
		_ = terminate(pid)
		_ = removeLock()
		logFile.Close()
		return nil, err
	}
	logFile.Close()

	e.log.Printf("engine ready: %s (pid=%d model=%s)", baseURL(e.port), pid, modelID)
	return &EnsureResult{
		Endpoint:    &Endpoint{BaseURL: baseURL(e.port), Port: e.port, ModelID: modelID, PID: pid},
		StartedByUs: true,
	}, nil
}

// Stop terminates the builtin engine recorded in the lock, verifying its
// executable path before killing (PLAN §1.2 E3). It is a no-op when no engine
// is recorded.
func (e *Engine) Stop() error {
	lock, exists, err := readLock()
	if err != nil {
		return err
	}
	if !exists {
		return nil
	}
	path, alive := processPath(lock.PID)
	if alive && samePath(path, lock.EngineExe) {
		if err := terminate(lock.PID); err != nil {
			_ = removeLock()
			return err
		}
		waitProcessGone(lock.PID)
	}
	return removeLock()
}

// StatusInfo is a snapshot of the engine's state.
type StatusInfo struct {
	Running    bool
	PID        int
	Port       int
	ModelID    string
	ModelFile  string
	EngineExe  string
	Backend    string // "cpu" or "vulkan" (empty in locks written by older psw)
	Device     string
	StartedAt  time.Time
	LastActive time.Time
	HealthOK   bool
}

// Status reports the current engine state.
func (e *Engine) Status() (*StatusInfo, error) {
	lock, exists, err := readLock()
	if err != nil {
		return nil, err
	}
	if !exists {
		return &StatusInfo{}, nil
	}
	path, alive := processPath(lock.PID)
	return &StatusInfo{
		Running:    alive && samePath(path, lock.EngineExe),
		PID:        lock.PID,
		Port:       lock.Port,
		ModelID:    lock.ModelID,
		ModelFile:  lock.ModelFile,
		EngineExe:  lock.EngineExe,
		Backend:    lock.Backend,
		Device:     lock.Device,
		StartedAt:  lock.StartedAt,
		LastActive: lock.LastActive,
		HealthOK:   alive && healthOK(lock.Port),
	}, nil
}

// Watch is the request-refreshed idle-TTL watchdog (PLAN §1.2 E4). It polls
// the lock file once a second: when the engine has served no successful
// request for longer than ttl, it stops the engine (path-verified) and
// returns stoppedByUs=true. It also exits when the engine is no longer
// recorded or alive (stopped/killed externally). Returns ctx.Err() when the
// context is cancelled (e.g. Ctrl+C).
func (e *Engine) Watch(ctx context.Context, ttl time.Duration) (stoppedByUs bool, err error) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	lastPID := -1
	for {
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-ticker.C:
			lock, exists, rerr := readLock()
			if rerr != nil {
				continue // transient read error; retry next tick
			}
			if !exists {
				e.log.Printf("watch: engine lock gone, exiting")
				return false, nil
			}
			if lock.PID != lastPID {
				e.log.Printf("watch: watching pid=%d model=%s ttl=%s", lock.PID, lock.ModelID, ttl)
				lastPID = lock.PID
			}
			if !processAlive(lock.PID) {
				e.log.Printf("watch: engine pid=%d no longer alive, exiting", lock.PID)
				_ = removeLock()
				return false, nil
			}
			idle := time.Since(lock.LastActive)
			if idle > ttl {
				e.log.Printf("watch: idle %s > ttl %s, stopping engine", idle.Round(time.Second), ttl)
				if serr := e.Stop(); serr != nil {
					return false, serr
				}
				return true, nil
			}
		}
	}
}

// MarkActive refreshes the lock's last_active timestamp for TTL accounting.
func (e *Engine) MarkActive() error {
	lock, exists, err := readLock()
	if err != nil || !exists {
		return err
	}
	lock.LastActive = time.Now()
	return writeLock(lock)
}

func (e *Engine) buildArgs(modelPath string) []string {
	args := []string{
		"-m", modelPath,
		"--jinja",
		"-c", "8192",
		"-np", "1",
		"--port", strconv.Itoa(e.port),
		// HF-card sampling for thinking mode (Ternary-Bonsai model cards).
		// Explicit so we do not rely on engine/GGUF defaults; presence_penalty
		// has no GGUF metadata key and must be passed here. ExtraArgs come
		// last and can override any of these.
		"--temp", "1.0",
		"--top-p", "0.95",
		"--top-k", "20",
		"--min-p", "0",
		"--presence-penalty", "1.0",
		"--repeat-penalty", "1.0",
		"--repeat-last-n", "64",
	}
	if e.cfg.Threads > 0 {
		args = append(args, "-t", strconv.Itoa(e.cfg.Threads))
	}
	if e.backend == BackendVulkan {
		// Offload all layers to the selected Vulkan device. --fit (on by
		// default) only adjusts *unset* arguments, so "all" means all; on a
		// genuinely small-VRAM GPU override with builtin.extra_args
		// ("-ngl", "auto") so fit can reduce the offload gracefully.
		args = append(args, "--device", e.device, "-ngl", "all")
	}
	args = append(args, e.cfg.ExtraArgs...)
	return args
}

func (e *Engine) waitReady(port, pid int) error {
	deadline := time.Now().Add(5 * time.Minute)
	for time.Now().Before(deadline) {
		if !processAlive(pid) {
			return fmt.Errorf("engine process exited before becoming ready; see %s", e.logFilePath())
		}
		if healthOK(port) {
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return fmt.Errorf("timed out waiting for engine on port %d to become ready", port)
}

func (e *Engine) logFilePath() string {
	dir, err := config.GetConfigDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "psw-engine.log")
	}
	return filepath.Join(dir, "engine.log")
}

func (e *Engine) openLogFile() (*os.File, error) {
	if err := config.EnsureConfigDir(); err != nil {
		return nil, err
	}
	return os.OpenFile(e.logFilePath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
}

func baseURL(port int) string {
	return fmt.Sprintf("http://127.0.0.1:%d/v1", port)
}

func healthOK(port int) bool {
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/health", port))
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 300
}

func waitProcessGone(pid int) {
	for i := 0; i < 40; i++ {
		if !processAlive(pid) {
			return
		}
		time.Sleep(150 * time.Millisecond)
	}
}
