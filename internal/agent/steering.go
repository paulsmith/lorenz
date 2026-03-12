package agent

import "sync"

// steeringQueue is a thread-safe queue for steering and follow-up messages.
type steeringQueue struct {
	mu   sync.Mutex
	msgs []string
}

func newSteeringQueue() *steeringQueue {
	return &steeringQueue{}
}

// push appends a message to the queue. Safe for concurrent use.
func (q *steeringQueue) push(msg string) {
	q.mu.Lock()
	q.msgs = append(q.msgs, msg)
	q.mu.Unlock()
}

// drain removes and returns all queued messages. Safe for concurrent use.
func (q *steeringQueue) drain() []string {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.msgs) == 0 {
		return nil
	}
	msgs := q.msgs
	q.msgs = nil
	return msgs
}
