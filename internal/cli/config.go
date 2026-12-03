package cli

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/kapojko/psw/internal/config"
	"github.com/kapojko/psw/internal/engine"
	"github.com/kapojko/psw/internal/llm"
)

var reader = bufio.NewReader(os.Stdin)

// RunConfig starts the interactive configuration wizard
func RunConfig() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	fmt.Println("=== psw Setup ===")
	fmt.Println()

	// Step 0: Proxy config
	if err := configureProxy(cfg); err != nil {
		return err
	}

	// Step 1: OpenRouter config
	if err := configureOpenRouter(cfg); err != nil {
		return err
	}

	// Step 2: OpenAI Compatible config
	if err := configureOpenAICompatible(cfg); err != nil {
		return err
	}

	// Step 3: StepFun config
	if err := configureStepFun(cfg); err != nil {
		return err
	}

	// Step 4: Builtin (local offline engine) config
	if err := configureBuiltin(cfg); err != nil {
		return err
	}

	// Step 5: Default model selection
	if err := configureDefaultModel(cfg); err != nil {
		return err
	}

	// Save config
	if err := cfg.Save(); err != nil {
		return fmt.Errorf("failed to save config: %w", err)
	}

	fmt.Println()
	fmt.Println("Configuration saved successfully!")
	return nil
}

func configureProxy(cfg *config.Config) error {
	fmt.Println("0. Proxy Setup (for OpenRouter API)")

	if cfg.Proxy != nil && cfg.Proxy.Enabled {
		fmt.Printf("   Current proxy: %s\n", cfg.Proxy.URL)
	} else {
		fmt.Println("   Current proxy: Not configured")
	}

	fmt.Println("   Options:")
	fmt.Println("   [1] Configure HTTP proxy")
	fmt.Println("   [2] Don't use proxy")

	choice, err := readChoice(1, 2)
	if err != nil {
		return err
	}

	switch choice {
	case 1:
		fmt.Print("   Enter proxy URL (e.g. http://proxy:8080): ")
		url, err := readLine()
		if err != nil {
			return err
		}
		url = strings.TrimSpace(url)
		if url == "" {
			// Keep existing if empty
			if cfg.Proxy == nil || !cfg.Proxy.Enabled {
				return fmt.Errorf("proxy URL cannot be empty")
			}
		} else {
			cfg.Proxy = &config.ProxyConfig{
				Enabled: true,
				URL:     url,
			}
		}
	case 2:
		cfg.Proxy = nil
	}

	fmt.Println()
	return nil
}

func configureOpenRouter(cfg *config.Config) error {
	fmt.Println("1. OpenRouter Setup")

	if cfg.Providers.OpenRouter.APIKey != "" {
		masked := maskAPIKey(cfg.Providers.OpenRouter.APIKey)
		fmt.Printf("   Current API Key: %s\n", masked)
	} else {
		fmt.Println("   Current API Key: Not configured")
	}

	fmt.Println("   Options:")
	fmt.Println("   [1] Enter/Update API Key")
	fmt.Println("   [2] Remove API Key (disable provider)")
	fmt.Println("   [3] Keep current (press ENTER)")

	choice, err := readChoiceOrKeep(1, 3, 3)
	if err != nil {
		return err
	}

	switch choice {
	case 1:
		fmt.Print("   Enter API Key: ")
		key, err := readLine()
		if err != nil {
			return err
		}
		key = strings.TrimSpace(key)
		if key == "" {
			// Keep existing if empty
			if cfg.Providers.OpenRouter.APIKey == "" {
				return fmt.Errorf("API key cannot be empty")
			}
		} else {
			cfg.Providers.OpenRouter.APIKey = key
		}
	case 2:
		cfg.Providers.OpenRouter.APIKey = ""
	case 3:
		// Keep current
	}

	fmt.Println()
	return nil
}

