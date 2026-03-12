package agent

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/paulsmith/attractor/internal/llm"
)

func TestToolRegistryRegisterAndGet(t *testing.T) {
	reg := newToolRegistry()
	def := llm.ToolDefinition{
		Name:        "test_tool",
		Description: "A test tool",
		Parameters:  json.RawMessage(`{"type":"object","properties":{}}`),
	}
	reg.register(registeredTool{
		definition: def,
		executor: func(ctx context.Context, args json.RawMessage, workDir string) (string, error) {
			return "ok", nil
		},
	})

	got := reg.get("test_tool")
	if got == nil {
		t.Fatal("expected to find registered tool")
	}
	if got.definition.Name != "test_tool" {
		t.Fatalf("got name %q", got.definition.Name)
	}
}

func TestToolRegistryGetUnknown(t *testing.T) {
	reg := newToolRegistry()
	got := reg.get("nonexistent")
	if got != nil {
		t.Fatal("expected nil for unknown tool")
	}
}

func TestToolRegistryDefinitions(t *testing.T) {
	reg := newToolRegistry()
	reg.register(registeredTool{
		definition: llm.ToolDefinition{Name: "tool_a", Description: "A"},
		executor:   func(ctx context.Context, args json.RawMessage, workDir string) (string, error) { return "", nil },
	})
	reg.register(registeredTool{
		definition: llm.ToolDefinition{Name: "tool_b", Description: "B"},
		executor:   func(ctx context.Context, args json.RawMessage, workDir string) (string, error) { return "", nil },
	})

	defs := reg.definitions()
	if len(defs) != 2 {
		t.Fatalf("got %d definitions, want 2", len(defs))
	}
}

func TestToolRegistryOverwrite(t *testing.T) {
	reg := newToolRegistry()
	reg.register(registeredTool{
		definition: llm.ToolDefinition{Name: "tool", Description: "v1"},
		executor:   func(ctx context.Context, args json.RawMessage, workDir string) (string, error) { return "v1", nil },
	})
	reg.register(registeredTool{
		definition: llm.ToolDefinition{Name: "tool", Description: "v2"},
		executor:   func(ctx context.Context, args json.RawMessage, workDir string) (string, error) { return "v2", nil },
	})

	got := reg.get("tool")
	if got.definition.Description != "v2" {
		t.Fatalf("expected overwrite, got description %q", got.definition.Description)
	}
}

func TestToolRegistryUnregister(t *testing.T) {
	reg := newToolRegistry()
	reg.register(registeredTool{
		definition: llm.ToolDefinition{Name: "tool"},
		executor:   func(ctx context.Context, args json.RawMessage, workDir string) (string, error) { return "", nil },
	})
	reg.unregister("tool")
	if reg.get("tool") != nil {
		t.Fatal("expected tool to be unregistered")
	}
}

func TestToolRegistryExecute(t *testing.T) {
	reg := newToolRegistry()
	reg.register(registeredTool{
		definition: llm.ToolDefinition{Name: "echo"},
		executor: func(ctx context.Context, args json.RawMessage, workDir string) (string, error) {
			return "echoed", nil
		},
	})
	tool := reg.get("echo")
	result, err := tool.executor(context.Background(), nil, "/tmp")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != "echoed" {
		t.Fatalf("got %q", result)
	}
}
