package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/kapojko/psw/internal/config"
)

// Lock is the state record for the builtin engine. It lives in the psw config
// dir and is how psw recognizes "its own" engine across invocations (PLAN
// §1.2 E3): before any stop, the recorded PID's executable path is verified
// against EngineExe, so a foreign llama-server is never touched.
type Lock struct {
	PID       int    `json:"pid"`
	Port      int    `json:"port"`
	ModelID   string `json:"model_id"`
	ModelFile string `json:"model_file"`
	EngineExe string `json:"engine_exe"`
	// Backend/Device record which engine build the lock belongs to
	// ("cpu"/"vulkan" + the device selection). Empty in locks written by
	// older psw versions.
	Backend    string    `json:"backend,omitempty"`
	Device     string    `json:"device,omitempty"`
	StartedAt  time.Time `json:"started_at"`
	LastActive time.Time `json:"last_active"`
}

// lockPath returns the path of the engine lock file.
func lockPath() (string, error) {
	dir, err := config.GetConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "engine.lock.json"), nil
}

func readLock() (*Lock, bool, error) {
	p, err := lockPath()
	if err != nil {
		return nil, false, err
	}
	data, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		return nil, false, err
	}
	var l Lock
	if err := json.Unmarshal(data, &l); err != nil {
		return nil, false, err
	}
	return &l, true, nil
}

func writeLock(l *Lock) error {
	if err := config.EnsureConfigDir(); err != nil {
		return err
	}
	p, err := lockPath()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, data, 0600)
}

func removeLock() error {
	p, err := lockPath()
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