func configureOpenAICompatible(cfg *config.Config) error {
	fmt.Println("2. OpenAI Compatible Setup")

	if cfg.Providers.OpenAICompatible.BaseURL != "" {
		fmt.Printf("   Current endpoint: %s\n", cfg.Providers.OpenAICompatible.GetBaseURL())
	} else {
		fmt.Println("   Current endpoint: Not configured")
	}

	if cfg.Providers.OpenAICompatible.APIKey != "" {
		fmt.Printf("   Current API Key: %s\n", maskAPIKey(cfg.Providers.OpenAICompatible.APIKey))
	} else {
		fmt.Println("   Current API Key: Not configured")
	}

	fmt.Println("   Options:")
	fmt.Println("   [1] Configure endpoint")
	fmt.Println("   [2] Set API Key (optional)")
	fmt.Println("   [3] Remove API Key")
	fmt.Println("   [4] Keep current (press ENTER)")

	choice, err := readChoiceOrKeep(1, 4, 4)
	if err != nil {
		return err
	}

	switch choice {
	case 1:
		fmt.Print("   Enter endpoint (e.g. http://127.0.0.1:1234/v1): ")
		endpoint, err := readLine()
		if err != nil {
			return err
		}
		endpoint = strings.TrimSpace(endpoint)
		if endpoint == "" {
			return fmt.Errorf("endpoint cannot be empty")
		}
		cfg.Providers.OpenAICompatible.BaseURL = endpoint
	case 2:
		fmt.Print("   Enter API Key: ")
		key, err := readLine()
		if err != nil {
			return err
		}
		key = strings.TrimSpace(key)
		if key == "" {
			return fmt.Errorf("API key cannot be empty")
		}
		cfg.Providers.OpenAICompatible.APIKey = key
	case 3:
		cfg.Providers.OpenAICompatible.APIKey = ""
	case 4:
		// Keep current
	}

	fmt.Println()
	return nil
}

func configureStepFun(cfg *config.Config) error {
	fmt.Println("3. StepFun Setup")

	if cfg.Providers.StepFun.APIKey != "" {
		masked := maskAPIKey(cfg.Providers.StepFun.APIKey)
		fmt.Printf("   Current API Key: %s\n", masked)
	} else {
		fmt.Println("   Current API Key: Not configured")
	}

	fmt.Println("   Options:")
	fmt.Println("   [1] Enter/Update API Key")
	fmt.Println("   [2] Remove API Key (disable provider)")
	fmt.Println("   [3] Keep current (press ENTER)")

	choice, err := readChoiceOrKeep(1, 3, 3)
	if err != nil {
		return err
	}

	switch choice {
	case 1:
		fmt.Print("   Enter API Key: ")
		key, err := readLine()
		if err != nil {
			return err
		}
		key = strings.TrimSpace(key)
		if key == "" {
			// Keep existing if empty
			if cfg.Providers.StepFun.APIKey == "" {
				return fmt.Errorf("API key cannot be empty")
			}
		} else {
			cfg.Providers.StepFun.APIKey = key
		}
	case 2:
		cfg.Providers.StepFun.APIKey = ""
	case 3:
		// Keep current
	}

	fmt.Println()
	return nil
}

// configureBuiltin manages the builtin (local offline engine) provider
// core settings: enabled, model_dir, model. Advanced fields (port, ttl,
// kill_on_exit, threads, extra_args, engine_dir) stay hand-editable in
// config.json.
func configureBuiltin(cfg *config.Config) error {
	bc := cfg.Providers.Builtin
	fmt.Println("4. Builtin Setup (local offline engine)")
	fmt.Println()

	if bc.IsEnabled() {
		fmt.Println("   Current state:     Enabled")
		fmt.Printf("   Current model dir: %s\n", displayBuiltinModelDir(bc.ModelDir))
		fmt.Printf("   Current model:     %s\n", bc.GetModel())
	} else {
		fmt.Println("   Current state:     Disabled")
	}

	fmt.Println("   Options:")
	fmt.Println("   [1] Enable and configure")
	fmt.Println("   [2] Disable provider")
	fmt.Println("   [3] Keep current (press ENTER)")

	choice, err := readChoiceOrKeep(1, 3, 3)
	if err != nil {
		return err
	}

	switch choice {
	case 1:
		if err := configureBuiltinDetails(bc); err != nil {
			return err
		}
		bc.Enabled = true
	case 2:
		// Keep dir/model fields for convenience; only disable.
		bc.Enabled = false
	case 3:
		// Keep current
	}

	fmt.Println()
	return nil
}

