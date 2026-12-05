package powershell

import (
	"os/exec"
	"sync"
)

// Shell resolution (PLAN D14): psw expects PowerShell 7 (`pwsh`) for parsing,
// environment probing and execution. The PS7 parser accepts 5.1-style code,
// but the 5.1 parser rejects PS7-only syntax (ternary, ??, && / ||) — parsing
// under 5.1 would false-reject correct PS7 commands in the repair loop.
// If pwsh is absent, fall back to Windows PowerShell 5.1 with a one-line
// warning (degraded: PS7-only syntax may be rejected, PS7-only code may fail).
var (
	shellOnce sync.Once
	shellExe  string
	shellWarn string
)

func resolveShell() {
	shellOnce.Do(func() {
		if _, err := exec.LookPath("pwsh"); err == nil {
			shellExe = "pwsh"
			return
		}
		shellExe = "powershell"
		shellWarn = "pwsh (PowerShell 7) not found in PATH; using Windows PowerShell 5.1. " +
			"PS7-only syntax may be rejected and PS7-only commands may fail. " +
			"Install: winget install Microsoft.PowerShell"
	})
}

// Shell returns the executable used for syntax checks, AST analysis,
// environment probing and command execution ("pwsh", or "powershell" fallback).
func Shell() string {
	resolveShell()
	return shellExe
}

// ShellWarning returns a one-line warning when pwsh is unavailable
// (empty string when pwsh was found). The CLI prints it once per run.
func ShellWarning() string {
	resolveShell()
	return shellWarn
}
