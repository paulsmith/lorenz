package dot

import "testing"

func TestNodeLabelFallback(t *testing.T) {
	n := &Node{ID: "my_node", Attrs: map[string]string{}}
	if got := n.Label(); got != "my_node" {
		t.Fatalf("got %q, want %q", got, "my_node")
	}
	n.Attrs["label"] = "My Node"
	if got := n.Label(); got != "My Node" {
		t.Fatalf("got %q, want %q", got, "My Node")
	}
}

func TestNodeShapeDefault(t *testing.T) {
	n := &Node{ID: "x", Attrs: map[string]string{}}
	if got := n.Shape(); got != "box" {
		t.Fatalf("got %q, want %q", got, "box")
	}
	n.Attrs["shape"] = "diamond"
	if got := n.Shape(); got != "diamond" {
		t.Fatalf("got %q, want %q", got, "diamond")
	}
}

func TestNodeBoolAttr(t *testing.T) {
	n := &Node{ID: "x", Attrs: map[string]string{"goal_gate": "true"}}
	if !n.BoolAttr("goal_gate") {
		t.Fatal("want true")
	}
	if n.BoolAttr("missing") {
		t.Fatal("want false for missing")
	}
}

func TestNodeIntAttr(t *testing.T) {
	n := &Node{ID: "x", Attrs: map[string]string{"max_retries": "3"}}
	if got := n.IntAttr("max_retries", 0); got != 3 {
		t.Fatalf("got %d, want 3", got)
	}
	if got := n.IntAttr("missing", 42); got != 42 {
		t.Fatalf("got %d, want 42", got)
	}
}

func TestEdgeWeight(t *testing.T) {
	e := &Edge{From: "a", To: "b", Attrs: map[string]string{"weight": "5"}}
	if got := e.Weight(); got != 5 {
		t.Fatalf("got %d, want 5", got)
	}
	e2 := &Edge{From: "a", To: "b", Attrs: map[string]string{}}
	if got := e2.Weight(); got != 0 {
		t.Fatalf("got %d, want 0", got)
	}
}

func TestGraphOutgoingEdges(t *testing.T) {
	g := &Graph{
		Edges: []*Edge{
			{From: "a", To: "b", Attrs: map[string]string{}},
			{From: "a", To: "c", Attrs: map[string]string{}},
			{From: "b", To: "c", Attrs: map[string]string{}},
		},
	}
	edges := g.OutgoingEdges("a")
	if len(edges) != 2 {
		t.Fatalf("got %d edges, want 2", len(edges))
	}
}

func TestGraphGoal(t *testing.T) {
	g := &Graph{Attrs: map[string]string{"goal": "Build X"}}
	if got := g.Goal(); got != "Build X" {
		t.Fatalf("got %q, want %q", got, "Build X")
	}
}
