package anthropic

import (
	"encoding/json"
	"testing"

	"github.com/paulsmith/attractor/internal/llm"
)

func TestTranslateSimpleRequest(t *testing.T) {
	req := &llm.Request{
		Model: "claude-opus-4-6",
		Messages: []llm.Message{
			llm.SystemMsg("be helpful"),
			llm.UserMsg("hello"),
		},
	}
	body, err := translateRequest(req, 4096, true)
	if err != nil {
		t.Fatal(err)
	}
	if body.Model != "claude-opus-4-6" {
		t.Fatalf("got model %q", body.Model)
	}
	if body.MaxTokens != 4096 {
		t.Fatalf("got max_tokens %d", body.MaxTokens)
	}
	// System should be extracted, not in messages
	if len(body.System) == 0 {
		t.Fatal("expected system content")
	}
	if body.System[0].Text != "be helpful" {
		t.Fatalf("got system text %q", body.System[0].Text)
	}
	// Messages should only have the user message
	if len(body.Messages) != 1 {
		t.Fatalf("got %d messages, want 1", len(body.Messages))
	}
	if body.Messages[0].Role != "user" {
		t.Fatalf("got role %q", body.Messages[0].Role)
	}
}

func TestTranslateMaxTokensFromRequest(t *testing.T) {
	maxTok := 8192
	req := &llm.Request{
		Model:     "claude-opus-4-6",
		Messages:  []llm.Message{llm.UserMsg("hi")},
		MaxTokens: &maxTok,
	}
	body, err := translateRequest(req, 4096, true)
	if err != nil {
		t.Fatal(err)
	}
	if body.MaxTokens != 8192 {
		t.Fatalf("got max_tokens %d", body.MaxTokens)
	}
}

func TestTranslateAlternation(t *testing.T) {
	req := &llm.Request{
		Model: "claude-opus-4-6",
		Messages: []llm.Message{
			llm.UserMsg("a"),
			llm.UserMsg("b"),
			llm.AssistantMsg("c"),
			llm.AssistantMsg("d"),
		},
	}
	body, err := translateRequest(req, 4096, true)
	if err != nil {
		t.Fatal(err)
	}
	// Consecutive same-role messages should be merged
	if len(body.Messages) != 2 {
		t.Fatalf("got %d messages, want 2 (merged)", len(body.Messages))
	}
	if body.Messages[0].Role != "user" {
		t.Fatalf("msg 0 role: %q", body.Messages[0].Role)
	}
	if len(body.Messages[0].Content) != 2 {
		t.Fatalf("msg 0 content parts: %d, want 2", len(body.Messages[0].Content))
	}
}

