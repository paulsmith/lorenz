package engine

import (
	"regexp"
	"slices"
	"strings"

	"github.com/paulsmith/attractor/internal/dot"
)

// selectEdge implements the 5-step edge selection algorithm.
func selectEdge(node *dot.Node, outcome *Outcome, ctx *Context, g *dot.Graph) *dot.Edge {
	edges := g.OutgoingEdges(node.ID)
	if len(edges) == 0 {
		return nil
	}

	// Step 1: condition-matched edges
	var condMatched []*dot.Edge
	for _, e := range edges {
		cond := e.Condition()
		if cond == "" {
			continue
		}
		ok, err := EvaluateCondition(cond, outcome, ctx)
		if err == nil && ok {
			condMatched = append(condMatched, e)
		}
	}
	if len(condMatched) > 0 {
		return bestByWeightThenLexical(condMatched)
	}

	// Step 2: preferred label match (skip edges with unsatisfied conditions)
	if outcome.PreferredLabel != "" {
		normalizedPref := normalizeLabel(outcome.PreferredLabel)
		for _, e := range edges {
			if normalizeLabel(e.Label()) != normalizedPref {
				continue
			}
			if cond := e.Condition(); cond != "" {
				ok, err := EvaluateCondition(cond, outcome, ctx)
				if err != nil || !ok {
					continue
				}
			}
			return e
		}
	}

	// Step 3: suggested next IDs (skip edges with unsatisfied conditions)
	if len(outcome.SuggestedNextIDs) > 0 {
		for _, suggestedID := range outcome.SuggestedNextIDs {
			for _, e := range edges {
				if e.To != suggestedID {
					continue
				}
				if cond := e.Condition(); cond != "" {
					ok, err := EvaluateCondition(cond, outcome, ctx)
					if err != nil || !ok {
						continue
					}
				}
				return e
			}
		}
	}

	// Step 4 & 5: weight with lexical tiebreak (unconditional edges only)
	var unconditional []*dot.Edge
	for _, e := range edges {
		if e.Condition() == "" {
			unconditional = append(unconditional, e)
		}
	}
	if len(unconditional) > 0 {
		return bestByWeightThenLexical(unconditional)
	}

	// all edges are conditional and none matched — no valid next edge
	return nil
}

func bestByWeightThenLexical(edges []*dot.Edge) *dot.Edge {
	if len(edges) == 0 {
		return nil
	}
	slices.SortFunc(edges, func(a, b *dot.Edge) int {
		wa, wb := a.Weight(), b.Weight()
		if wa != wb {
			return wb - wa // descending weight
		}
		return strings.Compare(a.To, b.To) // ascending lexical
	})
	return edges[0]
}

// acceleratorPattern matches patterns like "[Y] ", "Y) ", "Y - "
var acceleratorPattern = regexp.MustCompile(`^(?:\[.\]\s*|.\)\s*|.\s*-\s*)`)

func normalizeLabel(label string) string {
	label = strings.TrimSpace(label)
	label = strings.ToLower(label)
	label = acceleratorPattern.ReplaceAllString(label, "")
	return strings.TrimSpace(label)
}
