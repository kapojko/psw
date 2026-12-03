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

// ToolResponse is a tool-enabled completion: either final text, requested tool
// calls, or both.
type ToolResponse struct {
	Content   string
	ToolCalls []ToolCall
}

// ToolCallingClient is implemented by providers that support native
// tool-calling. The harness mode (PLAN §1.3) drives these clients.
type ToolCallingClient interface {
	ChatCompletionWithTools(ctx context.Context, model string, messages []Message, tools []ToolSpec) (*ToolResponse, error)
}
