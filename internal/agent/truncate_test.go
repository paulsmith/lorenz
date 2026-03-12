package agent

import (
	"strings"
	"testing"
)

func TestTruncateCharsNoOp(t *testing.T) {
	input := "short output"
	got := truncateChars(input, 100, modeHeadTail)
	if got != input {
		t.Fatalf("expected no truncation, got %q", got)
	}
}

func TestTruncateCharsHeadTail(t *testing.T) {
	input := strings.Repeat("a", 100)
	got := truncateChars(input, 40, modeHeadTail)
	if len(got) > 200 { // 40 chars content + warning message
		t.Fatalf("truncated output too long: %d chars", len(got))
	}
	if !strings.Contains(got, "[WARNING: Output truncated.") {
		t.Fatal("missing truncation warning")
	}
	if !strings.HasPrefix(got, "aaaaa") {
		t.Fatal("missing head content")
	}
	if !strings.HasSuffix(got, "aaaaa") {
		t.Fatal("missing tail content")
	}
	if !strings.Contains(got, "60 characters removed from middle") {
		t.Fatal("missing character count in warning")
	}
}

func TestTruncateCharsTail(t *testing.T) {
	input := "HEAD" + strings.Repeat("x", 96)
	got := truncateChars(input, 40, modeTail)
	if !strings.Contains(got, "[WARNING: Output truncated.") {
		t.Fatal("missing truncation warning")
	}
	// Should not start with HEAD — head was truncated
	if strings.Contains(got[:10], "HEAD") {
		t.Fatal("head content should be removed in tail mode")
	}
}

func TestTruncateCharsExactBoundary(t *testing.T) {
	input := strings.Repeat("b", 50)
	got := truncateChars(input, 50, modeHeadTail)
	if got != input {
		t.Fatal("exact boundary should not truncate")
	}
}

func TestTruncateLinesNoOp(t *testing.T) {
	input := "line1\nline2\nline3"
	got := truncateLines(input, 10)
	if got != input {
		t.Fatalf("expected no truncation, got %q", got)
	}
}

func TestTruncateLinesHeadTail(t *testing.T) {
	lines := make([]string, 100)
	for i := range lines {
		lines[i] = strings.Repeat("x", 5)
	}
	input := strings.Join(lines, "\n")
	got := truncateLines(input, 10)

	if !strings.Contains(got, "lines omitted") {
		t.Fatal("missing omitted marker")
	}
	if !strings.Contains(got, "90 lines omitted") {
		t.Fatalf("wrong omitted count in: %s", got)
	}
}

func TestTruncateToolOutput(t *testing.T) {
	// 60K chars should be truncated for read_file (50K limit)
	input := strings.Repeat("a", 60000)
	got := truncateToolOutput(input, "read_file", nil)
	if len(got) > 55000 { // 50K + warning overhead
		t.Fatalf("output too long after truncation: %d", len(got))
	}
	if !strings.Contains(got, "[WARNING:") {
		t.Fatal("missing truncation warning")
	}
}

func TestTruncateToolOutputCustomLimit(t *testing.T) {
	input := strings.Repeat("a", 200)
	limits := map[string]int{"read_file": 50}
	got := truncateToolOutput(input, "read_file", limits)
	if !strings.Contains(got, "[WARNING:") {
		t.Fatal("custom limit not applied")
	}
}

func TestTruncateToolOutputUnknownToolUsesDefault(t *testing.T) {
	input := strings.Repeat("a", 60000)
	got := truncateToolOutput(input, "unknown_tool", nil)
	if !strings.Contains(got, "[WARNING:") {
		t.Fatal("unknown tool should still truncate large output")
	}
}
