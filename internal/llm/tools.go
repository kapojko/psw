package llm

import "context"

// ToolCall is a single tool invocation requested by the model.
type ToolCall struct {
	ID        string // id to echo back on the tool-result message
	Name      string // tool name
	Arguments string // raw JSON arguments string as emitted by the model
}

// ToolSpec describes a tool the model may call (OpenAI function schema).
type ToolSpec struct {
	Name        string
	Description string
	Parameters  any // a JSON-schema object (struct or json.RawMessage)
}

// Timings carries provider-reported request timings. Currently only the
// builtin provider fills it, from llama-server's non-standard "timings"
// response field (field names mirror the server's JSON).
type Timings struct {
	PromptN            int
	PromptMs           float64
	PromptPerSecond    float64 // prefill speed, tok/s
	PredictedN         int
	PredictedMs        float64
	PredictedPerSecond float64 // decode speed, tok/s
}

// ToolResponse is a tool-enabled completion: either final text, requested tool
// calls, or both.
type ToolResponse struct {
	Content   string
	ToolCalls []ToolCall
	Reasoning string   // model reasoning (llama-server "reasoning_content"), when present
	Timings   *Timings // nil unless the provider reports timings
}

// ToolCallingClient is implemented by providers that support native
// tool-calling. The harness mode (PLAN §1.3) drives these clients.
type ToolCallingClient interface {
	ChatCompletionWithTools(ctx context.Context, model string, messages []Message, tools []ToolSpec) (*ToolResponse, error)
}
