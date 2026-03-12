package agent

import (
	"encoding/json"
	"testing"

	"github.com/paulsmith/attractor/internal/llm"
)

func TestConvertHistoryUserTurn(t *testing.T) {
	history := []Turn{
		{Kind: TurnUser, Content: "hello"},
	}
	msgs := convertHistory(history)
	if len(msgs) != 1 {
		t.Fatalf("got %d messages, want 1", len(msgs))
	}
	if msgs[0].Role != llm.RoleUser {
		t.Fatalf("got role %v, want RoleUser", msgs[0].Role)
	}
	if msgs[0].Text() != "hello" {
		t.Fatalf("got %q", msgs[0].Text())
	}
}

func TestConvertHistoryAssistantTurnTextOnly(t *testing.T) {
	history := []Turn{
		{Kind: TurnUser, Content: "hello"},
		{Kind: TurnAssistant, Content: "hi there"},
	}
	msgs := convertHistory(history)
	if len(msgs) != 2 {
		t.Fatalf("got %d messages", len(msgs))
	}
	if msgs[1].Role != llm.RoleAssistant {
		t.Fatalf("got role %v", msgs[1].Role)
	}
	if msgs[1].Text() != "hi there" {
		t.Fatalf("got %q", msgs[1].Text())
	}
}

func TestConvertHistoryAssistantTurnWithToolCalls(t *testing.T) {
	history := []Turn{
		{Kind: TurnUser, Content: "read main.go"},
		{
			Kind:    TurnAssistant,
			Content: "I'll read it",
			ToolCalls: []llm.ToolCallData{
				{ID: "call_1", Name: "read_file", Arguments: json.RawMessage(`{"file_path":"main.go"}`)},
			},
		},
	}
	msgs := convertHistory(history)
	if len(msgs) != 2 {
		t.Fatalf("got %d messages", len(msgs))
	}
	parts := msgs[1].Content
	if len(parts) < 2 {
		t.Fatalf("got %d content parts, want at least 2", len(parts))
	}
	foundToolCall := false
	for _, p := range parts {
		if p.Kind == llm.KindToolCall {
			foundToolCall = true
			if p.ToolCall.Name != "read_file" {
				t.Fatalf("got tool name %q", p.ToolCall.Name)
			}
		}
	}
	if !foundToolCall {
		t.Fatal("no tool call content part found")
	}
}

func TestConvertHistoryToolResultsTurn(t *testing.T) {
	history := []Turn{
		{Kind: TurnUser, Content: "read it"},
		{
			Kind: TurnAssistant,
			ToolCalls: []llm.ToolCallData{
				{ID: "call_1", Name: "read_file"},
			},
		},
		{
			Kind: TurnToolResults,
			Results: []ToolResult{
				{ToolCallID: "call_1", Content: "file contents here", IsError: false},
			},
		},
	}
	msgs := convertHistory(history)
	if len(msgs) != 3 {
		t.Fatalf("got %d messages", len(msgs))
	}
	toolMsg := msgs[2]
	if toolMsg.Role != llm.RoleTool {
		t.Fatalf("got role %v, want RoleTool", toolMsg.Role)
	}
	if toolMsg.ToolCallID != "call_1" {
		t.Fatalf("got tool call ID %q", toolMsg.ToolCallID)
	}
}

func TestConvertHistorySteeringTurn(t *testing.T) {
	history := []Turn{
		{Kind: TurnSteering, Content: "try a different approach"},
	}
	msgs := convertHistory(history)
	if len(msgs) != 1 {
		t.Fatalf("got %d messages", len(msgs))
	}
	if msgs[0].Role != llm.RoleUser {
		t.Fatalf("got role %v, want RoleUser", msgs[0].Role)
	}
	if msgs[0].Text() != "try a different approach" {
		t.Fatalf("got %q", msgs[0].Text())
	}
}

func TestConvertHistoryAssistantWithReasoning(t *testing.T) {
	history := []Turn{
		{Kind: TurnUser, Content: "think about this"},
		{
			Kind:      TurnAssistant,
			Content:   "here's my answer",
			Reasoning: "let me think step by step",
		},
	}
	msgs := convertHistory(history)
	assistantMsg := msgs[1]
	foundThinking := false
	for _, p := range assistantMsg.Content {
		if p.Kind == llm.KindThinking {
			foundThinking = true
			if p.Thinking.Text != "let me think step by step" {
				t.Fatalf("got reasoning %q", p.Thinking.Text)
			}
		}
	}
	if !foundThinking {
		t.Fatal("no thinking content part found")
	}
}

