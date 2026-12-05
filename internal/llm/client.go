package llm

import (
	"context"
	"fmt"

	"github.com/kapojko/psw/internal/config"
)

// Message represents a chat message
type Message struct {
	Role    string // "system", "user", "assistant", "tool"
	Content string
	// Reasoning is the assistant's thinking text (llama-server
	// "reasoning_content"). The harness echoes it back on assistant messages
	// so the builtin engine's chat template re-renders the original think
	// block: the model keeps seeing its own reasoning and the rendered
	// prompt stays token-identical to the previous generation, preserving
	// the KV-cache prefix (no re-prefill). Ignored by other providers.
	Reasoning string
	// Tool-calling fields (harness mode). Ignored by providers that do not
	// implement ToolCallingClient.
	ToolCalls  []ToolCall // assistant message that requested tools
	ToolCallID string     // role="tool" result message: id of the call it answers
}

// Model represents an available model
type Model struct {
	ID          string
	DisplayName string
	Provider    config.ProviderType
}

// String returns a human-readable model identifier
func (m Model) String() string {
	return fmt.Sprintf("%s/%s", m.Provider, m.ID)
}

// Client is the interface all LLM providers must implement
type Client interface {
	// ChatCompletion sends messages and returns the completion
	ChatCompletion(ctx context.Context, model string, messages []Message) (string, error)

	// ListModels returns available models from this provider
	ListModels(ctx context.Context) ([]Model, error)
}

// NewClient creates an LLM client for the given provider config
func NewClient(providerConfig config.ProviderConfig, proxyConfig *config.ProxyConfig, verbose bool) (Client, error) {
	switch cfg := providerConfig.(type) {
	case *config.OpenRouterConfig:
		return NewOpenRouterClient(cfg, proxyConfig, verbose), nil
	case *config.OpenAICompatibleConfig:
		return NewOpenAICompatibleClient(cfg), nil
	case *config.StepFunConfig:
		return NewStepFunClient(cfg, proxyConfig, verbose), nil
	case *config.BuiltinConfig:
		return NewBuiltinClient(cfg, verbose)
	default:
		return nil, fmt.Errorf("unsupported provider type: %T", providerConfig)
	}
}
