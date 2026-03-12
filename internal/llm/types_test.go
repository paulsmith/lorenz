package llm

import "testing"

func TestSystemMsg(t *testing.T) {
	m := SystemMsg("you are helpful")
	if m.Role != RoleSystem {
		t.Fatalf("got role %v, want RoleSystem", m.Role)
	}
	if len(m.Content) != 1 || m.Content[0].Kind != KindText {
		t.Fatal("expected single text content part")
	}
	if m.Content[0].Text != "you are helpful" {
		t.Fatalf("got %q", m.Content[0].Text)
	}
}

func TestUserMsg(t *testing.T) {
	m := UserMsg("hello")
	if m.Role != RoleUser {
		t.Fatalf("got role %v, want RoleUser", m.Role)
	}
	if m.Content[0].Text != "hello" {
		t.Fatalf("got %q", m.Content[0].Text)
	}
}

func TestAssistantMsg(t *testing.T) {
	m := AssistantMsg("world")
	if m.Role != RoleAssistant {
		t.Fatalf("got role %v, want RoleAssistant", m.Role)
	}
	if m.Content[0].Text != "world" {
		t.Fatalf("got %q", m.Content[0].Text)
	}
}

func TestToolResultMsg(t *testing.T) {
	m := ToolResultMsg("call_1", "72F sunny", false)
	if m.Role != RoleTool {
		t.Fatalf("got role %v, want RoleTool", m.Role)
	}
	if m.ToolCallID != "call_1" {
		t.Fatalf("got tool_call_id %q", m.ToolCallID)
	}
	tr := m.Content[0].ToolResult
	if tr == nil {
		t.Fatal("expected tool result content part")
	}
	if tr.Content != "72F sunny" || tr.IsError {
		t.Fatalf("unexpected tool result: %+v", tr)
	}
}

func TestToolResultMsgError(t *testing.T) {
	m := ToolResultMsg("call_2", "timeout", true)
	if !m.Content[0].ToolResult.IsError {
		t.Fatal("expected is_error=true")
	}
}

func TestMessageText(t *testing.T) {
	m := Message{
		Role: RoleAssistant,
		Content: []ContentPart{
			{Kind: KindThinking, Thinking: &ThinkingData{Text: "let me think"}},
			{Kind: KindText, Text: "hello "},
			{Kind: KindText, Text: "world"},
		},
	}
	got := m.Text()
	if got != "hello world" {
		t.Fatalf("got %q, want %q", got, "hello world")
	}
}

func TestMessageTextEmpty(t *testing.T) {
	m := Message{Role: RoleAssistant}
	if m.Text() != "" {
		t.Fatalf("expected empty string for no content")
	}
}
