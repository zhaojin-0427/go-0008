package httpapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"water-pipeline-isolation-verification/domain"
	"water-pipeline-isolation-verification/workflow"
)

func decodeBody(response http.ResponseWriter, request *http.Request, target any) ([]byte, error) {
	request.Body = http.MaxBytesReader(response, request.Body, 1<<20)
	raw, err := io.ReadAll(request.Body)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(target); err != nil {
		return nil, err
	}
	if err = decoder.Decode(&struct{}{}); err != io.EOF {
		return nil, fmt.Errorf("multiple JSON values")
	}
	return raw, nil
}

func expectedRevision(request *http.Request) (uint64, error) {
	raw := strings.TrimSpace(request.Header.Get("If-Match"))
	if raw == "" {
		return 0, domain.NewError(domain.CodePrecondition, "If-Match is required")
	}
	raw = strings.Trim(raw, "\"")
	value, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || value == 0 {
		return 0, domain.NewError(domain.CodePrecondition, "If-Match is invalid")
	}
	return value, nil
}

func actorAndKey(request *http.Request) (string, string, error) {
	actor := strings.TrimSpace(request.Header.Get("X-Actor"))
	key := strings.TrimSpace(request.Header.Get("Idempotency-Key"))
	if actor == "" || key == "" {
		return "", "", domain.NewError(domain.CodeInvalidInput, "X-Actor and Idempotency-Key are required")
	}
	return actor, key, nil
}

func requestDigest(raw []byte) string {
	var value any
	if len(bytes.TrimSpace(raw)) == 0 {
		value = struct{}{}
	} else if json.Unmarshal(raw, &value) != nil {
		value = string(raw)
	}
	canonical, _ := json.Marshal(value)
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:])
}

type mutationOutcome struct {
	status int
	body   any
	etag   uint64
}

func (api *API) mutate(response http.ResponseWriter, request *http.Request, raw []byte, action func(string, string) (mutationOutcome, error)) {
	actor, key, err := actorAndKey(request)
	if err != nil {
		writeDomainError(response, err)
		return
	}
	record := workflow.IdempotencyRecord{Actor: actor, Method: request.Method, Path: request.URL.EscapedPath(), Key: key, RequestDigest: requestDigest(raw)}
	api.idempotencyMu.Lock()
	defer api.idempotencyMu.Unlock()
	existing, claimErr := api.service.IdempotencyClaim(request.Context(), record)
	durable := claimErr == nil
	if claimErr != nil && domain.ErrorCodeOf(claimErr) != domain.CodeUnavailable {
		writeDomainError(response, claimErr)
		return
	}
	if existing != nil {
		response.Header().Set("Idempotency-Replayed", "true")
		response.Header().Set("Content-Type", "application/json; charset=utf-8")
		response.WriteHeader(existing.ResponseStatus)
		_, _ = response.Write(existing.ResponseBody)
		return
	}
	outcome, actionErr := action(actor, key)
	if actionErr != nil {
		outcome.status, _ = domainErrorStatus(actionErr)
		_, code := domainErrorStatus(actionErr)
		outcome.body = problem{ErrorCode: code}
	}
	body, marshalErr := json.Marshal(outcome.body)
	if marshalErr != nil {
		if durable {
			_ = api.service.IdempotencyAbandon(request.Context(), record)
		}
		writeProblem(response, http.StatusInternalServerError, "internal_error")
		return
	}
	body = append(body, '\n')
	if durable && actionErr == nil {
		record.ResponseStatus = outcome.status
		record.ResponseBody = body
		if err = api.service.IdempotencyComplete(request.Context(), record); err != nil {
			writeDomainError(response, err)
			return
		}
	}
	if outcome.etag > 0 {
		response.Header().Set("ETag", fmt.Sprintf("\"%d\"", outcome.etag))
	}
	response.Header().Set("Content-Type", "application/json; charset=utf-8")
	response.WriteHeader(outcome.status)
	_, _ = response.Write(body)
}