// displayBuiltinModelDir renders the effective model dir for display
// (an unset model_dir falls back to the per-user default dir).
func displayBuiltinModelDir(modelDir string) string {
	if modelDir == "" {
		if d, err := engine.DefaultModelDir(); err == nil {
			return "default (" + d + ")"
		}
		return "default"
	}
	return modelDir
}

// configureBuiltinDetails prompts for model_dir and model selection.
// A missing dir / absent model files are warned about but never block
// saving (the user may configure before downloading models).
func configureBuiltinDetails(bc *config.BuiltinConfig) error {
	defaultDir, derr := engine.DefaultModelDir()
	if derr != nil {
		defaultDir = ""
	}

	fmt.Print("   Enter model dir (ENTER to keep " + displayBuiltinModelDir(bc.ModelDir) + "): ")
	line, err := readLine()
	if err != nil {
		return err
	}
	if line != "" {
		bc.ModelDir = line
	}

	// Effective dir for the filesystem scan.
	effDir := bc.ModelDir
	if effDir == "" {
		effDir = defaultDir
	}

	// Discover which supported models are present (filesystem scan only,
	// never starts the engine).
	var found []engine.SupportedModel
	for i := range engine.SupportedModels {
		m := engine.SupportedModels[i]
		if _, _, err := engine.DiscoverModel(effDir, m.ID); err == nil {
			found = append(found, m)
		}
	}

	// Build the numbered choices: auto, each present model id, explicit path.
	opts := []string{"auto (smallest model present)"}
	for _, m := range found {
		opts = append(opts, m.ID)
	}
	pathOpt := len(opts) + 1 // index of the "explicit path" option
	opts = append(opts, "Enter explicit .gguf path...")

	fmt.Println()
	if len(found) == 0 {
		fmt.Printf("   Warning: no supported models found under %s\n", effDir)
		fmt.Printf("   Expected files: %s\n", supportedModelBasenames())
		fmt.Println("   The provider is saved anyway, but the engine cannot start until a model file is present.")
	}
	fmt.Println("   Model selection:")
	for i, o := range opts {
		fmt.Printf("   [%d] %s\n", i+1, o)
	}

	// Default: keep the current selection if listed, else "auto".
	def := 1
	for i, o := range opts {
		label := o
		if label == "auto (smallest model present)" {
			label = "auto"
		} else if label == "Enter explicit .gguf path..." {
			continue
		}
		if label == bc.GetModel() {
			def = i + 1
			break
		}
	}

	choice, err := readChoiceOrKeep(1, len(opts), def)
	if err != nil {
		return err
	}

	switch {
	case choice == pathOpt:
		fmt.Print("   Enter path to .gguf file: ")
		path, err := readLine()
		if err != nil {
			return err
		}
		path = strings.TrimSpace(path)
		if path == "" {
			return fmt.Errorf("path cannot be empty")
		}
		if _, statErr := os.Stat(path); statErr != nil {
			fmt.Printf("   Warning: file not found: %s\n", path)
		}
		bc.Model = path
	case choice == 1:
		bc.Model = config.BuiltinModelAuto
	default:
		bc.Model = opts[choice-1] // a model id
	}
	fmt.Printf("   Model: %s\n", bc.Model)
	return nil
}

// supportedModelBasenames lists the GGUF basenames the engine knows about.
func supportedModelBasenames() string {
	names := make([]string, len(engine.SupportedModels))
	for i := range engine.SupportedModels {
		names[i] = engine.SupportedModels[i].Basename
	}
	return strings.Join(names, ", ")
}

