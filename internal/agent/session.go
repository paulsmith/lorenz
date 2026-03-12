package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/paulsmith/attractor/internal/llm"
)

// Well-known model identifiers.
const (
	ModelSonnet = "claude-sonnet-4-6"
	ModelHaiku  = "claude-haiku-4-5-20251001"
	ModelOpus   = "claude-opus-4-6"
)

// ReasoningEffort controls the depth of model reasoning.
type ReasoningEffort int

const (
	ReasoningDefault ReasoningEffort = iota
	ReasoningLow
	ReasoningMedium
	ReasoningHigh
)

// String returns the string value for llm.Request.ReasoningEffort.
func (r ReasoningEffort) String() string {
	switch r {
	case ReasoningLow:
		return "low"
	case ReasoningMedium:
		return "medium"
	case ReasoningHigh:
		return "high"
	default:
		return ""
	}
}

// SessionState represents the lifecycle state of a session.
type SessionState int

const (
	StateIdle SessionState = iota
	StateProcessing
	StateAwaitingInput
	StateClosed
)

// SessionConfig configures a Session.
type SessionConfig struct {
	Model                 string
	MaxTurns              int
	MaxToolRoundsPerInput int
	DefaultCommandTimeout time.Duration
	MaxCommandTimeout     time.Duration
	ReasoningEffort       ReasoningEffort
	ToolOutputLimits      map[string]int
	LoopDetectionWindow   int
	ConsecutiveErrorLimit int
	MaxSubagentDepth      int
	EventBufferSize       int
	SystemPromptSuffix    string
}

func (c *SessionConfig) applyDefaults() {
	if c.DefaultCommandTimeout == 0 {
		c.DefaultCommandTimeout = 10 * time.Second
	}
	if c.MaxCommandTimeout == 0 {
		c.MaxCommandTimeout = 10 * time.Minute
	}
	if c.LoopDetectionWindow == 0 {
		c.LoopDetectionWindow = 10
	}
	if c.ConsecutiveErrorLimit == 0 {
		c.ConsecutiveErrorLimit = 5
	}
	if c.MaxSubagentDepth == 0 {
		c.MaxSubagentDepth = 1
	}
	if c.EventBufferSize == 0 {
		c.EventBufferSize = 256
	}
}

// Session is an autonomous coding agent session.
type Session struct {
	id        string
	client    *llm.Client
	config    SessionConfig
	history   []Turn
	tools     *toolRegistry
	events    chan SessionEvent
	steering  *steeringQueue
	followUp  *steeringQueue
	subagents map[string]*subagentHandle
	state     atomic.Int32
	workDir   string
	aborted   atomic.Bool
	ctx       context.Context    // cancelled on abort or run() return
	cancel    context.CancelFunc // cancels ctx
	done      chan struct{}      // closed by Close() for permanent shutdown
	closeOnce sync.Once
	depth     int // subagent nesting depth (0 = top-level)
	mu        sync.Mutex
}

// New creates a Session with the given LLM client, working directory, and config.
func New(client *llm.Client, workDir string, config SessionConfig) *Session {
	config.applyDefaults()

	reg := newToolRegistry()
	registerBuiltinTools(reg)

	s := &Session{
		id:        generateID(),
		client:    client,
		config:    config,
		tools:     reg,
		events:    make(chan SessionEvent, config.EventBufferSize),
		steering:  newSteeringQueue(),
		followUp:  newSteeringQueue(),
		subagents: make(map[string]*subagentHandle),
		done:      make(chan struct{}),
		workDir:   workDir,
	}
	s.state.Store(int32(StateIdle))
	return s
}

// ID returns the session identifier.
func (s *Session) ID() string { return s.id }

// State returns the current session state.
func (s *Session) State() SessionState { return SessionState(s.state.Load()) }

// Events returns the read-only event channel.
func (s *Session) Events() <-chan SessionEvent { return s.events }

// SetReasoningEffort changes the reasoning effort for subsequent LLM calls.
func (s *Session) SetReasoningEffort(effort ReasoningEffort) {
	s.mu.Lock()
	s.config.ReasoningEffort = effort
	s.mu.Unlock()
}

// SetModel changes the model for subsequent LLM calls.
func (s *Session) SetModel(model string) {
	s.mu.Lock()
	s.config.Model = model
	s.mu.Unlock()
}

// Steer queues a steering message to inject after the current tool round.
func (s *Session) Steer(message string) { s.steering.push(message) }

// FollowUp queues a message to process after the current input completes.
func (s *Session) FollowUp(message string) { s.followUp.push(message) }

// Abort signals the session to stop processing and cancels running tools.
func (s *Session) Abort() {
	s.aborted.Store(true)
	s.mu.Lock()
	cancel := s.cancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *Session) emit(kind EventKind, data EventData) {
	ev := SessionEvent{
		Kind:      kind,
		Timestamp: time.Now(),
		SessionID: s.id,
		Data:      data,
	}
	// Non-blocking send: deliver the event if the buffer has space.
	select {
	case s.events <- ev:
		return
	default:
	}
	// Buffer full — block with escape hatches to prevent deadlock.
	s.mu.Lock()
	ctx := s.ctx
	s.mu.Unlock()
	if ctx == nil {
		select {
		case s.events <- ev:
		case <-s.done:
		}
		return
	}
	select {
	case s.events <- ev:
	case <-ctx.Done():
	case <-s.done:
	}
}