func TestTranslateToolDefinitions(t *testing.T) {
	req := &llm.Request{
		Model:    "claude-opus-4-6",
		Messages: []llm.Message{llm.UserMsg("weather?")},
		Tools: []llm.ToolDefinition{{
			Name:        "get_weather",
			Description: "Get weather",
			Parameters:  json.RawMessage(`{"type":"object","properties":{"city":{"type":"string"}}}`),
		}},
	}
	body, err := translateRequest(req, 4096, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(body.Tools) != 1 {
		t.Fatalf("got %d tools", len(body.Tools))
	}
	if body.Tools[0].Name != "get_weather" {
		t.Fatalf("got tool name %q", body.Tools[0].Name)
	}
}

func TestTranslateToolChoice(t *testing.T) {
	tests := []struct {
		mode     string
		toolName string
		wantType string
	}{
		{"auto", "", "auto"},
		{"required", "", "any"},
		{"named", "get_weather", "tool"},
	}
	for _, tt := range tests {
		req := &llm.Request{
			Model:    "claude-opus-4-6",
			Messages: []llm.Message{llm.UserMsg("hi")},
			Tools:    []llm.ToolDefinition{{Name: "get_weather"}},
			ToolChoice: &llm.ToolChoice{
				Mode:     tt.mode,
				ToolName: tt.toolName,
			},
		}
		body, err := translateRequest(req, 4096, true)
		if err != nil {
			t.Fatal(err)
		}
		if body.ToolChoice == nil {
			t.Fatalf("mode %q: tool_choice is nil", tt.mode)
		}
		if body.ToolChoice.Type != tt.wantType {
			t.Fatalf("mode %q: got type %q, want %q", tt.mode, body.ToolChoice.Type, tt.wantType)
		}
	}
}

func TestTranslateToolChoiceNoneOmitsTools(t *testing.T) {
	req := &llm.Request{
		Model:    "claude-opus-4-6",
		Messages: []llm.Message{llm.UserMsg("hi")},
		Tools:    []llm.ToolDefinition{{Name: "get_weather"}},
		ToolChoice: &llm.ToolChoice{
			Mode: "none",
		},
	}
	body, err := translateRequest(req, 4096, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(body.Tools) != 0 {
		t.Fatalf("tool_choice=none should omit tools, got %d", len(body.Tools))
	}
	if body.ToolChoice != nil {
		t.Fatal("tool_choice should be nil when mode is none")
	}
}

func TestTranslateCacheControlInjection(t *testing.T) {
	req := &llm.Request{
		Model: "claude-opus-4-6",
		Messages: []llm.Message{
			llm.SystemMsg("system prompt"),
			llm.UserMsg("hello"),
		},
		Tools: []llm.ToolDefinition{
			{Name: "tool1", Description: "first"},
			{Name: "tool2", Description: "second"},
		},
	}
	body, err := translateRequest(req, 4096, true)
	if err != nil {
		t.Fatal(err)
	}
	// Last system block should have cache_control
	lastSys := body.System[len(body.System)-1]
	if lastSys.CacheControl == nil {
		t.Fatal("last system block should have cache_control")
	}
	// Last tool should have cache_control
	lastTool := body.Tools[len(body.Tools)-1]
	if lastTool.CacheControl == nil {
		t.Fatal("last tool should have cache_control")
	}
}

func TestTranslateCacheControlDisabled(t *testing.T) {
	req := &llm.Request{
		Model: "claude-opus-4-6",
		Messages: []llm.Message{
			llm.SystemMsg("system prompt"),
			llm.UserMsg("hello"),
		},
	}
	body, err := translateRequest(req, 4096, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range body.System {
		if s.CacheControl != nil {
			t.Fatal("cache_control should not be set when auto_cache=false")
		}
	}
}

func TestTranslateTextBlockNoExtraFields(t *testing.T) {
	req := &llm.Request{
		Model:    "claude-opus-4-6",
		Messages: []llm.Message{llm.UserMsg("hello")},
	}
	body, err := translateRequest(req, 4096, false)
	if err != nil {
		t.Fatal(err)
	}
	// Serialize the text content block and verify no is_error field
	data, err := json.Marshal(body.Messages[0].Content[0])
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	json.Unmarshal(data, &raw)
	if _, ok := raw["is_error"]; ok {
		t.Fatalf("text block should not have is_error, got: %s", data)
	}
}

func TestTranslateToolResultIsErrorSerialized(t *testing.T) {
	req := &llm.Request{
		Model: "claude-opus-4-6",
		Messages: []llm.Message{
			llm.UserMsg("hi"),
			{
				Role: llm.RoleAssistant,
				Content: []llm.ContentPart{{
					Kind:     llm.KindToolCall,
					ToolCall: &llm.ToolCallData{ID: "c1", Name: "t", Arguments: json.RawMessage(`{}`)},
				}},
			},
			llm.ToolResultMsg("c1", "ok", false),
		},
	}
	body, err := translateRequest(req, 4096, false)
	if err != nil {
		t.Fatal(err)
	}
	// Find the tool_result block and verify is_error is present (even when false)
	lastMsg := body.Messages[len(body.Messages)-1]
	for _, block := range lastMsg.Content {
		if block.Type == "tool_result" {
			data, _ := json.Marshal(block)
			var raw map[string]any
			json.Unmarshal(data, &raw)
			if _, ok := raw["is_error"]; !ok {
				t.Fatalf("tool_result should have is_error field, got: %s", data)
			}
			if raw["is_error"] != false {
				t.Fatalf("expected is_error=false, got %v", raw["is_error"])
			}
			return
		}
	}
	t.Fatal("no tool_result block found")
}

func TestTranslateToolResult(t *testing.T) {
	req := &llm.Request{
		Model: "claude-opus-4-6",
		Messages: []llm.Message{
			llm.UserMsg("weather?"),
			{
				Role: llm.RoleAssistant,
				Content: []llm.ContentPart{{
					Kind: llm.KindToolCall,
					ToolCall: &llm.ToolCallData{
						ID:        "call_1",
						Name:      "get_weather",
						Arguments: json.RawMessage(`{"city":"SF"}`),
					},
				}},
			},
			llm.ToolResultMsg("call_1", "72F sunny", false),
		},
	}
	body, err := translateRequest(req, 4096, true)
	if err != nil {
		t.Fatal(err)
	}
	// Tool result should be in a user message (Anthropic requirement)
	if len(body.Messages) < 2 {
		t.Fatalf("got %d messages", len(body.Messages))
	}
	toolMsg := body.Messages[len(body.Messages)-1]
	if toolMsg.Role != "user" {
		t.Fatalf("tool result message role: %q, want user", toolMsg.Role)
	}
}

func TestTranslateRequestReasoningEffort(t *testing.T) {
	req := &llm.Request{
		Model:           "claude-sonnet-4-6",
		Messages:        []llm.Message{llm.UserMsg("hello")},
		ReasoningEffort: "high",
	}
	body, err := translateRequest(req, 4096, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if body.Thinking == nil {
		t.Fatal("expected thinking field in request")
	}
	if body.Thinking.Type != "enabled" {
		t.Fatalf("got thinking type %q, want enabled", body.Thinking.Type)
	}
	if body.Thinking.BudgetTokens != 16384 {
		t.Fatalf("got budget_tokens %d, want 16384", body.Thinking.BudgetTokens)
	}
}

func TestTranslateRequestReasoningEffortLow(t *testing.T) {
	req := &llm.Request{
		Model:           "claude-sonnet-4-6",
		Messages:        []llm.Message{llm.UserMsg("hello")},
		ReasoningEffort: "low",
	}
	body, err := translateRequest(req, 4096, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if body.Thinking == nil {
		t.Fatal("expected thinking field")
	}
	if body.Thinking.BudgetTokens != 1024 {
		t.Fatalf("got budget_tokens %d, want 1024", body.Thinking.BudgetTokens)
	}
}

func TestTranslateRequestNoReasoningEffort(t *testing.T) {
	req := &llm.Request{
		Model:    "claude-sonnet-4-6",
		Messages: []llm.Message{llm.UserMsg("hello")},
	}
	body, err := translateRequest(req, 4096, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if body.Thinking != nil {
		t.Fatal("expected no thinking field when effort is empty")
	}
}
