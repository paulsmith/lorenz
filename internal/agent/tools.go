package agent

import (
	"context"
	"encoding/json"

	"github.com/paulsmith/attractor/internal/llm"
)

// toolExecutor is the function signature for tool implementations.
type toolExecutor func(ctx context.Context, args json.RawMessage, workDir string) (string, error)

// registeredTool pairs a definition with its executor.
type registeredTool struct {
	definition llm.ToolDefinition
	executor   toolExecutor
}

// toolRegistry maps tool names to their registrations.
type toolRegistry struct {
	tools map[string]registeredTool
}

func newToolRegistry() *toolRegistry {
	return &toolRegistry{tools: make(map[string]registeredTool)}
}

func (r *toolRegistry) register(tool registeredTool) {
	r.tools[tool.definition.Name] = tool
}

func (r *toolRegistry) unregister(name string) {
	delete(r.tools, name)
}

func (r *toolRegistry) get(name string) *registeredTool {
	t, ok := r.tools[name]
	if !ok {
		return nil
	}
	return &t
}

func (r *toolRegistry) definitions() []llm.ToolDefinition {
	defs := make([]llm.ToolDefinition, 0, len(r.tools))
	for _, t := range r.tools {
		defs = append(defs, t.definition)
	}
	return defs
}

func (r *toolRegistry) names() []string {
	names := make([]string, 0, len(r.tools))
	for name := range r.tools {
		names = append(names, name)
	}
	return names
}
