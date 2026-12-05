package engine

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/kapojko/psw/internal/config"
)

const sampleListDevices = `Available devices:
  Vulkan0: AMD Radeon(TM) Graphics (16226 MiB, 15415 MiB free)
  Vulkan1: NVIDIA GeForce RTX 3050 Ti Laptop GPU (3962 MiB, 3367 MiB free)
`

func TestParseListDevices(t *testing.T) {
	devices := ParseListDevices(sampleListDevices)
	if len(devices) != 2 {
		t.Fatalf("got %d devices, want 2", len(devices))
	}
	d0, d1 := devices[0], devices[1]
	if d0.Name != "Vulkan0" || d0.Class != ClassIGPU {
		t.Errorf("device0 = %+v", d0)
	}
	if d0.TotalMiB != 16226 || d0.FreeMiB != 15415 {
		t.Errorf("device0 memory = %d/%d", d0.TotalMiB, d0.FreeMiB)
	}
	if d1.Name != "Vulkan1" || d1.Class != ClassDGPU {
		t.Errorf("device1 = %+v", d1)
	}
	// Junk lines (header, blank) are ignored without error.
	if n := len(ParseListDevices("Available devices:\n\ngarbage line")); n != 0 {
		t.Errorf("junk parsed as %d devices, want 0", n)
	}
}

func TestClassifyDevice(t *testing.T) {
	cases := map[string]DeviceClass{
		"NVIDIA GeForce RTX 3050 Ti Laptop GPU": ClassDGPU,
		"Radeon RX 7900 XTX":                    ClassDGPU,
		"Intel(R) Arc(TM) A770 Graphics":        ClassDGPU, // discrete Arc before iGPU check
		"AMD Radeon(TM) Graphics":               ClassIGPU,
		"Intel(R) UHD Graphics":                 ClassIGPU,
		"Intel(R) Iris(R) Xe Graphics":          ClassIGPU,
		"Intel(R) Arc(TM) Graphics":             ClassIGPU,
		"Some Unknown Accelerator 9000":         ClassDGPU, // unknown defaults to dGPU (open item)
	}
	for desc, want := range cases {
		if got := ClassifyDevice(desc); got != want {
			t.Errorf("ClassifyDevice(%q) = %s, want %s", desc, got, want)
		}
	}
}

func TestEstimateVRAMMiB(t *testing.T) {
	if got := EstimateVRAMMiB("ternary-bonsai-2-4b", "/nonexistent"); got != 1500 {
		t.Errorf("4b estimate = %d, want 1500 (table wins over stat)", got)
	}
	if got := EstimateVRAMMiB("some-user-model", "/nonexistent"); got != 0 {
		t.Errorf("unstatable unknown model = %d, want 0 (skip fit check)", got)
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "custom.gguf")
	// 2000 MiB file -> 2000*1.2 + 300 = 2700
	if err := os.WriteFile(p, make([]byte, 2000*1024*1024), 0600); err != nil {
		t.Skipf("cannot write 2 GiB test file: %v", err)
	}
	if got := EstimateVRAMMiB("some-user-model", p); got != 2700 {
		t.Errorf("unknown model estimate = %d, want 2700", got)
	}
}

func TestAutoSelect(t *testing.T) {
	devices := ParseListDevices(sampleListDevices)
	prio := []string{"dgpu", "igpu", "cpu"}

	// 4B (1500 MiB): dGPU has 3367 free -> dGPU.
	dev, onGPU, _ := AutoSelect(devices, 1500, prio)
	if !onGPU || dev.Name != "Vulkan1" || dev.Class != ClassDGPU {
		t.Errorf("4B pick = %v onGPU=%v", dev, onGPU)
	}

	// 9B (2400 MiB) still fits the 4 GB dGPU; a 27B-sized need (7000) does
	// not -> iGPU (15415 free).
	dev, onGPU, _ = AutoSelect(devices, 7000, prio)
	if !onGPU || dev.Name != "Vulkan0" || dev.Class != ClassIGPU {
		t.Errorf("big pick = %v onGPU=%v", dev, onGPU)
	}

	// Nothing fits any GPU -> CPU fallback (never a fit failure).
	dev, onGPU, _ = AutoSelect(devices, 100000, prio)
	if onGPU || dev.Name != "cpu" {
		t.Errorf("huge pick = %v onGPU=%v, want cpu fallback", dev, onGPU)
	}

	// Priority reorder: igpu before cpu only, no dgpu -> iGPU wins.
	dev, onGPU, _ = AutoSelect(devices, 1500, []string{"igpu", "cpu"})
	if !onGPU || dev.Name != "Vulkan0" {
		t.Errorf("igpu-first pick = %v onGPU=%v", dev, onGPU)
	}

	// dgpu+igpu disabled -> CPU is the only candidate and always fits.
	dev, onGPU, _ = AutoSelect(devices, 1500, []string{"cpu"})
	if onGPU || dev.Name != "cpu" {
		t.Errorf("cpu-only pick = %v onGPU=%v", dev, onGPU)
	}

	// neededMiB <= 0 disables the fit check: first class candidate wins.
	dev, onGPU, _ = AutoSelect(devices, 0, prio)
	if !onGPU || dev.Name != "Vulkan1" {
		t.Errorf("no-fit-check pick = %v onGPU=%v", dev, onGPU)
	}

	// No devices at all -> CPU.
	dev, onGPU, _ = AutoSelect(nil, 1500, prio)
	if onGPU || dev.Name != "cpu" {
		t.Errorf("empty list = %v onGPU=%v, want cpu", dev, onGPU)
	}
}

func TestGetDevicePriority(t *testing.T) {
	c := &config.BuiltinConfig{}
	got := c.GetDevicePriority()
	if len(got) != 3 || got[0] != "dgpu" || got[1] != "igpu" || got[2] != "cpu" {
		t.Errorf("default priority = %v", got)
	}
	c = &config.BuiltinConfig{DevicePriority: []string{"IGPU", " bogus ", "cpu"}}
	got = c.GetDevicePriority()
	if len(got) != 2 || got[0] != "igpu" || got[1] != "cpu" {
		t.Errorf("filtered priority = %v", got)
	}
	// cpu is always guaranteed as the tail.
	c = &config.BuiltinConfig{DevicePriority: []string{"dgpu"}}
	got = c.GetDevicePriority()
	if len(got) != 2 || got[1] != "cpu" {
		t.Errorf("priority without cpu = %v", got)
	}
}
