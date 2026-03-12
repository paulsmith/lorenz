package agent

import (
	"fmt"
	"strings"
)

type truncateMode int

const (
	modeHeadTail truncateMode = iota
	modeTail
)

// Default character limits per tool.
var defaultCharLimits = map[string]int{
	"read_file":  50000,
	"shell":      30000,
	"grep":       20000,
	"glob":       20000,
	"edit_file":  10000,
	"write_file": 1000,
}

// Default truncation modes per tool.
var defaultCharModes = map[string]truncateMode{
	"read_file":  modeHeadTail,
	"shell":      modeHeadTail,
	"grep":       modeTail,
	"glob":       modeTail,
	"edit_file":  modeTail,
	"write_file": modeTail,
}

// Default line limits per tool (0 means no line limit).
var defaultLineLimits = map[string]int{
	"shell": 256,
	"grep":  200,
	"glob":  500,
}

const defaultFallbackCharLimit = 30000

// truncateToolOutput applies character then line truncation for a tool's output.
func truncateToolOutput(output, toolName string, customLimits map[string]int) string {
	charLimit := defaultFallbackCharLimit
	if lim, ok := defaultCharLimits[toolName]; ok {
		charLimit = lim
	}
	if customLimits != nil {
		if lim, ok := customLimits[toolName]; ok {
			charLimit = lim
		}
	}

	mode := modeHeadTail
	if m, ok := defaultCharModes[toolName]; ok {
		mode = m
	}

	result := truncateChars(output, charLimit, mode)

	if lineLimit, ok := defaultLineLimits[toolName]; ok && lineLimit > 0 {
		result = truncateLines(result, lineLimit)
	}

	return result
}

func truncateChars(output string, maxChars int, mode truncateMode) string {
	if len(output) <= maxChars {
		return output
	}

	removed := len(output) - maxChars

	switch mode {
	case modeHeadTail:
		half := maxChars / 2
		return output[:half] +
			fmt.Sprintf("\n\n[WARNING: Output truncated. %d characters removed from middle.]\n\n", removed) +
			output[len(output)-half:]
	case modeTail:
		return fmt.Sprintf("[WARNING: Output truncated. First %d characters removed.]\n\n", removed) +
			output[len(output)-maxChars:]
	default:
		return output
	}
}

func truncateLines(output string, maxLines int) string {
	lines := strings.Split(output, "\n")
	if len(lines) <= maxLines {
		return output
	}

	headCount := maxLines / 2
	tailCount := maxLines - headCount
	omitted := len(lines) - headCount - tailCount

	return strings.Join(lines[:headCount], "\n") +
		fmt.Sprintf("\n[... %d lines omitted ...]\n", omitted) +
		strings.Join(lines[len(lines)-tailCount:], "\n")
}
