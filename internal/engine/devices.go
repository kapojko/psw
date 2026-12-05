package engine

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/kapojko/psw/internal/config"
)

// DeviceClass is the coarse hardware class used by auto device selection.
type DeviceClass string

const (
	ClassDGPU = DeviceClass("dgpu") // discrete GPU (real VRAM)
	ClassIGPU = DeviceClass("igpu") // integrated GPU (unified/shared memory)
	ClassCPU  = DeviceClass("cpu")  // the CPU engine build
)

// VulkanDevice is one offload device reported by the Vulkan engine build.
// FreeMiB comes from the same --list-devices probe as the name, so it is as
// fresh as the probe itself (no separate memory API, no caching).
type VulkanDevice struct {
	Name     string      // "Vulkan0", "Vulkan1", ... (the --device argument)
	Desc     string      // human-readable device description
	TotalMiB int         // total device memory (VRAM, or the shared pool on UMA)
	FreeMiB  int         // free memory at probe time
	Class    DeviceClass // dgpu / igpu (see ClassifyDevice)
}

// deviceLineRe parses one line of `llama-server --list-devices` output, e.g.
//
//	Vulkan1: NVIDIA GeForce RTX 3050 Ti Laptop GPU (3962 MiB, 3367 MiB free)
var deviceLineRe = regexp.MustCompile(`^\s*(\S+):\s*(.+?)\s*\((\d+)\s*MiB,\s*(\d+)\s*MiB free\)\s*$`)

// ParseListDevices parses the raw `--list-devices` output into devices and
// classifies each one.
func ParseListDevices(raw string) []VulkanDevice {
	var out []VulkanDevice
	for _, line := range strings.Split(raw, "\n") {
		m := deviceLineRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		total, _ := strconv.Atoi(m[3])
		free, _ := strconv.Atoi(m[4])
		out = append(out, VulkanDevice{
			Name:     m[1],
			Desc:     strings.TrimSpace(m[2]),
			TotalMiB: total,
			FreeMiB:  free,
			Class:    ClassifyDevice(m[2]),
		})
	}
	return out
}

// Classification rules (open item: refine as more machines are surveyed).
// Discrete-GPU patterns are checked first; everything not matching an iGPU
// pattern is treated as a dGPU (conservative: prefer it in the priority list).
var (
	dgpuPatterns = []string{
		"RTX", "GTX", "Radeon RX", "Titan", "Quadro", "FirePro",
		"Arc A", "Arc B", // Intel discrete Arc (A-series / Battlemage)
	}
	igpuPatterns = []string{
		"Radeon(TM) Graphics", // AMD APU iGPUs (e.g. Radeon 660M/680M/780M)
		"Vega", "UHD Graphics", "HD Graphics", "Iris",
		"Arc(TM) Graphics", // Intel integrated Arc
	}
)

// ClassifyDevice maps a Vulkan device description to dgpu/igpu. Unknown
// devices default to dGPU (documented open item — unknown hardware is
// assumed fast until statistics say otherwise).
func ClassifyDevice(desc string) DeviceClass {
	for _, p := range dgpuPatterns {
		if strings.Contains(desc, p) {
			return ClassDGPU
		}
	}
	for _, p := range igpuPatterns {
		if strings.Contains(desc, p) {
			return ClassIGPU
		}
	}
	return ClassDGPU
}

// knownModelVRAMMiB holds empirically measured peak VRAM under psw-style
// workloads (llama-server -ngl all on a Vulkan dGPU, ~8k-token context +
// generation; r6600h, RTX 3050 Ti 4 GB, 2026-12-05 — bench-vram.ps1). These
// are conservative worst cases: psw's real prompts are far below 8k tokens.
// Models not listed here fall back to EstimateVRAMMiB's file-size formula.
var knownModelVRAMMiB = map[string]int{
	"ternary-bonsai-2-4b": 1500, // measured peak 1451 MiB
	"ternary-bonsai-2-9b": 2400, // measured peak 2323 MiB
}

