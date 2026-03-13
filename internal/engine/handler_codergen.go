package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/paulsmith/attractor/internal/dot"
)

// CodergenBackend runs an LLM task for a codergen node.
type CodergenBackend interface {
	Run(ctx context.Context, node *dot.Node, prompt string, ec *ExecutionContext) (*Outcome, error)
}

type codergenHandler struct {
	backend CodergenBackend
}

func (h *codergenHandler) Execute(ctx context.Context, node *dot.Node, ec *ExecutionContext) (*Outcome, error) {
	// 1. Build prompt
	prompt := node.Prompt()
	if prompt == "" {
		prompt = node.Label()
	}
	prompt = expandVariables(prompt, ec.Graph, ec.PipelineCtx)

	// 2. Create stage directory and write prompt (if logging enabled)
	var stageDir string
	if ec.LogsRoot != "" {
		stageDir = filepath.Join(ec.LogsRoot, node.ID)
		if err := os.MkdirAll(stageDir, 0o755); err != nil {
			return nil, fmt.Errorf("create stage dir: %w", err)
		}
		if err := os.WriteFile(filepath.Join(stageDir, "prompt.md"), []byte(prompt), 0o644); err != nil {
			return nil, fmt.Errorf("write prompt: %w", err)
		}
	}

	// 3. Call backend
	if h.backend == nil {
		// simulation mode
		responseText := fmt.Sprintf("[Simulated] Response for stage: %s", node.ID)
		if stageDir != "" {
			if err := os.WriteFile(filepath.Join(stageDir, "response.md"), []byte(responseText), 0o644); err != nil {
				return nil, fmt.Errorf("write response: %w", err)
			}
		}
		outcome := &Outcome{
			Status: StatusSuccess,
			Notes:  fmt.Sprintf("stage completed (simulated): %s", node.ID),
			ContextUpdates: map[string]string{
				"last_stage":    node.ID,
				"last_response": truncateString(responseText, 200),
			},
		}
		if stageDir != "" {
			if err := writeStatusFile(stageDir, outcome); err != nil {
				return nil, fmt.Errorf("write status: %w", err)
			}
		}
		return outcome, nil
	}

	outcome, err := h.backend.Run(ctx, node, prompt, ec)
	if err != nil {
		failOutcome := &Outcome{
			Status:        StatusFail,
			FailureReason: err.Error(),
		}
		if stageDir != "" {
			_ = writeStatusFile(stageDir, failOutcome)
		}
		return failOutcome, nil
	}
	if outcome == nil {
		outcome = &Outcome{Status: StatusFail, FailureReason: "backend returned nil outcome"}
	}

	// 4. Write response if backend returned context with last_response
	if stageDir != "" && outcome.ContextUpdates != nil {
		if resp, ok := outcome.ContextUpdates["last_response"]; ok {
			_ = os.WriteFile(filepath.Join(stageDir, "response.md"), []byte(resp), 0o644)
		}
	}

	// 5. Write status
	if stageDir != "" {
		if err := writeStatusFile(stageDir, outcome); err != nil {
			return nil, fmt.Errorf("write status: %w", err)
		}
	}

	return outcome, nil
}

// expandVariables replaces $goal with the graph's goal attribute.
func expandVariables(prompt string, g *dot.Graph, _ *Context) string {
	return strings.ReplaceAll(prompt, "$goal", g.Goal())
}

func truncateString(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen]) + "..."
}
