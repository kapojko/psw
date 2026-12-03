package powershell

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/kapojko/psw/internal/config"
)

// MachineStateTTL is how long the per-machine knowledge cache stays fresh
// (PLAN D13): installed modules, drives and services change rarely.
const MachineStateTTL = 7 * 24 * time.Hour

// MSModule is one installed module line.
type MSModule struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// MSDrive is one filesystem drive line.
type MSDrive struct {
	Name   string `json:"name"`
	FSType string `json:"fstype"`
}

// MSService is one service line, keyed on the invariant service Name
// (never the localized DisplayName), so commands can use -Name <key>.
type MSService struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayname"`
}

// MachineState is the per-machine fact record reflected from the host
// (PLAN D13): installed modules, drives and services. It is cached in the
// config dir and rebuilt only when missing, stale or unreadable.
type MachineState struct {
	Updated  time.Time   `json:"updated"`
	Modules  []MSModule  `json:"modules"`
	Drives   []MSDrive   `json:"drives"`
	Services []MSService `json:"services"`
}

// MachineStateFile returns the path of the per-machine knowledge cache:
// <config dir>/index/machine-state.json (the index/ dir is the machine
// knowledge cache location per the Phase 5 bundle layout).
func MachineStateFile() (string, error) {
	dir, err := config.GetConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "index", "machine-state.json"), nil
}

// EnsureMachineStateFile returns the machine state from the default cache
// location, rebuilding the file when it is missing, stale or unreadable.
func EnsureMachineStateFile() (*MachineState, error) {
	path, err := MachineStateFile()
	if err != nil {
		return nil, err
	}
	return ensureMachineStateFileAt(path)
}

// ensureMachineStateFileAt is the path-parameterized core, split out so the
// TTL/rebuild logic is testable without touching the real config dir. A
// fresh file is read without spawning a shell.
func ensureMachineStateFileAt(path string) (*MachineState, error) {
	if f, err := os.Open(path); err == nil {
		var rec MachineState
		ok := json.NewDecoder(f).Decode(&rec) == nil
		f.Close()
		if ok && time.Since(rec.Updated) <= MachineStateTTL {
			return &rec, nil
		}
	}
	ms, err := ReflectMachineState()
	if err != nil {
		return nil, err
	}
	ms.Updated = time.Now()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, fmt.Errorf("create machine index dir: %w", err)
	}
	data, err := json.MarshalIndent(ms, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		return nil, fmt.Errorf("write machine state: %w", err)
	}
	return ms, nil
}

// MachineStateLines renders the machine state as plain searchable lines
// (PLAN D13: appended to the shipped baseline for search, never
// prompt-injected). excludeModules holds lower-cased module names that are
// already covered by the tier-1 corpus baseline, to keep grep hits deduped.
func MachineStateLines(ms *MachineState, excludeModules map[string]bool) []string {
	var lines []string
	seen := map[string]bool{}
	add := func(s string) {
		if !seen[s] {
			seen[s] = true
			lines = append(lines, s)
		}
	}
	for _, m := range ms.Modules {
		if m.Name == "" {
			continue
		}
		if excludeModules[strings.ToLower(strings.TrimSpace(m.Name))] {
			continue
		}
		line := "module " + m.Name
		if v := strings.TrimSpace(m.Version); v != "" {
			line += " " + v
		}
		add(line + " — installed")
	}
	for _, d := range ms.Drives {
		if d.Name == "" {
			continue
		}
		line := "drive " + d.Name
		if f := strings.TrimSpace(d.FSType); f != "" {
			line += " " + f
		}
		add(line + " — present on this machine")
	}
	for _, s := range ms.Services {
		if s.Name == "" {
			continue
		}
		line := "service " + s.Name
		if dn := strings.TrimSpace(s.DisplayName); dn != "" {
			line += " — " + dn
		}
		add(line + " (use Get-Service -Name)")
	}
	return lines
}

// ReflectMachineState reflects the machine facts in a single shell
// invocation (under the resolved shell, PLAN D14): installed modules
// (deduped by name, highest version wins), filesystem drives and services.
func ReflectMachineState() (*MachineState, error) {
	script := `$ErrorActionPreference = 'SilentlyContinue'
$mods = @{}
foreach ($m in (Get-Module -ListAvailable)) {
    $name = $m.Name
    if ($name -eq [string]::Empty) { continue }
    $cur = $mods[$name]
    if ($null -eq $cur) { $mods[$name] = $m.Version }
    elseif ($null -ne $m.Version -and ($m.Version -gt $cur)) { $mods[$name] = $m.Version }
}
$moduleLines = foreach ($k in ($mods.Keys | Sort-Object)) {
    [pscustomobject]@{ name = $k; version = "$($mods[$k])" }
}
$driveLines = @()
try {
    $driveLines = foreach ($v in (Get-Volume | Where-Object { $_.DriveLetter } | Sort-Object DriveLetter)) {
        [pscustomobject]@{ name = "$($v.DriveLetter):"; fstype = "$($v.FileSystemType)" }
    }
} catch {}
$svcLines = foreach ($s in (Get-Service | Sort-Object Name)) {
    [pscustomobject]@{ name = $s.Name; displayname = $s.DisplayName }
}
[pscustomobject]@{ modules = $moduleLines; drives = $driveLines; services = $svcLines } | ConvertTo-Json -Depth 4 -Compress
`
	out, err := exec.Command(Shell(), "-NoProfile", "-NoLogo", "-Command", script).Output()
	if err != nil {
		return nil, fmt.Errorf("reflect machine state: %w", err)
	}
	var ms MachineState
	if err := json.Unmarshal(out, &ms); err != nil {
		return nil, fmt.Errorf("parse machine state JSON: %w (raw: %s)", err, strings.TrimSpace(string(out)))
	}
	return &ms, nil
}
