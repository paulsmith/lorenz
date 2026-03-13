package engine

import (
	"context"
	"fmt"

	"github.com/paulsmith/attractor/internal/dot"
)

type conditionalHandler struct{}

func (h *conditionalHandler) Execute(_ context.Context, node *dot.Node, _ *ExecutionContext) (*Outcome, error) {
	return &Outcome{
		Status: StatusSuccess,
		Notes:  fmt.Sprintf("conditional node evaluated: %s", node.ID),
	}, nil
}
