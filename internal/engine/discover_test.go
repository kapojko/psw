package engine

import (
	"os"
	"path/filepath"
	"testing"
)

// With builtin.model_dir unset, DiscoverModel must fall back to the
// per-user app-data models dir (%LOCALAPPDATA%\psw\models on Windows)
// instead of erroring out.
func TestDiscoverModelEmptyDirFallsBackToDefaultModelDir(t *testing.T) {
	localAppData := t.TempDir()
	t.Setenv("LOCALAPPDATA", localAppData)

	gguf := filepath.Join(localAppData, "psw", "models", "Ternary-Bonsai-2-4B-PTQ1_0.gguf")
	if err := os.MkdirAll(filepath.Dir(gguf), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gguf, []byte("fake gguf"), 0o644); err != nil {
		t.Fatal(err)
	}

	id, path, err := DiscoverModel("", "auto")
	if err != nil {
		t.Fatalf("DiscoverModel: %v", err)
	}
	if id != "ternary-bonsai-2-4b" {
		t.Fatalf("model id = %q, want %q", id, "ternary-bonsai-2-4b")
	}
	if filepath.Clean(path) != filepath.Clean(gguf) {
		t.Fatalf("path = %q, want %q", path, gguf)
	}
}

func TestDiscoverModelFallbackDirWithoutModelsErrors(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	if _, _, err := DiscoverModel("", "auto"); err == nil {
		t.Fatal("expected an error when the default model dir has no models")
	}
}

func TestDefaultModelDirUsesLocalAppData(t *testing.T) {
	localAppData := t.TempDir()
	t.Setenv("LOCALAPPDATA", localAppData)

	got, err := DefaultModelDir()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(localAppData, "psw", "models")
	if filepath.Clean(got) != filepath.Clean(want) {
		t.Fatalf("DefaultModelDir() = %q, want %q", got, want)
	}
}
