package agent

import (
	"testing"
)

func TestSteeringQueueDrain(t *testing.T) {
	sq := newSteeringQueue()
	sq.push("msg1")
	sq.push("msg2")

	drained := sq.drain()
	if len(drained) != 2 {
		t.Fatalf("got %d messages, want 2", len(drained))
	}
	if drained[0] != "msg1" || drained[1] != "msg2" {
		t.Fatalf("got %v", drained)
	}

	// Drain again should be empty
	drained = sq.drain()
	if len(drained) != 0 {
		t.Fatalf("expected empty after drain, got %d", len(drained))
	}
}

func TestSteeringQueueEmpty(t *testing.T) {
	sq := newSteeringQueue()
	drained := sq.drain()
	if len(drained) != 0 {
		t.Fatalf("expected empty, got %d", len(drained))
	}
}

func TestSteeringQueueConcurrent(t *testing.T) {
	sq := newSteeringQueue()
	done := make(chan struct{})

	go func() {
		for i := range 100 {
			sq.push(string(rune('a' + i%26)))
		}
		close(done)
	}()

	var total int
	for {
		drained := sq.drain()
		total += len(drained)
		select {
		case <-done:
			total += len(sq.drain())
			if total != 100 {
				t.Fatalf("got %d total messages, want 100", total)
			}
			return
		default:
		}
	}
}
