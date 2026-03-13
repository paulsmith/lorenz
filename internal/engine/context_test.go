package engine

import (
	"sync"
	"testing"
)

func TestContextSetGet(t *testing.T) {
	c := NewContext()
	c.Set("key", "value")
	v, ok := c.Get("key")
	if !ok || v != "value" {
		t.Fatalf("got (%q, %v), want (value, true)", v, ok)
	}
}

func TestContextGetMissing(t *testing.T) {
	c := NewContext()
	_, ok := c.Get("missing")
	if ok {
		t.Fatal("want ok=false for missing key")
	}
}

func TestContextGetDefault(t *testing.T) {
	c := NewContext()
	if got := c.GetDefault("missing", "fallback"); got != "fallback" {
		t.Fatalf("got %q, want fallback", got)
	}
	c.Set("key", "val")
	if got := c.GetDefault("key", "fallback"); got != "val" {
		t.Fatalf("got %q, want val", got)
	}
}

func TestContextSnapshot(t *testing.T) {
	c := NewContext()
	c.Set("a", "1")
	c.Set("b", "2")
	snap := c.Snapshot()
	if len(snap) != 2 || snap["a"] != "1" || snap["b"] != "2" {
		t.Fatalf("snapshot = %v", snap)
	}
	// mutating snapshot doesn't affect context
	snap["c"] = "3"
	if _, ok := c.Get("c"); ok {
		t.Fatal("snapshot mutation leaked")
	}
}

func TestContextApplyUpdates(t *testing.T) {
	c := NewContext()
	c.Set("a", "1")
	c.ApplyUpdates(map[string]string{"a": "2", "b": "3"})
	if v, _ := c.Get("a"); v != "2" {
		t.Fatalf("a = %q, want 2", v)
	}
	if v, _ := c.Get("b"); v != "3" {
		t.Fatalf("b = %q, want 3", v)
	}
}

func TestContextConcurrency(t *testing.T) {
	c := NewContext()
	var wg sync.WaitGroup
	for i := range 100 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			key := "key"
			c.Set(key, "val")
			c.Get(key)
			c.Snapshot()
		}(i)
	}
	wg.Wait()
}
