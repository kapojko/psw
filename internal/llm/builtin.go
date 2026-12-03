package llm

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"

	openai "github.com/sashabaranov/go-openai"

	"github.com/kapojko/psw/internal/config"
	"github.com/kapojko/psw/internal/engine"
)

// BuiltinClient implements the Client interface against the builtin (in-repo,
// offline) llama.cpp engine. It ensures the engine is running the requested
// model before each request (starting it if needed) and refreshes the engine's
// idle timestamp after a successful response.
type BuiltinClient struct {
	cfg         *config.BuiltinConfig
	engine      *engine.Engine
	client      *openai.Client
	verbose     bool
	startedByUs bool
}

// NewBuiltinClient creates a client for the builtin local engine.
func NewBuiltinClient(cfg *config.BuiltinConfig, verbose bool) (*BuiltinClient, error) {
	eng, err := engine.New(cfg, verbose)
	if err != nil {
		return nil, err
	}
	port := cfg.GetPort()
	cc := openai.DefaultConfig("builtin")
	cc.BaseURL = fmt.Sprintf("http://127.0.0.1:%d/v1", port)
	cc.HTTPClient = &http.Client{Timeout: 15 * time.Minute}
	return &BuiltinClient{cfg: cfg, engine: eng, client: openai.NewClientWithConfig(cc), verbose: verbose}, nil
}

// ChatCompletion implements Client.ChatCompletion. The model argument is a
// builtin model selection ("auto", a supported id, or a .gguf path).
func (c *BuiltinClient) ChatCompletion(ctx context.Context, model string, messages []Message) (string, error) {
	res, err := c.engine.Ensure(ctx, model)
	if err != nil {
		return "", fmt.Errorf("ensure builtin engine: %w", err)
	}
	c.startedByUs = c.startedByUs || res.StartedByUs

	msgs := make([]openai.ChatCompletionMessage, len(messages))
	for i, m := range messages {
		msgs[i] = openai.ChatCompletionMessage{Role: m.Role, Content: m.Content}
	}
	resp, err := c.client.CreateChatCompletion(ctx, openai.ChatCompletionRequest{
		Model:    res.Endpoint.ModelID,
		Messages: msgs,
	})
	if err != nil {
		return "", fmt.Errorf("builtin engine request: %w", err)
	}
	if len(resp.Choices) == 0 {
		return "", fmt.Errorf("no response from builtin engine")
	}
	if err := c.engine.MarkActive(); err != nil && c.verbose {
		log.Printf("[DEBUG] refresh last_active: %v", err)
	}
	return resp.Choices[0].Message.Content, nil
}

// ChatCompletionWithTools implements llm.ToolCallingClient for the builtin
// engine. It sends the conversation plus available tools and returns any
// requested tool calls, so the harness can drive a native tool loop.
func (c *BuiltinClient) ChatCompletionWithTools(ctx context.Context, model string, messages []Message, toolSpecs []ToolSpec) (*ToolResponse, error) {
	res, err := c.engine.Ensure(ctx, model)
	if err != nil {
		return nil, fmt.Errorf("ensure builtin engine: %w", err)
	}
	c.startedByUs = c.startedByUs || res.StartedByUs

	req := openai.ChatCompletionRequest{
		Model:    res.Endpoint.ModelID,
		Messages: toOpenAIMessages(messages),
	}
	if len(toolSpecs) > 0 {
		req.Tools = toOpenAITools(toolSpecs)
	}
	resp, err := c.client.CreateChatCompletion(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("builtin engine tool request: %w", err)
	}
	if len(resp.Choices) == 0 {
		return nil, fmt.Errorf("no response from builtin engine")
	}
	msg := resp.Choices[0].Message
	tr := &ToolResponse{Content: msg.Content}
	for _, tc := range msg.ToolCalls {
		tr.ToolCalls = append(tr.ToolCalls, ToolCall{ID: tc.ID, Name: tc.Function.Name, Arguments: tc.Function.Arguments})
	}
	if err := c.engine.MarkActive(); err != nil && c.verbose {
		log.Printf("[DEBUG] refresh last_active: %v", err)
	}
	return tr, nil
}

func toOpenAIMessages(msgs []Message) []openai.ChatCompletionMessage {
	out := make([]openai.ChatCompletionMessage, len(msgs))
	for i, m := range msgs {
		om := openai.ChatCompletionMessage{Role: m.Role, Content: m.Content, ToolCallID: m.ToolCallID}
		for _, tc := range m.ToolCalls {
			om.ToolCalls = append(om.ToolCalls, openai.ToolCall{
				ID:       tc.ID,
				Type:     openai.ToolTypeFunction,
				Function: openai.FunctionCall{Name: tc.Name, Arguments: tc.Arguments},
			})
		}
		out[i] = om
	}
	return out
}

func toOpenAITools(specs []ToolSpec) []openai.Tool {
	out := make([]openai.Tool, len(specs))
	for i, s := range specs {
		out[i] = openai.Tool{
			Type: openai.ToolTypeFunction,
			Function: &openai.FunctionDefinition{
				Name:        s.Name,
				Description: s.Description,
				Parameters:  s.Parameters,
			},
		}
	}
	return out
}

// Teardown stops the engine if this client started it (clean-exit mode).
func (c *BuiltinClient) Teardown() error {
	if c.startedByUs {
		return c.engine.Stop()
	}
	return nil
}

// EngineRunning reports whether the builtin engine is already up (lock
// present, recorded PID alive and path-verified). The CLI uses it to warn
// about the one-time model-load cost before the first request.
func (c *BuiltinClient) EngineRunning() bool {
	st, err := c.engine.Status()
	return err == nil && st.Running
}

// ListModels reports the supported models that are present under ModelDir.
// It does not start the engine.
func (c *BuiltinClient) ListModels(ctx context.Context) ([]Model, error) {
	var result []Model
	for i := range engine.SupportedModels {
		id := engine.SupportedModels[i].ID
		if _, _, err := engine.DiscoverModel(c.cfg.ModelDir, id); err == nil {
			result = append(result, Model{ID: id, DisplayName: id, Provider: config.ProviderBuiltin})
		}
	}
	return result, nil
}
