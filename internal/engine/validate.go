package engine

import (
	"fmt"

	"github.com/paulsmith/attractor/internal/dot"
)

// Severity represents a diagnostic severity level.
type Severity int

const (
	SeverityError Severity = iota
	SeverityWarning
	SeverityInfo
)

// Diagnostic represents a validation finding.
type Diagnostic struct {
	Rule     string
	Severity Severity
	Message  string
	NodeID   string
	Edge     *[2]string
	Fix      string
}

// Validate checks a graph for structural errors and warnings.
func Validate(g *dot.Graph) []Diagnostic {
	var diags []Diagnostic
	diags = append(diags, checkStartNode(g)...)
	diags = append(diags, checkTerminalNode(g)...)
	diags = append(diags, checkEdgeTargets(g)...)
	diags = append(diags, checkStartNoIncoming(g)...)
	diags = append(diags, checkExitNoOutgoing(g)...)
	diags = append(diags, checkReachability(g)...)
	diags = append(diags, checkConditionSyntax(g)...)
	diags = append(diags, checkTypeKnown(g)...)
	diags = append(diags, checkPromptOnLLMNodes(g)...)
	return diags
}

// HasErrors returns true if any diagnostic is error severity.
func HasErrors(diags []Diagnostic) bool {
	for _, d := range diags {
		if d.Severity == SeverityError {
			return true
		}
	}
	return false
}

func findStartNodes(g *dot.Graph) []*dot.Node {
	var nodes []*dot.Node
	for _, n := range g.Nodes {
		if n.Shape() == "Mdiamond" {
			nodes = append(nodes, n)
		}
	}
	return nodes
}

func findExitNodes(g *dot.Graph) []*dot.Node {
	var nodes []*dot.Node
	for _, n := range g.Nodes {
		if n.Shape() == "Msquare" {
			nodes = append(nodes, n)
		}
	}
	return nodes
}

func checkStartNode(g *dot.Graph) []Diagnostic {
	starts := findStartNodes(g)
	if len(starts) == 0 {
		return []Diagnostic{{
			Rule:     "start_node",
			Severity: SeverityError,
			Message:  "pipeline must have exactly one start node (shape=Mdiamond)",
			Fix:      "add a node with shape=Mdiamond",
		}}
	}
	if len(starts) > 1 {
		return []Diagnostic{{
			Rule:     "start_node",
			Severity: SeverityError,
			Message:  fmt.Sprintf("pipeline has %d start nodes, want exactly 1", len(starts)),
		}}
	}
	return nil
}

func checkTerminalNode(g *dot.Graph) []Diagnostic {
	exits := findExitNodes(g)
	if len(exits) == 0 {
		return []Diagnostic{{
			Rule:     "terminal_node",
			Severity: SeverityError,
			Message:  "pipeline must have at least one exit node (shape=Msquare)",
			Fix:      "add a node with shape=Msquare",
		}}
	}
	return nil
}

func checkEdgeTargets(g *dot.Graph) []Diagnostic {
	var diags []Diagnostic
	for _, e := range g.Edges {
		if _, ok := g.Nodes[e.From]; !ok {
			pair := [2]string{e.From, e.To}
			diags = append(diags, Diagnostic{
				Rule:     "edge_target_exists",
				Severity: SeverityError,
				Message:  fmt.Sprintf("edge source %q does not exist", e.From),
				Edge:     &pair,
			})
		}
		if _, ok := g.Nodes[e.To]; !ok {
			pair := [2]string{e.From, e.To}
			diags = append(diags, Diagnostic{
				Rule:     "edge_target_exists",
				Severity: SeverityError,
				Message:  fmt.Sprintf("edge target %q does not exist", e.To),
				Edge:     &pair,
			})
		}
	}
	return diags
}

func checkStartNoIncoming(g *dot.Graph) []Diagnostic {
	starts := findStartNodes(g)
	var diags []Diagnostic
	for _, s := range starts {
		if edges := g.IncomingEdges(s.ID); len(edges) > 0 {
			diags = append(diags, Diagnostic{
				Rule:     "start_no_incoming",
				Severity: SeverityError,
				Message:  fmt.Sprintf("start node %q has incoming edges", s.ID),
				NodeID:   s.ID,
			})
		}
	}
	return diags
}

func checkExitNoOutgoing(g *dot.Graph) []Diagnostic {
	exits := findExitNodes(g)
	var diags []Diagnostic
	for _, e := range exits {
		if edges := g.OutgoingEdges(e.ID); len(edges) > 0 {
			diags = append(diags, Diagnostic{
				Rule:     "exit_no_outgoing",
				Severity: SeverityError,
				Message:  fmt.Sprintf("exit node %q has outgoing edges", e.ID),
				NodeID:   e.ID,
			})
		}
	}
	return diags
}

func checkReachability(g *dot.Graph) []Diagnostic {
	starts := findStartNodes(g)
	if len(starts) == 0 {
		return nil
	}

	reachable := map[string]bool{}
	queue := []string{starts[0].ID}
	reachable[starts[0].ID] = true

	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, e := range g.OutgoingEdges(cur) {
			if !reachable[e.To] {
				reachable[e.To] = true
				queue = append(queue, e.To)
			}
		}
	}

	var diags []Diagnostic
	for id := range g.Nodes {
		if !reachable[id] {
			diags = append(diags, Diagnostic{
				Rule:     "reachability",
				Severity: SeverityError,
				Message:  fmt.Sprintf("node %q is not reachable from start", id),
				NodeID:   id,
			})
		}
	}
	return diags
}

func checkConditionSyntax(g *dot.Graph) []Diagnostic {
	var diags []Diagnostic
	for _, e := range g.Edges {
		cond := e.Condition()
		if cond == "" {
			continue
		}
		_, err := EvaluateCondition(cond, &Outcome{}, NewContext())
		if err != nil {
			pair := [2]string{e.From, e.To}
			diags = append(diags, Diagnostic{
				Rule:     "condition_syntax",
				Severity: SeverityError,
				Message:  fmt.Sprintf("invalid condition on edge %s->%s: %v", e.From, e.To, err),
				Edge:     &pair,
			})
		}
	}
	return diags
}

// knownHandlerTypes lists handler types recognized by the registry.
var knownHandlerTypes = map[string]bool{
	"start":       true,
	"exit":        true,
	"codergen":    true,
	"conditional": true,
}

func checkTypeKnown(g *dot.Graph) []Diagnostic {
	var diags []Diagnostic
	for _, n := range g.Nodes {
		typ := n.Type()
		if typ == "" {
			continue
		}
		if !knownHandlerTypes[typ] {
			diags = append(diags, Diagnostic{
				Rule:     "type_known",
				Severity: SeverityWarning,
				Message:  fmt.Sprintf("node %q has unrecognized type %q", n.ID, typ),
				NodeID:   n.ID,
				Fix:      "use a recognized type: start, exit, codergen, conditional",
			})
		}
	}
	return diags
}

func checkPromptOnLLMNodes(g *dot.Graph) []Diagnostic {
	var diags []Diagnostic
	for _, n := range g.Nodes {
		shape := n.Shape()
		if shape != "box" {
			continue
		}
		typ := n.Type()
		if typ != "" && typ != "codergen" {
			continue
		}
		if n.Prompt() == "" && n.Label() == n.ID {
			diags = append(diags, Diagnostic{
				Rule:     "prompt_on_llm_nodes",
				Severity: SeverityWarning,
				Message:  fmt.Sprintf("codergen node %q has no prompt or label", n.ID),
				NodeID:   n.ID,
				Fix:      "add a prompt or label attribute",
			})
		}
	}
	return diags
}
