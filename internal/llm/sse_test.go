package llm

import (
	"context"
	"io"
	"strings"
	"testing"
)

func collectSSE(t *testing.T, input string) []SSEEvent {
	t.Helper()
	var events []SSEEvent
	for event := range ParseSSE(context.Background(), strings.NewReader(input)) {
		events = append(events, event)
	}
	return events
}

func TestParseSSEBasic(t *testing.T) {
	input := "event: message_start\ndata: {\"type\":\"message_start\"}\n\n"
	events := collectSSE(t, input)
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1", len(events))
	}
	if events[0].Event != "message_start" {
		t.Fatalf("got event %q", events[0].Event)
	}
	if events[0].Data != `{"type":"message_start"}` {
		t.Fatalf("got data %q", events[0].Data)
	}
}

func TestParseSSEMultipleEvents(t *testing.T) {
	input := "event: a\ndata: 1\n\nevent: b\ndata: 2\n\n"
	events := collectSSE(t, input)
	if len(events) != 2 {
		t.Fatalf("got %d events", len(events))
	}
	if events[0].Event != "a" || events[0].Data != "1" {
		t.Fatalf("event 0: %+v", events[0])
	}
	if events[1].Event != "b" || events[1].Data != "2" {
		t.Fatalf("event 1: %+v", events[1])
	}
}

func TestParseSSEMultiLineData(t *testing.T) {
	input := "event: x\ndata: line1\ndata: line2\n\n"
	events := collectSSE(t, input)
	if len(events) != 1 {
		t.Fatalf("got %d events", len(events))
	}
	if events[0].Data != "line1\nline2" {
		t.Fatalf("got data %q", events[0].Data)
	}
}

func TestParseSSECommentIgnored(t *testing.T) {
	input := ": comment\nevent: x\ndata: y\n\n"
	events := collectSSE(t, input)
	if len(events) != 1 {
		t.Fatalf("got %d events", len(events))
	}
	if events[0].Event != "x" {
		t.Fatalf("got event %q", events[0].Event)
	}
}

func TestParseSSEDataOnly(t *testing.T) {
	input := "data: hello\n\n"
	events := collectSSE(t, input)
	if len(events) != 1 {
		t.Fatalf("got %d events", len(events))
	}
	if events[0].Event != "" {
		t.Fatalf("got event %q, want empty", events[0].Event)
	}
	if events[0].Data != "hello" {
		t.Fatalf("got data %q", events[0].Data)
	}
}

func TestParseSSECancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var events []SSEEvent
	for event := range ParseSSE(ctx, strings.NewReader("event: x\ndata: y\n\n")) {
		events = append(events, event)
	}
	// Should produce zero or partial events when context is cancelled
	// (exact behavior depends on timing, just verify no panic)
}

func TestParseSSEEmptyLines(t *testing.T) {
	input := "\n\nevent: x\ndata: y\n\n\n\n"
	events := collectSSE(t, input)
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1", len(events))
	}
}

func TestParseSSEReaderError(t *testing.T) {
	r := &errorAfterReader{
		data: "event: x\ndata: y\n\n",
		err:  io.ErrUnexpectedEOF,
	}
	var events []SSEEvent
	for event := range ParseSSE(context.Background(), r) {
		events = append(events, event)
	}
	// Should get the valid event plus an error event
	if len(events) < 1 {
		t.Fatal("expected at least one event")
	}
	// Last event should carry the error
	last := events[len(events)-1]
	if last.Err == nil {
		t.Fatal("expected error on last SSE event")
	}
	if last.Err != io.ErrUnexpectedEOF {
		t.Fatalf("got err %v, want io.ErrUnexpectedEOF", last.Err)
	}
}

// errorAfterReader returns data, then an error on subsequent reads.
type errorAfterReader struct {
	data string
	err  error
	done bool
}

func (r *errorAfterReader) Read(p []byte) (int, error) {
	if r.done {
		return 0, r.err
	}
	n := copy(p, r.data)
	r.data = r.data[n:]
	if len(r.data) == 0 {
		r.done = true
	}
	return n, nil
}