// EstimateVRAMMiB estimates the device memory a model needs when fully
// offloaded (-ngl all) at psw's -c 8192 context. Known models use the
// measured table; any other model (including user overrides given as an
// explicit .gguf path) falls back to fileSize x 1.2 + 300 MiB, which covers
// the measured 4B/9B peaks with margin. Returns 0 when the size cannot be
// determined (unlisted model without a statable file); callers should then
// skip the fit check rather than block GPU use.
func EstimateVRAMMiB(modelID, ggufPath string) int {
	if v, ok := knownModelVRAMMiB[modelID]; ok {
		return v
	}
	st, err := os.Stat(ggufPath)
	if err != nil || st.Size() == 0 {
		return 0
	}
	miB := float64(st.Size()) / (1024 * 1024)
	return int(miB*1.2) + 300
}

// AutoSelect picks a device for auto mode. It walks the priority list
// (default dgpu -> igpu -> cpu) and returns the first class whose best
// candidate (largest free memory) has enough free memory for the model.
// The CPU class always succeeds (RAM sufficiency is the user's concern, not
// the app's). neededMiB <= 0 disables the fit check.
func AutoSelect(devices []VulkanDevice, neededMiB int, priority []string) (VulkanDevice, bool, string) {
	for _, cls := range priority {
		switch DeviceClass(cls) {
		case ClassDGPU, ClassIGPU:
			var best *VulkanDevice
			for i := range devices {
				if devices[i].Class != DeviceClass(cls) {
					continue
				}
				if best == nil || devices[i].FreeMiB > best.FreeMiB {
					best = &devices[i]
				}
			}
			if best == nil {
				continue
			}
			if neededMiB > 0 && best.FreeMiB < neededMiB {
				continue // not enough free memory: try the next class
			}
			return *best, true, fmt.Sprintf("%s has %d MiB free (model needs ~%d MiB)", cls, best.FreeMiB, neededMiB)
		case ClassCPU:
			var cpu VulkanDevice
			cpu.Name = "cpu"
			cpu.Class = ClassCPU
			if neededMiB > 0 {
				return cpu, false, fmt.Sprintf("no GPU class had enough free memory (model needs ~%d MiB)", neededMiB)
			}
			return cpu, false, "cpu fallback (no GPU candidates)"
		}
	}
	var cpu VulkanDevice
	cpu.Name = "cpu"
	cpu.Class = ClassCPU
	return cpu, false, "priority list exhausted; cpu fallback"
}

// AutoSelectDevice resolves the auto device selection end to end: probe the
// Vulkan engine's devices, estimate the model's memory need, apply the
// priority policy. On a probe failure (e.g. no Vulkan build installed) it
// falls back to the CPU engine with the error as the reason.
func AutoSelectDevice(cfg *config.BuiltinConfig, modelID, ggufPath string) (device string, backend string, reason string, err error) {
	devices, perr := ProbeDevices(cfg)
	if perr != nil {
		return "cpu", BackendCPU, perr.Error(), nil
	}
	if len(devices) == 0 {
		return "cpu", BackendCPU, "Vulkan engine reported no devices", nil
	}
	needed := EstimateVRAMMiB(modelID, ggufPath)
	picked, onGPU, reason := AutoSelect(devices, needed, cfg.GetDevicePriority())
	if !onGPU {
		return "cpu", BackendCPU, reason, nil
	}
	return picked.Name, BackendVulkan, reason, nil
}

// ProbeDevices runs the Vulkan engine's --list-devices and parses its output.
// There is deliberately no cache: devices and free memory come from the same
// probe (~220 ms measured), so a cache could only be stale, never fresher.
func ProbeDevices(cfg *config.BuiltinConfig) ([]VulkanDevice, error) {
	raw, err := listDevicesRaw(cfg)
	if err != nil {
		return nil, err
	}
	return ParseListDevices(raw), nil
}

// SortedDeviceNames returns device names sorted naturally (Vulkan0 < Vulkan10).
func SortedDeviceNames(devices []VulkanDevice) []string {
	names := make([]string, 0, len(devices))
	for _, d := range devices {
		names = append(names, d.Name)
	}
	sort.Strings(names)
	return names
}