func configureDefaultModel(cfg *config.Config) error {
	fmt.Println("5. Default Model Selection")
	fmt.Println("   Fetching available models...")

	ctx := context.Background()
	availableModels, err := fetchAvailableModels(ctx, cfg)
	if err != nil {
		fmt.Printf("   Warning: Failed to fetch models: %v\n", err)
		fmt.Println("   Skipping model selection.")
		return nil
	}

	if len(availableModels) == 0 {
		fmt.Println("   No models available. Please configure a provider first.")
		return nil
	}

	// Sort models by provider then ID
	sort.Slice(availableModels, func(i, j int) bool {
		if availableModels[i].Provider != availableModels[j].Provider {
			return availableModels[i].Provider < availableModels[j].Provider
		}
		return availableModels[i].ID < availableModels[j].ID
	})

	fmt.Println("   Available models:")
	for i, m := range availableModels {
		fmt.Printf("   [%d] %s: %s\n", i+1, m.Provider, m.ID)
	}
	fmt.Println("   Press ENTER to keep current selection")

	choice, err := readChoiceOrKeep(1, len(availableModels), 0)
	if err != nil {
		return err
	}

	if choice == 0 {
		// Keep current
		if cfg.DefaultModel != nil {
			fmt.Printf("   Keeping: %s\n", cfg.DefaultModel.String())
		}
	} else {
		selected := availableModels[choice-1]
		cfg.DefaultModel = &config.ModelRef{
			Provider: selected.Provider,
			ModelID:  selected.ID,
		}
		fmt.Printf("   Selected: %s\n", selected.String())
	}

	fmt.Println()
	return nil
}

func fetchAvailableModels(ctx context.Context, cfg *config.Config) ([]llm.Model, error) {
	var allModels []llm.Model

	if cfg.Providers.OpenRouter.IsEnabled() {
		client := llm.NewOpenRouterClient(cfg.Providers.OpenRouter, cfg.Proxy, false)
		models, err := client.ListModels(ctx)
		if err != nil {
			return nil, fmt.Errorf("openrouter: %w", err)
		}
		allModels = append(allModels, models...)
	}

	if cfg.Providers.OpenAICompatible.IsEnabled() {
		client := llm.NewOpenAICompatibleClient(cfg.Providers.OpenAICompatible)
		models, err := client.ListModels(ctx)
		if err != nil {
			// OpenAI Compatible provider might be offline, don't fail
			fmt.Printf("   Warning: OpenAI Compatible provider not available: %v\n", err)
		} else {
			allModels = append(allModels, models...)
		}
	}

	if cfg.Providers.StepFun.IsEnabled() {
		client := llm.NewStepFunClient(cfg.Providers.StepFun, cfg.Proxy, false)
		models, err := client.ListModels(ctx)
		if err != nil {
			// StepFun provider might be offline, don't fail
			fmt.Printf("   Warning: StepFun provider not available: %v\n", err)
		} else {
			allModels = append(allModels, models...)
		}
	}

	// Builtin provider: filesystem scan of model_dir only - never starts
	// the engine during setup.
	if bc := cfg.Providers.Builtin; bc != nil && bc.IsEnabled() {
		for i := range engine.SupportedModels {
			id := engine.SupportedModels[i].ID
			if _, _, err := engine.DiscoverModel(bc.ModelDir, id); err == nil {
				allModels = append(allModels, llm.Model{ID: id, DisplayName: id, Provider: config.ProviderBuiltin})
			}
		}
	}

	return allModels, nil
}

func maskAPIKey(key string) string {
	if len(key) <= 8 {
		return "****"
	}
	return "****" + key[len(key)-4:]
}

// readChoiceOrKeep reads a choice with default value on empty input
func readChoiceOrKeep(min, max, defaultVal int) (int, error) {
	fmt.Print("   Choice: ")
	line, err := reader.ReadString('\n')
	if err != nil {
		return 0, fmt.Errorf("failed to read input: %w", err)
	}

	line = strings.TrimSpace(line)
	// Remove BOM if present
	line = strings.TrimPrefix(line, "\uFEFF")

	// Empty input returns default
	if line == "" {
		return defaultVal, nil
	}

	choice, err := strconv.Atoi(line)
	if err != nil {
		return 0, fmt.Errorf("invalid choice: %s", line)
	}

	if choice < min || choice > max {
		return 0, fmt.Errorf("choice out of range: %d (must be %d-%d)", choice, min, max)
	}

	return choice, nil
}

func readChoice(min, max int) (int, error) {
	return readChoiceOrKeep(min, max, 0)
}

func readLine() (string, error) {
	line, err := reader.ReadString('\n')
	if err != nil {
		return "", fmt.Errorf("failed to read input: %w", err)
	}
	line = strings.TrimSpace(line)
	line = strings.TrimPrefix(line, "\uFEFF")
	return line, nil
}
