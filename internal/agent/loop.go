package agent

import (
	"encoding/json"
	"hash/fnv"
)

// toolSignature identifies a specific tool invocation for loop detection.
type toolSignature struct {
	name     string
	argsHash uint64
}

func computeSignature(name string, args json.RawMessage) toolSignature {
	h := fnv.New64a()
	h.Write(args)
	return toolSignature{name: name, argsHash: h.Sum64()}
}

// extractSignatures pulls tool call signatures from the last windowSize
// assistant turns in history.
func extractSignatures(history []Turn, windowSize int) []toolSignature {
	var sigs []toolSignature
	count := 0
	for i := len(history) - 1; i >= 0 && count < windowSize; i-- {
		turn := history[i]
		if turn.Kind != TurnAssistant || len(turn.ToolCalls) == 0 {
			continue
		}
		count++
		for j := len(turn.ToolCalls) - 1; j >= 0; j-- {
			tc := turn.ToolCalls[j]
			sigs = append([]toolSignature{computeSignature(tc.Name, tc.Arguments)}, sigs...)
		}
	}
	return sigs
}

// detectSignatureLoop checks for repeating patterns of length 1, 2, or 3
// in the last windowSize tool call signatures.
func detectSignatureLoop(history []Turn, windowSize int) bool {
	sigs := extractSignatures(history, windowSize)
	if len(sigs) < 3 {
		return false
	}

	for patternLen := 1; patternLen <= 3; patternLen++ {
		if checkRepeatingPattern(sigs, patternLen) {
			return true
		}
	}
	return false
}

// checkRepeatingPattern checks whether the signatures end with the same
// pattern repeated at least 3 times.
func checkRepeatingPattern(sigs []toolSignature, patternLen int) bool {
	needed := patternLen * 3
	if len(sigs) < needed {
		return false
	}

	tail := sigs[len(sigs)-needed:]
	pattern := tail[:patternLen]

	for rep := 1; rep < 3; rep++ {
		offset := rep * patternLen
		for i := range patternLen {
			if tail[offset+i] != pattern[i] {
				return false
			}
		}
	}
	return true
}

// detectConsecutiveErrors checks whether the last limit tool results
// are all errors.
func detectConsecutiveErrors(history []Turn, limit int) bool {
	errorCount := 0
	for i := len(history) - 1; i >= 0; i-- {
		turn := history[i]
		if turn.Kind != TurnToolResults {
			continue
		}
		for _, r := range turn.Results {
			if !r.IsError {
				return false
			}
			errorCount++
			if errorCount >= limit {
				return true
			}
		}
	}
	return false
}
