package engine

import "strings"

// EvaluateCondition evaluates a condition expression against an outcome and context.
// Empty conditions are always true.
func EvaluateCondition(expr string, outcome *Outcome, ctx *Context) (bool, error) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return true, nil
	}

	clauses := strings.Split(expr, "&&")
	for _, clause := range clauses {
		clause = strings.TrimSpace(clause)
		if clause == "" {
			continue
		}
		ok, err := evaluateClause(clause, outcome, ctx)
		if err != nil {
			return false, err
		}
		if !ok {
			return false, nil
		}
	}
	return true, nil
}

func evaluateClause(clause string, outcome *Outcome, ctx *Context) (bool, error) {
	if idx := strings.Index(clause, "!="); idx >= 0 {
		key := strings.TrimSpace(clause[:idx])
		val := strings.TrimSpace(clause[idx+2:])
		resolved := resolveKey(key, outcome, ctx)
		return resolved != val, nil
	}
	if idx := strings.Index(clause, "="); idx >= 0 {
		key := strings.TrimSpace(clause[:idx])
		val := strings.TrimSpace(clause[idx+1:])
		resolved := resolveKey(key, outcome, ctx)
		return resolved == val, nil
	}
	// bare key — truthy check
	resolved := resolveKey(strings.TrimSpace(clause), outcome, ctx)
	return resolved != "" && resolved != "false" && resolved != "0", nil
}

func resolveKey(key string, outcome *Outcome, ctx *Context) string {
	switch key {
	case "outcome":
		return outcome.Status.String()
	case "preferred_label":
		return outcome.PreferredLabel
	}
	if strings.HasPrefix(key, "context.") {
		stripped := key[len("context."):]
		if v, ok := ctx.Get(stripped); ok {
			return v
		}
		if v, ok := ctx.Get(key); ok {
			return v
		}
		return ""
	}
	// bare key — direct context lookup
	if v, ok := ctx.Get(key); ok {
		return v
	}
	return ""
}
