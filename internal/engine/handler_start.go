package engine

import (
	"context"

	"github.com/paulsmith/attractor/internal/dot"
)

type startHandler struct{}

func (h *startHandler) Execute(_ context.Context, _ *dot.Node, _ *ExecutionContext) (*Outcome, error) {
	return &Outcome{Status: StatusSuccess}, nil
}

type exitHandler struct{}

func (h *exitHandler) Execute(_ context.Context, _ *dot.Node, _ *ExecutionContext) (*Outcome, error) {
	return &Outcome{Status: StatusSuccess}, nil
}
