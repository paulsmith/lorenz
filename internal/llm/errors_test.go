package llm

import (
	"errors"
	"testing"
)

func TestErrorFromStatus(t *testing.T) {
	tests := []struct {
		status    int
		wantCode  ErrorCode
		wantRetry bool
	}{
		{401, ErrAuthentication, false},
		{403, ErrAccessDenied, false},
		{404, ErrNotFound, false},
		{400, ErrInvalidRequest, false},
		{422, ErrInvalidRequest, false},
		{413, ErrContextLength, false},
		{429, ErrRateLimit, true},
		{500, ErrServer, true},
		{502, ErrServer, true},
		{503, ErrServer, true},
		{504, ErrServer, true},
		{418, ErrServer, true}, // unknown defaults to retryable
	}
	for _, tt := range tests {
		e := ErrorFromStatus("anthropic", tt.status, []byte(`{"error":{"message":"test"}}`))
		if e.Code != tt.wantCode {
			t.Errorf("status %d: got code %v, want %v", tt.status, e.Code, tt.wantCode)
		}
		if e.Retryable != tt.wantRetry {
			t.Errorf("status %d: got retryable %v, want %v", tt.status, e.Retryable, tt.wantRetry)
		}
		if e.Provider != "anthropic" {
			t.Errorf("status %d: got provider %q", tt.status, e.Provider)
		}
	}
}

func TestErrorImplementsError(t *testing.T) {
	e := &Error{Code: ErrRateLimit, Message: "slow down"}
	var err error = e
	if err.Error() != "llm: slow down" {
		t.Fatalf("got %q", err.Error())
	}
}

func TestErrorUnwrap(t *testing.T) {
	cause := errors.New("connection reset")
	e := &Error{Code: ErrNetwork, Message: "failed", Cause: cause}
	if !errors.Is(e, cause) {
		t.Fatal("Unwrap should return cause")
	}
}

func TestErrorsAs(t *testing.T) {
	e := &Error{Code: ErrRateLimit, Message: "slow down"}
	var target *Error
	if !errors.As(e, &target) {
		t.Fatal("errors.As should match *Error")
	}
	if target.Code != ErrRateLimit {
		t.Fatalf("got code %v", target.Code)
	}
}
