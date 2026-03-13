package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/paulsmith/attractor/internal/dot"
)

// Engine runs DOT-graph pipelines.
type Engine struct {
	registry *handlerRegistry
	backend  CodergenBackend
}

// Option configures the engine.
type Option func(*Engine)

// WithBackend sets the CodergenBackend.
func WithBackend(b CodergenBackend) Option {
	return func(e *Engine) {
		e.backend = b
	}
}

// New creates an Engine with built-in handlers registered.
func New(opts ...Option) *Engine {
	e := &Engine{
		registry: newHandlerRegistry(),
	}
	for _, opt := range opts {
		opt(e)
	}
	e.registry.register("start", &startHandler{})
	e.registry.register("exit", &exitHandler{})
	e.registry.register("conditional", &conditionalHandler{})
	e.registry.register("codergen", &codergenHandler{backend: e.backend})
	e.registry.defaultHandler = &codergenHandler{backend: e.backend}
	return e
}

// RunOptions configures a pipeline run.
type RunOptions struct {
	LogsRoot string
	Events   chan<- EngineEvent
}

// RunResult is the outcome of a pipeline run.
type RunResult struct {
	Status         Status
	CompletedNodes []string
	FinalContext   map[string]string
}

// Run executes a pipeline.
func (e *Engine) Run(ctx context.Context, g *dot.Graph, opts RunOptions) (*RunResult, error) {
	// Validate
	diags := Validate(g)
	if HasErrors(diags) {
		var msgs []string
		for _, d := range diags {
			if d.Severity == SeverityError {
				msgs = append(msgs, fmt.Sprintf("%s: %s", d.Rule, d.Message))
			}
		}
		return nil, fmt.Errorf("validation failed: %s", strings.Join(msgs, "; "))
	}

	// Set up event emitter
	var emitter EventEmitter
	if opts.Events != nil {
		emitter = &channelEmitter{ch: opts.Events}
	} else {
		emitter = &noopEmitter{}
	}

	// Initialize context
	pctx := NewContext()
	if goal := g.Goal(); goal != "" {
		pctx.Set("graph.goal", goal)
	}

	// Create logs dir and write manifest
	if opts.LogsRoot != "" {
		if err := os.MkdirAll(opts.LogsRoot, 0o755); err != nil {
			return nil, fmt.Errorf("create logs root: %w", err)
		}
		manifest := map[string]string{
			"name":       g.Name,
			"goal":       g.Goal(),
			"started_at": time.Now().UTC().Format(time.RFC3339),
		}
		data, _ := json.MarshalIndent(manifest, "", "  ")
		_ = os.WriteFile(filepath.Join(opts.LogsRoot, "manifest.json"), data, 0o644)
	}

	// Find start node
	var startNode *dot.Node
	for _, n := range g.Nodes {
		if n.Shape() == "Mdiamond" {
			startNode = n
			break
		}
	}
	if startNode == nil {
		return nil, fmt.Errorf("no start node found")
	}

	ec := &ExecutionContext{
		PipelineCtx: pctx,
		Graph:       g,
		LogsRoot:    opts.LogsRoot,
		Events:      emitter,
	}

	emitter.Emit(EngineEvent{
		Kind: EventPipelineStarted,
		Data: EngineEventData{PipelineName: g.Name},
	})

	current := startNode
	var completedNodes []string
	pipelineStart := time.Now()
	finalStatus := StatusSuccess

	for {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}

		// Terminal node?
		if current.Shape() == "Msquare" {
			handler := e.registry.resolve(current)
			emitter.Emit(EngineEvent{Kind: EventStageStarted, NodeID: current.ID})
			stageStart := time.Now()

			outcome, err := handler.Execute(ctx, current, ec)
			if err != nil {
				emitter.Emit(EngineEvent{
					Kind:   EventStageFailed,
					NodeID: current.ID,
					Data:   EngineEventData{Error: err.Error()},
				})
				emitter.Emit(EngineEvent{
					Kind:   EventPipelineFailed,
					NodeID: current.ID,
					Data:   EngineEventData{Error: err.Error()},
				})
				return nil, fmt.Errorf("exit handler error: %w", err)
			}
			completedNodes = append(completedNodes, current.ID)
			finalStatus = outcome.Status

			// Write status.json for exit node
			if opts.LogsRoot != "" {
				_ = writeStatusFile(filepath.Join(opts.LogsRoot, current.ID), outcome)
			}

			emitter.Emit(EngineEvent{
				Kind:   EventStageCompleted,
				NodeID: current.ID,
				Data: EngineEventData{
					Duration: time.Since(stageStart),
					Outcome:  outcome,
				},
			})
			break
		}

		// Execute handler
		handler := e.registry.resolve(current)
		emitter.Emit(EngineEvent{Kind: EventStageStarted, NodeID: current.ID})
		stageStart := time.Now()

		outcome, err := handler.Execute(ctx, current, ec)
		if err != nil {
			emitter.Emit(EngineEvent{
				Kind:   EventStageFailed,
				NodeID: current.ID,
				Data:   EngineEventData{Error: err.Error()},
			})
			emitter.Emit(EngineEvent{
				Kind: EventPipelineFailed,
				Data: EngineEventData{Error: err.Error()},
			})
			return nil, fmt.Errorf("handler error at %s: %w", current.ID, err)
		}

		completedNodes = append(completedNodes, current.ID)

		// Write status.json for non-codergen nodes (codergen writes its own)
		if opts.LogsRoot != "" {
			typ := current.Type()
			isCodergen := typ == "codergen" || (typ == "" && current.Shape() == "box")
			if !isCodergen {
				stageDir := filepath.Join(opts.LogsRoot, current.ID)
				if err := os.MkdirAll(stageDir, 0o755); err == nil {
					_ = writeStatusFile(stageDir, outcome)
				}
			}
		}

		// Update context
		pctx.Set("outcome", outcome.Status.String())
		pctx.Set("current_node", current.ID)
		pctx.Set("preferred_label", outcome.PreferredLabel)
		if outcome.ContextUpdates != nil {
			pctx.ApplyUpdates(outcome.ContextUpdates)
		}

		emitter.Emit(EngineEvent{
			Kind:   EventStageCompleted,
			NodeID: current.ID,
			Data: EngineEventData{
				Duration: time.Since(stageStart),
				Outcome:  outcome,
			},
		})

		// Select next edge
		nextEdge := selectEdge(current, outcome, pctx, g)
		if nextEdge == nil {
			if outcome.Status == StatusFail {
				emitter.Emit(EngineEvent{
					Kind: EventPipelineFailed,
					Data: EngineEventData{Error: fmt.Sprintf("stage %s failed with no outgoing fail edge", current.ID)},
				})
				return &RunResult{
					Status:         StatusFail,
					CompletedNodes: completedNodes,
					FinalContext:   pctx.Snapshot(),
				}, fmt.Errorf("stage %s failed with no outgoing fail edge", current.ID)
			}
			break
		}

		nextNode, ok := g.Nodes[nextEdge.To]
		if !ok {
			return nil, fmt.Errorf("edge target %q not found", nextEdge.To)
		}
		current = nextNode
	}

	emitter.Emit(EngineEvent{
		Kind: EventPipelineCompleted,
		Data: EngineEventData{Duration: time.Since(pipelineStart)},
	})

	return &RunResult{
		Status:         finalStatus,
		CompletedNodes: completedNodes,
		FinalContext:   pctx.Snapshot(),
	}, nil
}
