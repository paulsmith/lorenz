package llm

import (
	"encoding/json"
	"fmt"
)

// ErrorCode classifies the error.
type ErrorCode int

const (
	ErrAuthentication ErrorCode = iota
	ErrAccessDenied
	ErrNotFound
	ErrInvalidRequest
	ErrRateLimit
	ErrServer
	ErrContentFilter
	ErrContextLength
	ErrQuotaExceeded
	ErrTimeout
	ErrAborted
	ErrNetwork
	ErrStream
	ErrConfiguration
)

// Error is the single error type for all LLM client errors.
type Error struct {
	Code         ErrorCode
	Message      string
	Provider     string
	StatusCode   int
	ProviderCode string // provider-specific error code
	Retryable    bool
	RetryAfter   float64 // seconds, 0 if not set
	Raw          json.RawMessage
	Cause        error
}

func (e *Error) Error() string {
	return fmt.Sprintf("llm: %s", e.Message)
}

func (e *Error) Unwrap() error {
	return e.Cause
}

// ErrorFromStatus maps an HTTP status code and response body to an *Error.
func ErrorFromStatus(provider string, statusCode int, body []byte) *Error {
	msg := extractErrorMessage(body)

	code, retryable := classifyStatus(statusCode)

	return &Error{
		Code:       code,
		Message:    msg,
		Provider:   provider,
		StatusCode: statusCode,
		Retryable:  retryable,
		Raw:        json.RawMessage(body),
	}
}

func classifyStatus(status int) (ErrorCode, bool) {
	switch status {
	case 401:
		return ErrAuthentication, false
	case 403:
		return ErrAccessDenied, false
	case 404:
		return ErrNotFound, false
	case 400, 422:
		return ErrInvalidRequest, false
	case 413:
		return ErrContextLength, false
	case 429:
		return ErrRateLimit, true
	case 500, 502, 503, 504:
		return ErrServer, true
	case 408:
		return ErrTimeout, true
	default:
		return ErrServer, true // unknown defaults to retryable
	}
}

func extractErrorMessage(body []byte) string {
	var parsed struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &parsed); err == nil && parsed.Error.Message != "" {
		return parsed.Error.Message
	}
	return "unknown error"
}
