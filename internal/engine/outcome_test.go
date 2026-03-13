package engine

import (
	"encoding/json"
	"testing"
)

func TestStatusString(t *testing.T) {
	tests := []struct {
		s    Status
		want string
	}{
		{StatusSuccess, "success"},
		{StatusFail, "fail"},
		{StatusPartialSuccess, "partial_success"},
		{StatusRetry, "retry"},
		{StatusSkipped, "skipped"},
	}
	for _, tt := range tests {
		if got := tt.s.String(); got != tt.want {
			t.Errorf("Status(%d).String() = %q, want %q", tt.s, got, tt.want)
		}
	}
}

func TestOutcomeJSON(t *testing.T) {
	o := &Outcome{
		Status:         StatusSuccess,
		PreferredLabel: "next",
		ContextUpdates: map[string]string{"last_stage": "plan"},
		Notes:          "done",
	}
	data, err := json.Marshal(o.StatusFile())
	if err != nil {
		t.Fatal(err)
	}
	var sf statusFile
	if err := json.Unmarshal(data, &sf); err != nil {
		t.Fatal(err)
	}
	if sf.Outcome != "success" {
		t.Fatalf("outcome = %q", sf.Outcome)
	}
	if sf.PreferredNextLabel != "next" {
		t.Fatalf("preferred = %q", sf.PreferredNextLabel)
	}
}
