package dot

import (
	"strconv"
	"time"
)

// Graph represents a parsed DOT digraph.
type Graph struct {
	Name  string
	Nodes map[string]*Node
	Edges []*Edge
	Attrs map[string]string
}

// Goal returns the graph-level goal attribute.
func (g *Graph) Goal() string {
	return g.Attrs["goal"]
}

// Label returns the graph-level label attribute.
func (g *Graph) Label() string {
	return g.Attrs["label"]
}

// OutgoingEdges returns all edges originating from the given node.
func (g *Graph) OutgoingEdges(nodeID string) []*Edge {
	var edges []*Edge
	for _, e := range g.Edges {
		if e.From == nodeID {
			edges = append(edges, e)
		}
	}
	return edges
}

// IncomingEdges returns all edges targeting the given node.
func (g *Graph) IncomingEdges(nodeID string) []*Edge {
	var edges []*Edge
	for _, e := range g.Edges {
		if e.To == nodeID {
			edges = append(edges, e)
		}
	}
	return edges
}

// Node represents a node in the DOT graph.
type Node struct {
	ID      string
	Attrs   map[string]string
	Classes []string
}

// Label returns the node's label, falling back to its ID.
func (n *Node) Label() string {
	if l, ok := n.Attrs["label"]; ok && l != "" {
		return l
	}
	return n.ID
}

// Shape returns the node's shape, defaulting to "box".
func (n *Node) Shape() string {
	if s, ok := n.Attrs["shape"]; ok && s != "" {
		return s
	}
	return "box"
}

// Prompt returns the node's prompt attribute.
func (n *Node) Prompt() string {
	return n.Attrs["prompt"]
}

// Type returns the node's explicit type attribute.
func (n *Node) Type() string {
	return n.Attrs["type"]
}

// BoolAttr parses a boolean attribute, defaulting to false.
func (n *Node) BoolAttr(key string) bool {
	return n.Attrs[key] == "true"
}

// IntAttr parses an integer attribute with a default.
func (n *Node) IntAttr(key string, defaultVal int) int {
	s, ok := n.Attrs[key]
	if !ok {
		return defaultVal
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return defaultVal
	}
	return v
}

// DurationAttr parses a duration attribute (e.g., "900s", "15m").
func (n *Node) DurationAttr(key string) time.Duration {
	s, ok := n.Attrs[key]
	if !ok || s == "" {
		return 0
	}
	d, err := time.ParseDuration(s)
	if err == nil {
		return d
	}
	// try DOT-style day suffix
	if len(s) > 1 && s[len(s)-1] == 'd' {
		days, err := strconv.Atoi(s[:len(s)-1])
		if err == nil {
			return time.Duration(days) * 24 * time.Hour
		}
	}
	return 0
}

// Edge represents a directed edge in the DOT graph.
type Edge struct {
	From  string
	To    string
	Attrs map[string]string
}

// Label returns the edge's label attribute.
func (e *Edge) Label() string {
	return e.Attrs["label"]
}

// Condition returns the edge's condition attribute.
func (e *Edge) Condition() string {
	return e.Attrs["condition"]
}

// Weight returns the edge's weight, defaulting to 0.
func (e *Edge) Weight() int {
	s, ok := e.Attrs["weight"]
	if !ok {
		return 0
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return v
}
