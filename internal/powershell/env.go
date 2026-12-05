package powershell

import (
	"os/exec"
	"strings"
)

// EnvironmentBlock returns a short (~15 token) environment description for the
// harness system prompt: PS version/edition + OS string. Reports the resolved
// shell (Shell(), PLAN D14) — the engine that will actually execute the command.
// Best-effort; returns a fallback if the shell cannot be launched.
func EnvironmentBlock() string {
	script := `"$($PSVersionTable.PSVersion) $($PSVersionTable.PSEdition); $([System.Environment]::OSVersion.VersionString())"`
	out, err := exec.Command(Shell(), "-NoProfile", "-Command", script).Output()
	if err != nil {
		return "PowerShell (version unknown)"
	}
	s := strings.TrimSpace(string(out))
	if s == "" {
		return "PowerShell (version unknown)"
	}
	return s
}