func TestConvertHistoryThinkingSignatureRoundTrip(t *testing.T) {
	history := []Turn{
		{Kind: TurnUser, Content: "think about this"},
		{
			Kind:    TurnAssistant,
			Content: "here's my answer",
			ThinkingParts: []llm.ThinkingData{
				{Text: "let me reason", Signature: "sig_abc123"},
			},
		},
	}
	msgs := convertHistory(history)
	assistantMsg := msgs[1]

	var found bool
	for _, p := range assistantMsg.Content {
		if p.Kind == llm.KindThinking {
			found = true
			if p.Thinking.Text != "let me reason" {
				t.Fatalf("got thinking text %q", p.Thinking.Text)
			}
			if p.Thinking.Signature != "sig_abc123" {
				t.Fatalf("got signature %q, want %q", p.Thinking.Signature, "sig_abc123")
			}
		}
	}
	if !found {
		t.Fatal("no thinking content part found")
	}
}

func TestConvertHistoryRedactedThinkingRoundTrip(t *testing.T) {
	history := []Turn{
		{Kind: TurnUser, Content: "think about this"},
		{
			Kind:    TurnAssistant,
			Content: "here's my answer",
			ThinkingParts: []llm.ThinkingData{
				{Text: "visible reasoning", Signature: "sig_visible"},
				{Redacted: true, Signature: "sig_redacted"},
			},
		},
	}
	msgs := convertHistory(history)
	assistantMsg := msgs[1]

	var thinkingCount, redactedCount int
	for _, p := range assistantMsg.Content {
		switch p.Kind {
		case llm.KindThinking:
			thinkingCount++
			if p.Thinking.Text != "visible reasoning" {
				t.Fatalf("got thinking text %q", p.Thinking.Text)
			}
			if p.Thinking.Signature != "sig_visible" {
				t.Fatalf("got signature %q", p.Thinking.Signature)
			}
		case llm.KindRedactedThinking:
			redactedCount++
			if p.Thinking.Signature != "sig_redacted" {
				t.Fatalf("got redacted signature %q", p.Thinking.Signature)
			}
			if !p.Thinking.Redacted {
				t.Fatal("redacted thinking should have Redacted=true")
			}
		}
	}
	if thinkingCount != 1 {
		t.Fatalf("got %d thinking parts, want 1", thinkingCount)
	}
	if redactedCount != 1 {
		t.Fatalf("got %d redacted thinking parts, want 1", redactedCount)
	}
}

func TestConvertHistoryThinkingFallbackWithoutParts(t *testing.T) {
	// Verify backward compat: Reasoning string still works when ThinkingParts is nil.
	history := []Turn{
		{Kind: TurnUser, Content: "think"},
		{
			Kind:      TurnAssistant,
			Content:   "answer",
			Reasoning: "fallback reasoning",
		},
	}
	msgs := convertHistory(history)
	assistantMsg := msgs[1]
	var found bool
	for _, p := range assistantMsg.Content {
		if p.Kind == llm.KindThinking {
			found = true
			if p.Thinking.Text != "fallback reasoning" {
				t.Fatalf("got %q", p.Thinking.Text)
			}
		}
	}
	if !found {
		t.Fatal("no thinking part from fallback Reasoning field")
	}
}

func TestConvertHistoryMultipleToolResults(t *testing.T) {
	history := []Turn{
		{Kind: TurnUser, Content: "do things"},
		{
			Kind: TurnAssistant,
			ToolCalls: []llm.ToolCallData{
				{ID: "call_1", Name: "read_file"},
				{ID: "call_2", Name: "grep"},
			},
		},
		{
			Kind: TurnToolResults,
			Results: []ToolResult{
				{ToolCallID: "call_1", Content: "file contents"},
				{ToolCallID: "call_2", Content: "grep results"},
			},
		},
	}
	msgs := convertHistory(history)
	// Each tool result becomes its own message
	if len(msgs) != 4 {
		t.Fatalf("got %d messages, want 4 (user + assistant + 2 tool results)", len(msgs))
	}
	if msgs[2].ToolCallID != "call_1" {
		t.Fatalf("first tool result has call ID %q", msgs[2].ToolCallID)
	}
	if msgs[3].ToolCallID != "call_2" {
		t.Fatalf("second tool result has call ID %q", msgs[3].ToolCallID)
	}
}
