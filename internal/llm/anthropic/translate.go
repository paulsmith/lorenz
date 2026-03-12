package anthropic

import (
	"encoding/base64"
	"encoding/json"

	"github.com/paulsmith/attractor/internal/llm"
)

// apiRequest is the Anthropic Messages API request body.
type apiRequest struct {
	Model     string            `json:"model"`
	Messages  []apiMessage      `json:"messages"`
	System    []apiContentBlock `json:"system,omitempty"`
	MaxTokens int               `json:"max_tokens"`
	Tools     []apiTool         `json:"tools,omitempty"`
	ToolChoice *apiToolChoice   `json:"tool_choice,omitempty"`

	Temperature   *float64     `json:"temperature,omitempty"`
	StopSequences []string    `json:"stop_sequences,omitempty"`
	Thinking      *apiThinking `json:"thinking,omitempty"`
	Stream        bool         `json:"stream"`
}

type apiThinking struct {
	Type         string `json:"type"`
	BudgetTokens int    `json:"budget_tokens"`
}

type apiMessage struct {
	Role    string            `json:"role"`
	Content []apiContentBlock `json:"content"`
}

type apiContentBlock struct {
	Type string

	// text block
	Text string

	// image block
	Source *apiImageSource

	// tool_use block
	ID    string
	Name  string
	Input json.RawMessage

	// tool_result block
	ToolUseID string
	Content   any  // string or []apiContentBlock
	IsError   bool

	// thinking block
	Thinking  string
	Signature string

	// redacted_thinking block
	Data string

	// cache control
	CacheControl *apiCacheControl
}

// MarshalJSON serializes only the fields relevant to each block type,
// preventing fields like is_error from leaking into text blocks.
func (b apiContentBlock) MarshalJSON() ([]byte, error) {
	m := map[string]any{"type": b.Type}

	if b.CacheControl != nil {
		m["cache_control"] = b.CacheControl
	}

	switch b.Type {
	case "text":
		m["text"] = b.Text
	case "image":
		if b.Source != nil {
			m["source"] = b.Source
		}
	case "tool_use":
		m["id"] = b.ID
		m["name"] = b.Name
		if b.Input != nil {
			m["input"] = b.Input
		}
	case "tool_result":
		m["tool_use_id"] = b.ToolUseID
		if b.Content != nil {
			m["content"] = b.Content
		}
		m["is_error"] = b.IsError
	case "thinking":
		m["thinking"] = b.Thinking
		if b.Signature != "" {
			m["signature"] = b.Signature
		}
	case "redacted_thinking":
		m["data"] = b.Data
	}

	return json.Marshal(m)
}

type apiImageSource struct {
	Type      string `json:"type"`
	MediaType string `json:"media_type,omitempty"`
	Data      string `json:"data,omitempty"`
	URL       string `json:"url,omitempty"`
}

type apiCacheControl struct {
	Type string `json:"type"`
}

type apiTool struct {
	Name         string           `json:"name"`
	Description  string           `json:"description,omitempty"`
	InputSchema  json.RawMessage  `json:"input_schema"`
	CacheControl *apiCacheControl `json:"cache_control,omitempty"`
}

type apiToolChoice struct {
	Type string `json:"type"`           // "auto", "any", "tool"
	Name string `json:"name,omitempty"` // for type="tool"
}

// translateRequest converts a unified Request to an Anthropic API request body.
// defaultMaxTokens is used when req.MaxTokens is nil.
// autoCache controls whether cache_control breakpoints are injected.
func translateRequest(req *llm.Request, defaultMaxTokens int, autoCache bool) (*apiRequest, error) {
	body := &apiRequest{
		Model:  req.Model,
		Stream: true, // always stream
	}

	// Max tokens
	if req.MaxTokens != nil {
		body.MaxTokens = *req.MaxTokens
	} else {
		body.MaxTokens = defaultMaxTokens
	}

	// Temperature
	body.Temperature = req.Temperature

	// Stop sequences
	body.StopSequences = req.StopSequences

	// Extract system messages and translate remaining messages
	var systemParts []apiContentBlock
	var messages []llm.Message

	for _, msg := range req.Messages {
		switch msg.Role {
		case llm.RoleSystem, llm.RoleDeveloper:
			for _, p := range msg.Content {
				systemParts = append(systemParts, translateContentPart(p))
			}
		default:
			messages = append(messages, msg)
		}
	}

	body.System = systemParts

	// Translate and merge messages for strict alternation
	body.Messages = translateAndMergeMessages(messages)

	// Tools (skip if tool_choice is "none")
	isNone := req.ToolChoice != nil && req.ToolChoice.Mode == "none"
	if !isNone && len(req.Tools) > 0 {
		for _, tool := range req.Tools {
			body.Tools = append(body.Tools, apiTool{
				Name:        tool.Name,
				Description: tool.Description,
				InputSchema: tool.Parameters,
			})
		}
	}

	// Tool choice
	if req.ToolChoice != nil && !isNone {
		body.ToolChoice = translateToolChoice(req.ToolChoice)
	}

	// Reasoning effort → thinking budget
	if req.ReasoningEffort != "" {
		budgets := map[string]int{
			"low":    1024,
			"medium": 4096,
			"high":   16384,
		}
		if budget, ok := budgets[req.ReasoningEffort]; ok {
			body.Thinking = &apiThinking{
				Type:         "enabled",
				BudgetTokens: budget,
			}
		}
	}

	// Auto-cache injection
	if autoCache {
		injectCacheControl(body)
	}

	return body, nil
}

