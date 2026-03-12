package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/paulsmith/attractor/internal/llm"
)

func TestIntegrationCreateAndReadFile(t *testing.T) {
	dir := t.TempDir()

	client := newTestClient(
		// Step 1: write a file
		llm.Response{
			Message: llm.Message{
				Role: llm.RoleAssistant,
				Content: []llm.ContentPart{
					{Kind: llm.KindText, Text: "Creating file..."},
					{Kind: llm.KindToolCall, ToolCall: &llm.ToolCallData{
						ID: "c1", Name: "write_file",
						Arguments: json.RawMessage(`{"file_path":"hello.txt","content":"Hello, World!\n"}`),
					}},
				},
			},
		},
		// Step 2: read it back
		llm.Response{
			Message: llm.Message{
				Role: llm.RoleAssistant,
				Content: []llm.ContentPart{
					{Kind: llm.KindToolCall, ToolCall: &llm.ToolCallData{
						ID: "c2", Name: "read_file",
						Arguments: json.RawMessage(`{"file_path":"hello.txt"}`),
					}},
				},
			},
		},
		// Step 3: done
		llm.Response{
			Message: llm.Message{
				Role:    llm.RoleAssistant,
				Content: []llm.ContentPart{{Kind: llm.KindText, Text: "File created and verified."}},
			},
		},
	)

	sess := New(client, dir, SessionConfig{Model: "mock"})
	sess.Submit("create hello.txt")
	events := collectEvents(sess.Events(), 10*time.Second)

	// Verify file was created
	data, err := os.ReadFile(filepath.Join(dir, "hello.txt"))
	if err != nil {
		t.Fatalf("file not created: %v", err)
	}
	if string(data) != "Hello, World!\n" {
		t.Fatalf("unexpected content: %q", data)
	}

	// Verify event flow
	kinds := make([]EventKind, 0, len(events))
	for _, ev := range events {
		kinds = append(kinds, ev.Kind)
	}
	t.Logf("Event flow: %v", kinds)

	var hasToolCall, hasCompletion bool
	for _, ev := range events {
		if ev.Kind == EventToolCallEnd && ev.Data.ToolName == "write_file" {
			hasToolCall = true
		}
		if ev.Kind == EventAssistantTextDelta && ev.Data.Text == "File created and verified." {
			hasCompletion = true
		}
	}
	if !hasToolCall {
		t.Fatal("missing write_file tool call")
	}
	if !hasCompletion {
		t.Fatal("missing completion text")
	}
}

func TestIntegrationSteering(t *testing.T) {
	client := newTestClient(
		llm.Response{
			Message: llm.Message{
				Role: llm.RoleAssistant,
				Content: []llm.ContentPart{
					{Kind: llm.KindToolCall, ToolCall: &llm.ToolCallData{
						ID: "c1", Name: "shell",
						Arguments: json.RawMessage(`{"command":"echo working"}`),
					}},
				},
			},
		},
		llm.Response{
			Message: llm.Message{
				Role:    llm.RoleAssistant,
				Content: []llm.ContentPart{{Kind: llm.KindText, Text: "Changed approach."}},
			},
		},
	)

	sess := New(client, t.TempDir(), SessionConfig{Model: "mock"})
	sess.Steer("focus on tests instead")
	sess.Submit("do something")

	events := collectEvents(sess.Events(), 5*time.Second)

	var hasSteering bool
	for _, ev := range events {
		if ev.Kind == EventSteeringInjected {
			hasSteering = true
		}
	}
	if !hasSteering {
		t.Fatal("expected steering injected event")
	}
}

func TestIntegrationLoopDetection(t *testing.T) {
	sameCall := llm.Response{
		Message: llm.Message{
			Role: llm.RoleAssistant,
			Content: []llm.ContentPart{
				{Kind: llm.KindToolCall, ToolCall: &llm.ToolCallData{
					ID: "c1", Name: "read_file",
					Arguments: json.RawMessage(`{"file_path":"missing.go"}`),
				}},
			},
		},
	}
	done := llm.Response{
		Message: llm.Message{
			Role:    llm.RoleAssistant,
			Content: []llm.ContentPart{{Kind: llm.KindText, Text: "Stopped looping."}},
		},
	}

	client := newTestClient(sameCall, sameCall, sameCall, sameCall, done)
	sess := New(client, t.TempDir(), SessionConfig{
		Model:               "mock",
		LoopDetectionWindow: 10,
	})
	sess.Submit("find the file")

	events := collectEvents(sess.Events(), 10*time.Second)

	var hasLoop bool
	for _, ev := range events {
		if ev.Kind == EventLoopDetection {
			hasLoop = true
		}
	}
	if !hasLoop {
		t.Fatal("expected loop detection event")
	}
}
