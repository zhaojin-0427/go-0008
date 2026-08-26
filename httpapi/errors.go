package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"water-pipeline-isolation-verification/domain"
)

type problem struct {
	ErrorCode string `json:"error_code"`
}

func writeDomainError(response http.ResponseWriter, err error) {
	status, code := domainErrorStatus(err)
	writeProblem(response, status, code)
}

func domainErrorStatus(err error) (int, string) {
	var domainError *domain.Error
	if !errors.As(err, &domainError) {
		return http.StatusInternalServerError, "internal_error"
	}
	status := http.StatusUnprocessableEntity
	switch domainError.Code {
	case domain.CodeNotFound:
		status = http.StatusNotFound
	case domain.CodeConflict, domain.CodeStaleRevision, domain.CodeStaleStream, domain.CodeInvalidStage:
		status = http.StatusConflict
	case domain.CodeIdempotency:
		status = http.StatusConflict
	case domain.CodePrecondition, domain.CodeLockMismatch:
		status = http.StatusPreconditionFailed
	case domain.CodeTerminalLocked:
		status = http.StatusLocked
	case domain.CodeUnavailable:
		status = http.StatusServiceUnavailable
	}
	return status, string(domainError.Code)
}

func writeProblem(response http.ResponseWriter, status int, code string) {
	writeJSON(response, status, problem{ErrorCode: code})
}

func writeJSON(response http.ResponseWriter, status int, body any) {
	response.Header().Set("Content-Type", "application/json; charset=utf-8")
	response.WriteHeader(status)
	_ = json.NewEncoder(response).Encode(body)
}

func contextWithTimeout(request *http.Request, timeout time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(request.Context(), timeout)
}