func translateContentPart(p llm.ContentPart) apiContentBlock {
	switch p.Kind {
	case llm.KindText:
		return apiContentBlock{Type: "text", Text: p.Text}
	case llm.KindImage:
		block := apiContentBlock{Type: "image"}
		if p.Image != nil {
			if p.Image.URL != "" {
				block.Source = &apiImageSource{Type: "url", URL: p.Image.URL}
			} else if p.Image.Data != nil {
				mediaType := p.Image.MediaType
				if mediaType == "" {
					mediaType = "image/png"
				}
				block.Source = &apiImageSource{
					Type:      "base64",
					MediaType: mediaType,
					Data:      base64.StdEncoding.EncodeToString(p.Image.Data),
				}
			}
		}
		return block
	case llm.KindToolCall:
		if p.ToolCall != nil {
			return apiContentBlock{
				Type:  "tool_use",
				ID:    p.ToolCall.ID,
				Name:  p.ToolCall.Name,
				Input: p.ToolCall.Arguments,
			}
		}
	case llm.KindToolResult:
		if p.ToolResult != nil {
			return apiContentBlock{
				Type:      "tool_result",
				ToolUseID: p.ToolResult.ToolCallID,
				Content:   p.ToolResult.Content,
				IsError:   p.ToolResult.IsError,
			}
		}
	case llm.KindThinking:
		if p.Thinking != nil {
			return apiContentBlock{
				Type:      "thinking",
				Thinking:  p.Thinking.Text,
				Signature: p.Thinking.Signature,
			}
		}
	case llm.KindRedactedThinking:
		if p.Thinking != nil {
			return apiContentBlock{
				Type: "redacted_thinking",
				Data: p.Thinking.Text,
			}
		}
	}
	return apiContentBlock{Type: "text"}
}

func translateAndMergeMessages(msgs []llm.Message) []apiMessage {
	if len(msgs) == 0 {
		return nil
	}

	var result []apiMessage

	for _, msg := range msgs {
		role := translateRole(msg.Role)
		var blocks []apiContentBlock

		for _, p := range msg.Content {
			blocks = append(blocks, translateContentPart(p))
		}

		// Merge with previous message if same role (strict alternation)
		if len(result) > 0 && result[len(result)-1].Role == role {
			result[len(result)-1].Content = append(result[len(result)-1].Content, blocks...)
		} else {
			result = append(result, apiMessage{Role: role, Content: blocks})
		}
	}

	return result
}

func translateRole(role llm.Role) string {
	switch role {
	case llm.RoleUser, llm.RoleTool:
		return "user"
	case llm.RoleAssistant:
		return "assistant"
	default:
		return "user"
	}
}

func translateToolChoice(tc *llm.ToolChoice) *apiToolChoice {
	switch tc.Mode {
	case "auto":
		return &apiToolChoice{Type: "auto"}
	case "required":
		return &apiToolChoice{Type: "any"}
	case "named":
		return &apiToolChoice{Type: "tool", Name: tc.ToolName}
	default:
		return &apiToolChoice{Type: "auto"}
	}
}

func injectCacheControl(body *apiRequest) {
	ephemeral := func() *apiCacheControl { return &apiCacheControl{Type: "ephemeral"} }

	// Last system block
	if len(body.System) > 0 {
		body.System[len(body.System)-1].CacheControl = ephemeral()
	}

	// Last tool
	if len(body.Tools) > 0 {
		body.Tools[len(body.Tools)-1].CacheControl = ephemeral()
	}

	// Last message in conversation prefix (second-to-last message,
	// or last message if it's a user message with tool results)
	if len(body.Messages) > 1 {
		idx := len(body.Messages) - 2
		lastContent := body.Messages[idx].Content
		if len(lastContent) > 0 {
			lastContent[len(lastContent)-1].CacheControl = ephemeral()
		}
	}
}