// Close permanently shuts down the session. Signals all goroutines to stop
// via the done channel. Does not close the events channel (consumers should
// detect shutdown via EventSessionEnd or the Done channel). Safe to call
// multiple times.
func (s *Session) Close() {
	s.closeOnce.Do(func() {
		s.state.Store(int32(StateClosed))
		s.Abort()
		close(s.done)
	})
}

// Done returns a channel that is closed when Close() is called.
func (s *Session) Done() <-chan struct{} { return s.done }

// subagentHandle tracks a running subagent.
type subagentHandle struct {
	id      string
	session *Session
	result  chan subagentResult
}

type subagentResult struct {
	output    string
	success   bool
	turnsUsed int
}

func generateID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return "sess_" + hex.EncodeToString(b)
}

// Submit starts processing user input on a background goroutine.
// Non-blocking; read Events() for progress.
func (s *Session) Submit(input string) {
	if !s.state.CompareAndSwap(int32(StateIdle), int32(StateProcessing)) {
		s.emit(EventError, EventData{Text: "session is already processing"})
		return
	}
	go s.run(input)
}

func (s *Session) run(input string) {
	s.aborted.Store(false)
	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	s.ctx = ctx
	s.cancel = cancel
	s.mu.Unlock()
	defer cancel()

	s.emit(EventSessionStart, EventData{})

	s.processInput(input)

	// Iterative follow-up processing (skip if aborted)
	for !s.aborted.Load() {
		msgs := s.followUp.drain()
		if len(msgs) == 0 {
			break
		}
		for _, msg := range msgs {
			if s.aborted.Load() {
				break
			}
			s.processInput(msg)
		}
	}

	reason := "complete"
	if s.aborted.Load() {
		reason = "aborted"
	}
	// CAS avoids overwriting StateClosed if Close() was called during run.
	s.state.CompareAndSwap(int32(StateProcessing), int32(StateIdle))
	s.emit(EventSessionEnd, EventData{FinishReason: reason})
}

func (s *Session) processInput(input string) {
	s.history = append(s.history, Turn{
		Kind:      TurnUser,
		Content:   input,
		Timestamp: time.Now(),
	})
	s.emit(EventUserInput, EventData{Text: input})
	s.drainSteering()

	roundCount := 0
	for {
		if s.aborted.Load() {
			break
		}
		if s.config.MaxToolRoundsPerInput > 0 && roundCount >= s.config.MaxToolRoundsPerInput {
			s.emit(EventTurnLimit, EventData{Text: "max tool rounds per input reached"})
			break
		}
		if s.config.MaxTurns > 0 && len(s.history) >= s.config.MaxTurns {
			s.emit(EventTurnLimit, EventData{Text: "max turns reached"})
			break
		}

		response, err := s.streamAndAccumulateWithRetry()
		if err != nil {
			s.emit(EventError, EventData{Text: err.Error()})
			break
		}

		assistantTurn := Turn{
			Kind:          TurnAssistant,
			Content:       response.Text(),
			ToolCalls:     response.ToolCalls(),
			Reasoning:     response.Reasoning(),
			ThinkingParts: response.ThinkingParts(),
			Usage:         response.Usage,
			ResponseID:    response.ID,
			Timestamp:     time.Now(),
		}
		s.history = append(s.history, assistantTurn)

		if len(response.ToolCalls()) == 0 {
			break // natural completion
		}

		roundCount++
		results := s.executeToolCalls(response.ToolCalls())
		s.history = append(s.history, Turn{
			Kind:      TurnToolResults,
			Results:   results,
			Timestamp: time.Now(),
		})

		s.drainSteering()

		if detectSignatureLoop(s.history, s.config.LoopDetectionWindow) ||
			detectConsecutiveErrors(s.history, s.config.ConsecutiveErrorLimit) {
			s.emit(EventLoopDetection, EventData{Text: "loop detected"})
			warning := "You appear to be in a loop, repeating the same actions. Try a different approach."
			s.history = append(s.history, Turn{
				Kind:      TurnSteering,
				Content:   warning,
				Timestamp: time.Now(),
			})
		}
	}
}

func (s *Session) streamAndAccumulateWithRetry() (*llm.Response, error) {
	backoffs := []time.Duration{1 * time.Second, 2 * time.Second, 4 * time.Second}
	var lastErr error

	for attempt := range len(backoffs) + 1 {
		resp, err := s.streamAndAccumulate()
		if err == nil {
			return resp, nil
		}
		lastErr = err

		var llmErr *llm.Error
		if !errors.As(err, &llmErr) || !llmErr.Retryable {
			return nil, err
		}
		if attempt < len(backoffs) {
			time.Sleep(backoffs[attempt])
		}
	}
	return nil, lastErr
}

