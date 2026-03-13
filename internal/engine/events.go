package engine

import "time"

// EngineEventKind identifies the type of engine event.
type EngineEventKind int

const (
	EventPipelineStarted EngineEventKind = iota
	EventPipelineCompleted
	EventPipelineFailed
	EventStageStarted
	EventStageCompleted
	EventStageFailed
)

// EngineEvent is an event emitted during pipeline execution.
type EngineEvent struct {
	Kind      EngineEventKind
	Timestamp time.Time
	NodeID    string
	Data      EngineEventData
}

// EngineEventData carries event-specific fields.
type EngineEventData struct {
	PipelineName string
	Duration     time.Duration
	Error        string
	Outcome      *Outcome
}

// EventEmitter sends engine events to a consumer.
type EventEmitter interface {
	Emit(event EngineEvent)
}

// channelEmitter sends events to a buffered channel.
type channelEmitter struct {
	ch chan<- EngineEvent
}

func (e *channelEmitter) Emit(event EngineEvent) {
	event.Timestamp = time.Now()
	select {
	case e.ch <- event:
	default:
		// drop if full — avoids blocking the engine
	}
}

// noopEmitter discards events (for testing).
type noopEmitter struct{}

func (e *noopEmitter) Emit(_ EngineEvent) {}
