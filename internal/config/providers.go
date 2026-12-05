package config

import (
	"fmt"
	"slices"
	"strings"
)

// ProviderType represents a supported LLM provider
type ProviderType string

const (
	ProviderOpenRouter       ProviderType = "openrouter"
	ProviderOpenAICompatible ProviderType = "openai-compatible"
	ProviderStepFun          ProviderType = "stepfun"
	ProviderBuiltin          ProviderType = "builtin"
)

// ProviderConfig is the interface all provider configs must implement
type ProviderConfig interface {
	GetType() ProviderType
	IsEnabled() bool
	GetDisplayName() string
}

// OpenRouterConfig holds OpenRouter-specific configuration
type OpenRouterConfig struct {
	APIKey string `json:"api_key,omitempty"`
}

func (c *OpenRouterConfig) GetType() ProviderType {
	return ProviderOpenRouter
}

func (c *OpenRouterConfig) IsEnabled() bool {
	return c.APIKey != ""
}

func (c *OpenRouterConfig) GetDisplayName() string {
	return "OpenRouter"
}

// OpenAICompatibleConfig holds configuration for an OpenAI-compatible provider
type OpenAICompatibleConfig struct {
	APIKey  string `json:"api_key,omitempty"`
	BaseURL string `json:"base_url"`
}

func (c *OpenAICompatibleConfig) GetType() ProviderType {
	return ProviderOpenAICompatible
}

func (c *OpenAICompatibleConfig) IsEnabled() bool {
	return c.BaseURL != ""
}

func (c *OpenAICompatibleConfig) GetDisplayName() string {
	return "OpenAI Compatible"
}

// GetBaseURL returns the endpoint, defaulting to localhost if not set
func (c *OpenAICompatibleConfig) GetBaseURL() string {
	if c.BaseURL == "" {
		return "http://localhost:1234/v1"
	}
	return c.BaseURL
}

// StepFunConfig holds StepFun-specific configuration (API key only)
type StepFunConfig struct {
	APIKey string `json:"api_key,omitempty"`
}

// BuiltinConfig holds configuration for the builtin (in-repo, offline) local
// engine provider: the pinned llama.cpp CPU build vendored at
// engine/win-x64-cpu/ (Git LFS) serving an external GGUF model from ModelDir.
type BuiltinConfig struct {
	Enabled bool `json:"enabled"`
	// ModelDir is scanned (recursively) for supported model files, e.g. D:/Models.
	ModelDir string `json:"model_dir,omitempty"`
	// Model selects which model to run: "auto", a supported model id
	// (e.g. "ternary-bonsai-2-4b"), or an explicit path to a .gguf file.
	Model string `json:"model,omitempty"`
	// Port the engine binds to (default 8137).
	Port int `json:"port,omitempty"`
	// TTLSeconds is the idle time before the TTL watchdog (if any) unloads
	// the engine (default 1800).
	TTLSeconds int `json:"ttl_seconds,omitempty"`
	// KillOnExit selects the engine lifecycle: true = clean-exit (psw kills
	// the engine it started when psw exits); false = resident-warm (the
	// engine survives across psw invocations, stopped via 'psw engine stop'
	// or the TTL watchdog). Unset = clean-exit (the default: the measured
	// cold start is only ~2-4 s, REPORT §13, so parking RAM between sessions
	// buys little).
	KillOnExit *bool `json:"kill_on_exit,omitempty"`
	// Threads is the CPU thread count passed as -t. 0 = let the engine decide.
	Threads int `json:"threads,omitempty"`
	// ExtraArgs are appended verbatim to the llama-server command line.
	ExtraArgs []string `json:"extra_args,omitempty"`
	// EngineDir overrides the CPU engine binary directory. Default is
	// <psw.exe dir>/engine/win-x64-cpu.
	EngineDir string `json:"engine_dir,omitempty"`
	// EngineDirVK overrides the Vulkan engine binary directory. Default is
	// <psw.exe dir>/engine/win-x64-vk.
	EngineDirVK string `json:"engine_dir_vulkan,omitempty"`
	// Device selects the inference backend for this run only. It is set
	// from the -d/--device CLI flag and is never persisted (json:"-").
	// Empty or "auto" triggers automatic device selection; "cpu" launches
	// the CPU engine; any other device name launches the Vulkan engine
	// with --device <name> -ngl all.
	Device string `json:"-"`
	// DevicePriority is the class order used by automatic device
	// selection (default dgpu > igpu > cpu). Remove an entry to disable
	// that class; "cpu" is always the last-resort fallback. Only valid
	// entries: "dgpu", "igpu", "cpu".
	DevicePriority []string `json:"device_priority,omitempty"`
}

const (
	DefaultBuiltinPort = 8137
	DefaultBuiltinTTL  = 1800
	BuiltinModelAuto   = "auto"
)

func (c *BuiltinConfig) GetType() ProviderType {
	return ProviderBuiltin
}

func (c *BuiltinConfig) IsEnabled() bool {
	return c.Enabled
}

