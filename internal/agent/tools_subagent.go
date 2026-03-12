package agent

import (
	"context"
	"encoding/json"
	"fmt"
)

// toolSpawnAgent creates a child session for a scoped task.
func toolSpawnAgent(_ context.Context, args json.RawMessage, parent *Session) (string, error) {
	var p struct {
		Task            string `json:"task"`
		WorkingDir      string `json:"working_dir"`
		Model           string `json:"model"`
		ReasoningEffort string `json:"reasoning_effort"`
		MaxTurns        int    `json:"max_turns"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}

	if parent.depth >= parent.config.MaxSubagentDepth {
		return "", fmt.Errorf("subagent depth limit reached (%d)", parent.config.MaxSubagentDepth)
	}

	childConfig := parent.config
	if p.Model != "" {
		childConfig.Model = p.Model
	}
	if p.ReasoningEffort != "" {
		childConfig.ReasoningEffort = parseReasoningEffort(p.ReasoningEffort)
	}
	if p.MaxTurns > 0 {
		childConfig.MaxTurns = p.MaxTurns
	}

	workDir := parent.workDir
	if p.WorkingDir != "" {
		workDir = resolvePath(p.WorkingDir, parent.workDir)
	}

	child := New(parent.client, workDir, childConfig)
	child.depth = parent.depth + 1
	// Remove subagent tools from child (depth limiting)
	child.tools.unregister("spawn_agent")
	child.tools.unregister("send_input")
	child.tools.unregister("wait")
	child.tools.unregister("close_agent")

	handle := &subagentHandle{
		id:      child.ID(),
		session: child,
		result:  make(chan subagentResult, 1),
	}
	parent.subagents[child.ID()] = handle

	parent.emit(EventSubagentStart, EventData{
		SubagentID:   child.ID(),
		SubagentTask: p.Task,
	})

	// Run child in background, forward events.
	// Capture parent context now to avoid racing with a future run().
	parentCtx := parent.ctx
	go func() {
		go func() {
			childCh := child.Events()
			childDone := child.Done()
			for {
				select {
				case ev, ok := <-childCh:
					if !ok {
						return
					}
					select {
					case parent.events <- ev:
					case <-parentCtx.Done():
						return
					case <-parent.done:
						return
					}
				case <-childDone:
					return
				case <-parentCtx.Done():
					return
				case <-parent.done:
					return
				}
			}
		}()

		child.run(p.Task)
		child.Close()

		var finalText string
		for i := len(child.history) - 1; i >= 0; i-- {
			if child.history[i].Kind == TurnAssistant {
				finalText = child.history[i].Content
				break
			}
		}
		handle.result <- subagentResult{
			output:    finalText,
			success:   !child.aborted.Load(),
			turnsUsed: len(child.history),
		}

		parent.emit(EventSubagentEnd, EventData{SubagentID: child.ID()})
	}()

	return fmt.Sprintf("Agent %s spawned for task: %s", child.ID(), p.Task), nil
}

// toolSendInput sends a follow-up message to a running subagent.
func toolSendInput(_ context.Context, args json.RawMessage, parent *Session) (string, error) {
	var p struct {
		AgentID string `json:"agent_id"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}

	handle, ok := parent.subagents[p.AgentID]
	if !ok {
		return "", fmt.Errorf("unknown agent: %s", p.AgentID)
	}

	if SessionState(handle.session.state.Load()) == StateClosed {
		return "", fmt.Errorf("agent %s has already finished", p.AgentID)
	}

	handle.session.FollowUp(p.Message)
	return fmt.Sprintf("Message queued for agent %s", p.AgentID), nil
}

// toolWaitAgent blocks until a subagent completes and returns its output.
func toolWaitAgent(ctx context.Context, args json.RawMessage, parent *Session) (string, error) {
	var p struct {
		AgentID string `json:"agent_id"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}

	handle, ok := parent.subagents[p.AgentID]
	if !ok {
		return "", fmt.Errorf("unknown agent: %s", p.AgentID)
	}

	select {
	case result := <-handle.result:
		if !result.success {
			return fmt.Sprintf("[Agent failed]\n%s", result.output), nil
		}
		return result.output, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// toolCloseAgent terminates a running subagent.
func toolCloseAgent(_ context.Context, args json.RawMessage, parent *Session) (string, error) {
	var p struct {
		AgentID string `json:"agent_id"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}

	handle, ok := parent.subagents[p.AgentID]
	if !ok {
		return "", fmt.Errorf("unknown agent: %s", p.AgentID)
	}

	handle.session.Abort()
	return fmt.Sprintf("Agent %s terminated", p.AgentID), nil
}

func parseReasoningEffort(s string) ReasoningEffort {
	switch s {
	case "low":
		return ReasoningLow
	case "medium":
		return ReasoningMedium
	case "high":
		return ReasoningHigh
	default:
		return ReasoningDefault
	}
}
