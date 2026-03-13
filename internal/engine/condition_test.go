package engine

import "testing"

func TestEvaluateConditionEmpty(t *testing.T) {
	ok, err := EvaluateCondition("", &Outcome{Status: StatusSuccess}, NewContext())
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("empty condition should be true")
	}
}

func TestEvaluateConditionOutcome(t *testing.T) {
	tests := []struct {
		expr   string
		status Status
		want   bool
	}{
		{"outcome=success", StatusSuccess, true},
		{"outcome=success", StatusFail, false},
		{"outcome=fail", StatusFail, true},
		{"outcome!=success", StatusFail, true},
		{"outcome!=success", StatusSuccess, false},
	}
	for _, tt := range tests {
		got, err := EvaluateCondition(tt.expr, &Outcome{Status: tt.status}, NewContext())
		if err != nil {
			t.Fatalf("%q: %v", tt.expr, err)
		}
		if got != tt.want {
			t.Fatalf("%q with status=%v: got %v, want %v", tt.expr, tt.status, got, tt.want)
		}
	}
}

func TestEvaluateConditionContext(t *testing.T) {
	ctx := NewContext()
	ctx.Set("tests_passed", "true")

	ok, err := EvaluateCondition("context.tests_passed=true", &Outcome{Status: StatusSuccess}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("want true")
	}
}

func TestEvaluateConditionAnd(t *testing.T) {
	ctx := NewContext()
	ctx.Set("tests_passed", "true")

	ok, err := EvaluateCondition("outcome=success && context.tests_passed=true",
		&Outcome{Status: StatusSuccess}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("want true")
	}

	ok, err = EvaluateCondition("outcome=success && context.tests_passed=false",
		&Outcome{Status: StatusSuccess}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("want false")
	}
}

func TestEvaluateConditionPreferredLabel(t *testing.T) {
	o := &Outcome{Status: StatusSuccess, PreferredLabel: "Fix"}
	ok, err := EvaluateCondition("preferred_label=Fix", o, NewContext())
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("want true")
	}
}

func TestEvaluateConditionMissingKey(t *testing.T) {
	ok, err := EvaluateCondition("context.missing=something", &Outcome{}, NewContext())
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("missing key should not match non-empty value")
	}
}

func TestEvaluateConditionBareKey(t *testing.T) {
	ctx := NewContext()
	ctx.Set("status", "ready")
	ok, err := EvaluateCondition("status=ready", &Outcome{}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("want true for bare key lookup")
	}
}