func (c *BuiltinConfig) GetDisplayName() string {
	return "Builtin"
}

// GetPort returns the configured port, or the default when unset.
func (c *BuiltinConfig) GetPort() int {
	if c.Port <= 0 {
		return DefaultBuiltinPort
	}
	return c.Port
}

// GetKillOnExit returns the lifecycle selection; an unset value means
// clean-exit (true).
func (c *BuiltinConfig) GetKillOnExit() bool {
	return c.KillOnExit == nil || *c.KillOnExit
}

// GetTTLSeconds returns the configured TTL, or the default when unset.
func (c *BuiltinConfig) GetTTLSeconds() int {
	if c.TTLSeconds <= 0 {
		return DefaultBuiltinTTL
	}
	return c.TTLSeconds
}

// GetModel returns the configured model selection, defaulting to "auto".
func (c *BuiltinConfig) GetModel() string {
	if c.Model == "" {
		return BuiltinModelAuto
	}
	return c.Model
}

// defaultDevicePriority is the auto-selection class order: discrete GPU
// first (it won the Vulkan micro benchmark outright), then iGPU (prefill-
// positive but decode-mixed on APUs), then CPU. Users reorder or disable
// classes via builtin.device_priority.
var defaultDevicePriority = []string{"dgpu", "igpu", "cpu"}

// GetDevicePriority returns the configured auto-selection priority, or the
// default when unset. Invalid entries are dropped; an empty/invalid list
// falls back to the default plus a guaranteed "cpu" tail.
func (c *BuiltinConfig) GetDevicePriority() []string {
	valid := map[string]bool{"dgpu": true, "igpu": true, "cpu": true}
	var out []string
	for _, p := range c.DevicePriority {
		p = strings.ToLower(strings.TrimSpace(p))
		if valid[p] && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		out = append(out, defaultDevicePriority...)
	}
	if !slices.Contains(out, "cpu") {
		out = append(out, "cpu")
	}
	return out
}

func (c *StepFunConfig) GetType() ProviderType {
	return ProviderStepFun
}

func (c *StepFunConfig) IsEnabled() bool {
	return c.APIKey != ""
}

func (c *StepFunConfig) GetDisplayName() string {
	return "StepFun"
}

// GetBaseURL returns the hardcoded StepFun StepPlan API endpoint.
// Note: the generic OpenAI-compatible endpoint (https://api.stepfun.ai/v1) is also
// available, but this code targets the StepPlan API for chat completions.
func (c *StepFunConfig) GetBaseURL() string {
	return "https://api.stepfun.ai/step_plan/v1"
}

// ModelRef represents a reference to a specific model on a specific provider
type ModelRef struct {
	Provider ProviderType `json:"provider"`
	ModelID  string       `json:"model_id"`
}

// String returns a human-readable representation of the model reference
func (m ModelRef) String() string {
	return fmt.Sprintf("%s/%s", m.Provider, m.ModelID)
}

// ParseModelRef parses a "provider/model" string into a ModelRef
func ParseModelRef(s string) (ModelRef, error) {
	for i, c := range s {
		if c == '/' {
			provider := ProviderType(s[:i])
			if provider != ProviderOpenRouter && provider != ProviderOpenAICompatible && provider != ProviderStepFun && provider != ProviderBuiltin {
				return ModelRef{}, fmt.Errorf("unknown provider: %s", provider)
			}
			return ModelRef{
				Provider: provider,
				ModelID:  s[i+1:],
			}, nil
		}
	}
	return ModelRef{}, fmt.Errorf("invalid model format (expected provider/model): %s", s)
}

// ProvidersConfig holds configuration for all providers
type ProvidersConfig struct {
	OpenRouter       *OpenRouterConfig       `json:"openrouter,omitempty"`
	OpenAICompatible *OpenAICompatibleConfig `json:"openai-compatible,omitempty"`
	StepFun          *StepFunConfig          `json:"stepfun,omitempty"`
	Builtin          *BuiltinConfig          `json:"builtin,omitempty"`
}

// GetProviders returns all provider configs
func (p *ProvidersConfig) GetProviders() []ProviderConfig {
	var providers []ProviderConfig
	if p.OpenRouter != nil {
		providers = append(providers, p.OpenRouter)
	}
	if p.OpenAICompatible != nil {
		providers = append(providers, p.OpenAICompatible)
	}
	if p.StepFun != nil {
		providers = append(providers, p.StepFun)
	}
	if p.Builtin != nil {
		providers = append(providers, p.Builtin)
	}
	return providers
}

// GetProvider returns a specific provider config by type
func (p *ProvidersConfig) GetProvider(providerType ProviderType) ProviderConfig {
	switch providerType {
	case ProviderOpenRouter:
		return p.OpenRouter
	case ProviderOpenAICompatible:
		return p.OpenAICompatible
	case ProviderStepFun:
		return p.StepFun
	case ProviderBuiltin:
		return p.Builtin
	default:
		return nil
	}
}
