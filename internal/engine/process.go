package engine

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// The helpers below are Windows-oriented (tasklist / taskkill / PowerShell).
// The project targets Windows/PowerShell 7 only (PLAN decision D11), so no
// Unix fallbacks are provided.

// processAlive reports whether a process with the given PID is running.
// Uses tasklist, which is much cheaper than spawning PowerShell.
func processAlive(pid int) bool {
	out, err := exec.Command("tasklist", "/FI", fmt.Sprintf("PID eq %d", pid), "/NH").Output()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), strconv.Itoa(pid))
}

// processPath returns the executable path of a running process and whether it
// is alive. Implemented via PowerShell Get-Process (psw already depends on the
// Windows PowerShell runtime).
func processPath(pid int) (path string, alive bool) {
	script := fmt.Sprintf("(Get-Process -Id %d -ErrorAction SilentlyContinue).Path", pid)
	out, err := exec.Command("powershell", "-NoProfile", "-NoLogo", "-Command", script).Output()
	if err != nil {
		return "", false
	}
	p := strings.TrimSpace(string(out))
	return p, p != ""
}

// terminate forcibly kills a process and, with /T, its child processes.
func terminate(pid int) error {
	_, err := exec.Command("taskkill", "/F", "/T", "/PID", strconv.Itoa(pid)).CombinedOutput()
	return err
}

// samePath compares two Windows paths case-insensitively.
func samePath(a, b string) bool {
	a = filepath.Clean(a)
	b = filepath.Clean(b)
	return strings.EqualFold(a, b)
}
