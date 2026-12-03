package engine

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// SupportedModel describes a model the builtin engine knows how to run. The
// dev set is the two PrismML Ternary-Bonsai PTQ1_0 CPU models (PLAN §1.2 E5);
// bundle-stage model packaging is a Phase 5 concern.
type SupportedModel struct {
	ID       string // model id / HF card name, e.g. "ternary-bonsai-2-4b"
	Basename string // GGUF file basename to look for under ModelDir
	Order    int    // lower = preferred for "auto" (smallest/fastest first)
}

// SupportedModels is the set of models the builtin provider resolves from an
// external model dir.
var SupportedModels = []SupportedModel{
	{ID: "ternary-bonsai-2-4b", Basename: "Ternary-Bonsai-2-4B-PTQ1_0.gguf", Order: 1},
	{ID: "ternary-bonsai-2-9b", Basename: "Ternary-Bonsai-2-9B-PTQ1_0.gguf", Order: 2},
}

// FindEngineExe returns the absolute path to llama-server.exe under dir and
// verifies the provenance manifest is present.
func FindEngineExe(dir string) (string, error) {
	exe := filepath.Join(dir, "llama-server.exe")
	if _, err := os.Stat(exe); err != nil {
		return "", fmt.Errorf("engine binary not found at %s (run 'git lfs pull'?)", exe)
	}
	if _, err := os.Stat(filepath.Join(dir, "manifest.json")); err != nil {
		return "", fmt.Errorf("engine manifest.json not found in %s", dir)
	}
	if abs, err := filepath.Abs(exe); err == nil {
		return abs, nil
	}
	return exe, nil
}

// DefaultModelDir returns the per-user models directory used when
// builtin.model_dir is unset: %LOCALAPPDATA%\psw\models on Windows (the
// build_install.ps1 -Copy target), <user config dir>/psw/models elsewhere.
func DefaultModelDir() (string, error) {
	if d := os.Getenv("LOCALAPPDATA"); d != "" {
		return filepath.Join(d, "psw", "models"), nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config dir: %w", err)
	}
	return filepath.Join(base, "psw", "models"), nil
}

// DiscoverModel resolves a model selection to (modelID, gguf path).
// modelSel may be "auto", a supported model id, or an explicit .gguf path.
// An empty modelDir falls back to DefaultModelDir() (the install's own
// app-data models dir).
func DiscoverModel(modelDir, modelSel string) (modelID, path string, err error) {
	if modelDir == "" {
		modelDir, err = DefaultModelDir()
		if err != nil {
			return "", "", err
		}
	}

	// Explicit path to a file.
	if strings.HasSuffix(strings.ToLower(modelSel), ".gguf") {
		if _, statErr := os.Stat(modelSel); statErr == nil {
			return modelSel, modelSel, nil
		}
		return "", "", fmt.Errorf("model file not found: %s", modelSel)
	}

	// A specific supported model id.
	if modelSel != "" && modelSel != "auto" {
		for i := range SupportedModels {
			if SupportedModels[i].ID == modelSel {
				p, err := findGGUF(modelDir, SupportedModels[i].Basename)
				if err != nil {
					return "", "", err
				}
				return modelSel, p, nil
			}
		}
		return "", "", fmt.Errorf("unknown model id %q (supported: %s)", modelSel, supportedIDs())
	}

	// "auto": pick the lowest-Order supported model whose file is present.
	sorted := append([]SupportedModel{}, SupportedModels...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Order < sorted[j].Order })
	for _, m := range sorted {
		if p, err := findGGUF(modelDir, m.Basename); err == nil {
			return m.ID, p, nil
		}
	}
	return "", "", fmt.Errorf("no supported model found under %s (looked for: %s)", modelDir, supportedBasenames())
}

func findGGUF(modelDir, basename string) (string, error) {
	var found string
	err := filepath.WalkDir(modelDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // skip unreadable entries
		}
		if d.IsDir() {
			return nil
		}
		if strings.EqualFold(d.Name(), basename) {
			found = path
			return filepath.SkipAll
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if found == "" {
		return "", fmt.Errorf("model file %s not found under %s", basename, modelDir)
	}
	return found, nil
}

func supportedIDs() string {
	ids := make([]string, len(SupportedModels))
	for i, m := range SupportedModels {
		ids[i] = m.ID
	}
	return strings.Join(ids, ", ")
}

func supportedBasenames() string {
	bs := make([]string, len(SupportedModels))
	for i, m := range SupportedModels {
		bs[i] = m.Basename
	}
	return strings.Join(bs, ", ")
}
