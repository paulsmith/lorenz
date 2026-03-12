package llm

import "encoding/json"

// Role identifies who produced a message.
type Role int

const (
	RoleSystem Role = iota
	RoleUser
	RoleAssistant
	RoleTool
	RoleDeveloper
)

// ContentKind is the discriminator for ContentPart's tagged union.
type ContentKind int

const (
	KindText ContentKind = iota
	KindImage
	KindToolCall
	KindToolResult
	KindThinking
	KindRedactedThinking
)

// ContentPart is a tagged union — the Kind field determines which data field is populated.
type ContentPart struct {
	Kind       ContentKind
	Text       string
	Image      *ImageData
	ToolCall   *ToolCallData
	ToolResult *ToolResultData
	Thinking   *ThinkingData
}

// Message is one turn in a conversation.
type Message struct {
	Role       Role
	Content    []ContentPart
	ToolCallID string // links tool-result messages to their call
}

// Text returns the concatenation of all text content parts.
func (m Message) Text() string {
	var s string
	for _, p := range m.Content {
		if p.Kind == KindText {
			s += p.Text
		}
	}
	return s
}

// ToolCalls returns all tool call content parts from the message.
func (m Message) ToolCalls() []ToolCallData {
	var calls []ToolCallData
	for _, p := range m.Content {
		if p.Kind == KindToolCall && p.ToolCall != nil {
			calls = append(calls, *p.ToolCall)
		}
	}
	return calls
}

// Reasoning returns concatenated thinking text from the message.
func (m Message) Reasoning() string {
	var s string
	for _, p := range m.Content {
		if p.Kind == KindThinking && p.Thinking != nil {
			s += p.Thinking.Text
		}
	}
	return s
}

// SystemMsg creates a system message with text content.
func SystemMsg(text string) Message {
	return Message{
		Role:    RoleSystem,
		Content: []ContentPart{{Kind: KindText, Text: text}},
	}
}

// UserMsg creates a user message with text content.
func UserMsg(text string) Message {
	return Message{
		Role:    RoleUser,
		Content: []ContentPart{{Kind: KindText, Text: text}},
	}
}

// AssistantMsg creates an assistant message with text content.
func AssistantMsg(text string) Message {
	return Message{
		Role:    RoleAssistant,
		Content: []ContentPart{{Kind: KindText, Text: text}},
	}
}

// ToolResultMsg creates a tool result message.
func ToolResultMsg(callID, content string, isError bool) Message {
	return Message{
		Role:       RoleTool,
		ToolCallID: callID,
		Content: []ContentPart{{
			Kind: KindToolResult,
			ToolResult: &ToolResultData{
				ToolCallID: callID,
				Content:    content,
				IsError:    isError,
			},
		}},
	}
}

// ImageData holds image content for multimodal messages.
type ImageData struct {
	URL       string // URL or local file path
	Data      []byte // raw image bytes (alternative to URL)
	MediaType string // e.g. "image/png"
}

// ToolCallData represents a model-initiated tool invocation.
type ToolCallData struct {
	ID        string          // unique identifier (provider-assigned)
	Name      string          // tool name
	Arguments json.RawMessage // raw JSON arguments
}

// ToolResultData represents the result of executing a tool call.
type ToolResultData struct {
	ToolCallID string // correlates to ToolCallData.ID
	Content    string
	IsError    bool
}

// ThinkingData represents model reasoning/thinking content.
type ThinkingData struct {
	Text      string
	Signature string // provider-specific signature for round-tripping
	Redacted  bool   // true for opaque redacted thinking blocks
}

// ToolDefinition describes a tool the model can invoke.
type ToolDefinition struct {
	Name        string
	Description string
	Parameters  json.RawMessage // JSON Schema
}

// ToolChoice controls whether and how the model uses tools.
type ToolChoice struct {
	Mode     string // "auto", "none", "required", "named"
	ToolName string // required when Mode is "named"
}

// Request is the input for Complete() and Stream().
type Request struct {
	Model           string
	Messages        []Message
	Provider        string // optional, uses default if empty
	Tools           []ToolDefinition
	ToolChoice      *ToolChoice
	Temperature     *float64
	MaxTokens       *int
	StopSequences   []string
	ReasoningEffort string // "low", "medium", "high"
	ProviderOptions map[string]any
}

// FinishReason indicates why generation stopped.
type FinishReason struct {
	Reason string // "stop", "length", "tool_calls", "content_filter", "error"
	Raw    string // provider's native string
}

// Usage tracks token counts.
type Usage struct {
	InputTokens      int
	OutputTokens     int
	TotalTokens      int
	ReasoningTokens  int
	CacheReadTokens  int
	CacheWriteTokens int
}

// Add returns a new Usage summing both operands.
func (u Usage) Add(other Usage) Usage {
	return Usage{
		InputTokens:      u.InputTokens + other.InputTokens,
		OutputTokens:     u.OutputTokens + other.OutputTokens,
		TotalTokens:      u.TotalTokens + other.TotalTokens,
		ReasoningTokens:  u.ReasoningTokens + other.ReasoningTokens,
		CacheReadTokens:  u.CacheReadTokens + other.CacheReadTokens,
		CacheWriteTokens: u.CacheWriteTokens + other.CacheWriteTokens,
	}
}

// Response is the output of Complete().
type Response struct {
	ID           string
	Model        string
	Provider     string
	Message      Message
	FinishReason FinishReason
	Usage        Usage
	Raw          json.RawMessage
}

// Text returns concatenated text from the response message.
func (r *Response) Text() string {
	return r.Message.Text()
}

// ToolCalls returns tool calls from the response message.
func (r *Response) ToolCalls() []ToolCallData {
	return r.Message.ToolCalls()
}

// Reasoning returns concatenated thinking text from the response message.
func (r *Response) Reasoning() string {
	return r.Message.Reasoning()
}

// ThinkingParts returns all thinking data from the response message,
// including redacted thinking blocks, preserving order and signatures.
func (r *Response) ThinkingParts() []ThinkingData {
	return r.Message.ThinkingParts()
}

// ThinkingParts returns all thinking data from the message,
// including redacted thinking blocks, preserving order and signatures.
func (m Message) ThinkingParts() []ThinkingData {
	var parts []ThinkingData
	for _, p := range m.Content {
		if p.Thinking == nil {
			continue
		}
		switch p.Kind {
		case KindThinking:
			parts = append(parts, *p.Thinking)
		case KindRedactedThinking:
			parts = append(parts, ThinkingData{Redacted: true, Signature: p.Thinking.Signature})
		}
	}
	return parts
}
