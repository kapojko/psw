package powershell

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sampleState() *MachineState {
	return &MachineState{
		Modules: []MSModule{
			{Name: "Pester", Version: "3.4.0"},
			{Name: "Microsoft.PowerShell.Management", Version: "7.0.0.0"},
			{Name: "NoVersion", Version: ""},
		},
		Drives: []MSDrive{
			{Name: "C:", FSType: "NTFS"},
			{Name: "D:", FSType: ""},
		},
		Services: []MSService{
			{Name: "Spooler", DisplayName: "Print Spooler"},
			{Name: "wuauserv", DisplayName: ""},
		},
	}
}

func TestMachineStateLinesFormat(t *testing.T) {
	lines := MachineStateLines(sampleState(), map[string]bool{})
	got := strings.Join(lines, "\n")

	for _, want := range []string{
		"module Pester 3.4.0 — installed",
		"module NoVersion — installed",
		"module Microsoft.PowerShell.Management 7.0.0.0 — installed",
		"drive C: NTFS — present on this machine",
		"drive D: — present on this machine",
		"service Spooler — Print Spooler (use Get-Service -Name)",
		"service wuauserv (use Get-Service -Name)",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing line %q in:\n%s", want, got)
		}
	}
}

func TestMachineStateLinesExcludesTier1Modules(t *testing.T) {
	lines := MachineStateLines(sampleState(), map[string]bool{
		"microsoft.powershell.management": true,
	})
	for _, l := range lines {
		if strings.Contains(l, "Microsoft.PowerShell.Management") {
			t.Errorf("tier-1 module should be excluded, got line: %q", l)
		}
	}
	if !strings.Contains(strings.Join(lines, "\n"), "module Pester 3.4.0 — installed") {
		t.Error("expected Pester line to survive the exclusion")
	}
}

func writeStateAt(t *testing.T, path string, updated time.Time) {
	t.Helper()
	ms := sampleState()
	ms.Updated = updated
	data, _ := json.Marshal(ms)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

// TestEnsureMachineStateFile_Fresh verifies that a fresh cache file is read
// back WITHOUT reflection (no shell spawn in a unit test).
func TestEnsureMachineStateFile_Fresh(t *testing.T) {
	path := filepath.Join(t.TempDir(), "index", "machine-state.json")
	writeStateAt(t, path, time.Now())

	ms, err := ensureMachineStateFileAt(path)
	if err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if len(ms.Modules) != 3 || len(ms.Services) != 2 || len(ms.Drives) != 2 {
		t.Fatalf("unexpected state shape: %+v", ms)
	}
}

// TestEnsureMachineStateFile_Missing verifies the rebuild path: a missing
// file triggers reflection. This test needs a live shell, so it is skipped
// when neither pwsh nor powershell is available.
func TestEnsureMachineStateFile_Missing(t *testing.T) {
	if _, err := exec.LookPath("pwsh"); err != nil {
		if _, err := exec.LookPath("powershell"); err != nil {
			t.Skip("no PowerShell available")
		}
	}
	path := filepath.Join(t.TempDir(), "index", "machine-state.json")
	ms, err := ensureMachineStateFileAt(path)
	if err != nil {
		t.Fatalf("ensure (rebuild): %v", err)
	}
	if ms.Updated.IsZero() {
		t.Error("expected Updated to be set after rebuild")
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("cache file was not written: %v", err)
	}
}
