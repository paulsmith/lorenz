package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Status represents the outcome of a node execution.
type Status int

const (
	StatusSuccess Status = iota
	StatusFail
	StatusPartialSuccess
	StatusRetry
	StatusSkipped
)

// String returns the lowercase string representation.
func (s Status) String() string {
	switch s {
	case StatusSuccess:
		return "success"
	case StatusFail:
		return "fail"
	case StatusPartialSuccess:
		return "partial_success"
	case StatusRetry:
		return "retry"
	case StatusSkipped:
		return "skipped"
	default:
		return "unknown"
	}
}

// Outcome is the result of executing a node handler.
type Outcome struct {
	Status           Status
	PreferredLabel   string
	SuggestedNextIDs []string
	ContextUpdates   map[string]string
	Notes            string
	FailureReason    string
}

// statusFile is the JSON representation written to status.json.
type statusFile struct {
	Outcome            string            `json:"outcome"`
	PreferredNextLabel string            `json:"preferred_next_label,omitempty"`
	SuggestedNextIDs   []string          `json:"suggested_next_ids,omitempty"`
	ContextUpdates     map[string]string `json:"context_updates,omitempty"`
	Notes              string            `json:"notes,omitempty"`
}

// StatusFile returns the serializable form of the outcome.
func (o *Outcome) StatusFile() statusFile {
	return statusFile{
		Outcome:            o.Status.String(),
		PreferredNextLabel: o.PreferredLabel,
		SuggestedNextIDs:   o.SuggestedNextIDs,
		ContextUpdates:     o.ContextUpdates,
		Notes:              o.Notes,
	}
}

// writeStatusFile writes the outcome to status.json in the given directory.
func writeStatusFile(dir string, o *Outcome) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(o.StatusFile(), "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "status.json"), data, 0o644)
}
