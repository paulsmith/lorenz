package engine

import (
	"context"

	"github.com/paulsmith/attractor/internal/dot"
)

// Handler executes a pipeline node and returns an outcome.
type Handler interface {
	Execute(ctx context.Context, node *dot.Node, ec *ExecutionContext) (*Outcome, error)
}

// ExecutionContext bundles the dependencies a handler needs.
type ExecutionContext struct {
	PipelineCtx *Context
	Graph       *dot.Graph
	LogsRoot    string
	Events      EventEmitter
}

// shapeToHandlerType maps DOT shapes to handler type strings.
var shapeToHandlerType = map[string]string{
	"Mdiamond": "start",
	"Msquare":  "exit",
	"box":      "codergen",
	"diamond":  "conditional",
}

type handlerRegistry struct {
	handlers       map[string]Handler
	defaultHandler Handler
}

func newHandlerRegistry() *handlerRegistry {
	return &handlerRegistry{
		handlers: map[string]Handler{},
	}
}

func (r *handlerRegistry) register(typeStr string, h Handler) {
	r.handlers[typeStr] = h
}

func (r *handlerRegistry) resolve(node *dot.Node) Handler {
	// 1. explicit type attribute
	if typ := node.Type(); typ != "" {
		if h, ok := r.handlers[typ]; ok {
			return h
		}
	}
	// 2. shape-based resolution
	if handlerType, ok := shapeToHandlerType[node.Shape()]; ok {
		if h, ok := r.handlers[handlerType]; ok {
			return h
		}
	}
	// 3. default
	return r.defaultHandler
}
