package llm

import (
	"bufio"
	"context"
	"io"
	"iter"
	"strings"
)

// SSEEvent represents a single server-sent event.
type SSEEvent struct {
	Event string // event type (from "event:" line)
	Data  string // payload (from "data:" lines, joined by newlines)
	Err   error  // non-nil if the underlying reader returned an error
}

// ParseSSE reads from r and yields SSE events.
// Handles event/data lines, multi-line data, comment lines, and blank line delimiters.
func ParseSSE(ctx context.Context, r io.Reader) iter.Seq[SSEEvent] {
	return func(yield func(SSEEvent) bool) {
		scanner := bufio.NewScanner(r)
		var event SSEEvent
		var hasData bool

		for scanner.Scan() {
			if ctx.Err() != nil {
				return
			}

			line := scanner.Text()

			// Blank line = event boundary
			if line == "" {
				if hasData {
					if !yield(event) {
						return
					}
				}
				event = SSEEvent{}
				hasData = false
				continue
			}

			// Comment line
			if strings.HasPrefix(line, ":") {
				continue
			}

			field, value, _ := strings.Cut(line, ":")
			value = strings.TrimPrefix(value, " ") // SSE spec: strip single leading space

			switch field {
			case "event":
				event.Event = value
			case "data":
				if hasData && event.Data != "" {
					event.Data += "\n"
				}
				event.Data += value
				hasData = true
			case "retry":
				// Ignored — reconnection is not our concern
			}
		}

		// Handle case where stream ends without trailing blank line
		if hasData {
			if !yield(event) {
				return
			}
		}

		// Surface scanner errors (I/O errors, buffer overflow)
		if err := scanner.Err(); err != nil {
			yield(SSEEvent{Err: err})
		}
	}
}