func (s *Session) streamAndAccumulate() (*llm.Response, error) {
	s.mu.Lock()
	model := s.config.Model
	effort := s.config.ReasoningEffort
	suffix := s.config.SystemPromptSuffix
	s.mu.Unlock()

	systemPrompt := buildSystemPrompt(s.workDir, model, suffix)
	messages := append([]llm.Message{llm.SystemMsg(systemPrompt)}, convertHistory(s.history)...)

	req := &llm.Request{
		Model:           model,
		Messages:        messages,
		Tools:           s.tools.definitions(),
		ReasoningEffort: effort.String(),
	}

	var acc llm.StreamAccumulator
	for event := range s.client.Stream(s.ctx, req) {
		if event.Type == llm.EventError {
			return nil, event.Error
		}
		acc.Process(event)
		s.forwardStreamEvent(event)
	}
	return acc.Response(), nil
}

func (s *Session) forwardStreamEvent(event llm.StreamEvent) {
	switch event.Type {
	case llm.EventTextStart:
		s.emit(EventAssistantTextStart, EventData{})
	case llm.EventTextDelta:
		s.emit(EventAssistantTextDelta, EventData{Text: event.Delta})
	case llm.EventTextEnd:
		s.emit(EventAssistantTextEnd, EventData{})
	case llm.EventReasoningStart:
		s.emit(EventReasoningStart, EventData{})
	case llm.EventReasoningDelta:
		s.emit(EventReasoningDelta, EventData{ReasoningText: event.ReasoningDelta})
	case llm.EventReasoningEnd:
		s.emit(EventReasoningEnd, EventData{})
	}
}

func (s *Session) executeToolCalls(calls []llm.ToolCallData) []ToolResult {
	results := make([]ToolResult, len(calls))
	for i, tc := range calls {
		s.emit(EventToolCallStart, EventData{
			ToolCallID: tc.ID,
			ToolName:   tc.Name,
			ToolArgs:   tc.Arguments,
		})

		start := time.Now()
		result := s.executeSingleTool(tc)
		result.Duration = time.Since(start)

		s.emit(EventToolCallEnd, EventData{
			ToolCallID: tc.ID,
			ToolName:   tc.Name,
			ToolOutput: result.FullOutput,
			ToolError:  errorText(result),
			Duration:   result.Duration,
		})
		results[i] = result
	}
	return results
}

func (s *Session) executeSingleTool(tc llm.ToolCallData) ToolResult {
	// Check subagent tools first (they need the session)
	switch tc.Name {
	case "spawn_agent":
		return s.execSubagentTool(tc, toolSpawnAgent)
	case "send_input":
		return s.execSubagentTool(tc, toolSendInput)
	case "wait":
		return s.execSubagentTool(tc, toolWaitAgent)
	case "close_agent":
		return s.execSubagentTool(tc, toolCloseAgent)
	}

	tool := s.tools.get(tc.Name)
	if tool == nil {
		msg := fmt.Sprintf("Unknown tool: %s. Available tools: %s",
			tc.Name, strings.Join(s.tools.names(), ", "))
		return ToolResult{ToolCallID: tc.ID, Content: msg, FullOutput: msg, IsError: true}
	}

	if s.aborted.Load() {
		msg := "Session aborted"
		return ToolResult{ToolCallID: tc.ID, Content: msg, FullOutput: msg, IsError: true}
	}

	output, err := tool.executor(s.ctx, tc.Arguments, s.workDir)
	if err != nil {
		errMsg := err.Error()
		return ToolResult{ToolCallID: tc.ID, Content: errMsg, FullOutput: errMsg, IsError: true}
	}

	truncated := truncateToolOutput(output, tc.Name, s.config.ToolOutputLimits)
	return ToolResult{
		ToolCallID: tc.ID,
		Content:    truncated,
		FullOutput: output,
		IsError:    false,
	}
}

type subagentToolFunc func(context.Context, json.RawMessage, *Session) (string, error)

func (s *Session) execSubagentTool(tc llm.ToolCallData, fn subagentToolFunc) ToolResult {
	output, err := fn(s.ctx, tc.Arguments, s)
	if err != nil {
		return ToolResult{ToolCallID: tc.ID, Content: err.Error(), FullOutput: err.Error(), IsError: true}
	}
	truncated := truncateToolOutput(output, tc.Name, s.config.ToolOutputLimits)
	return ToolResult{ToolCallID: tc.ID, Content: truncated, FullOutput: output}
}

func (s *Session) drainSteering() {
	for _, msg := range s.steering.drain() {
		s.history = append(s.history, Turn{
			Kind:      TurnSteering,
			Content:   msg,
			Timestamp: time.Now(),
		})
		s.emit(EventSteeringInjected, EventData{Text: msg})
	}
}

func errorText(r ToolResult) string {
	if r.IsError {
		return r.Content
	}
	return ""
}
