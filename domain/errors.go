package domain

import "fmt"

// ErrorCode is a stable, machine-readable domain failure code.
type ErrorCode string

const (
	CodeInvalidInput   ErrorCode = "invalid_input"
	CodeInvalidStage   ErrorCode = "invalid_stage"
	CodeStaleRevision  ErrorCode = "stale_revision"
	CodeStaleStream    ErrorCode = "stale_stream_version"
	CodeNotFound       ErrorCode = "not_found"
	CodeConflict       ErrorCode = "conflict"
	CodeCalibration    ErrorCode = "invalid_calibration"
	CodeFutureMeasure  ErrorCode = "future_measurement"
	CodePrecondition   ErrorCode = "precondition_failed"
	CodeIdempotency    ErrorCode = "idempotency_conflict"
	CodeLockMismatch   ErrorCode = "lock_mismatch"
	CodeTerminalLocked ErrorCode = "terminal_locked"
	CodeUnavailable    ErrorCode = "unavailable"
)

// Error carries a stable code while retaining a useful operator message.
type Error struct {
	Code    ErrorCode
	Message string
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// NewError constructs a coded domain error.
func NewError(code ErrorCode, message string) error {
	return &Error{Code: code, Message: message}
}

// ErrorCodeOf returns the stable code of a domain error.
func ErrorCodeOf(err error) ErrorCode {
	if coded, ok := err.(*Error); ok {
		return coded.Code
	}
	return CodeUnavailable
}
