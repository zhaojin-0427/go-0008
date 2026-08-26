package httpapi

import (
	"net/http"
	"strconv"

	"water-pipeline-isolation-verification/domain"
)

func (api *API) listAudit(response http.ResponseWriter, request *http.Request) {
	after, err := parseUnsigned(request.URL.Query().Get("after"), 0)
	if err != nil {
		writeProblem(response, http.StatusUnprocessableEntity, string(domain.CodeInvalidInput))
		return
	}
	limit, err := parseLimit(request.URL.Query().Get("limit"))
	if err != nil {
		writeProblem(response, http.StatusUnprocessableEntity, string(domain.CodeInvalidInput))
		return
	}
	events, err := api.service.AuditEvents(request.Context(), request.PathValue("id"), after, limit)
	if err != nil {
		writeDomainError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"events": events})
}

func (api *API) verifyAudit(response http.ResponseWriter, request *http.Request) {
	verification, err := api.service.VerifyAudit(request.Context(), request.PathValue("id"))
	if err != nil {
		writeDomainError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, verification)
}

func parseUnsigned(raw string, fallback uint64) (uint64, error) {
	if raw == "" {
		return fallback, nil
	}
	return strconv.ParseUint(raw, 10, 64)
}

func parseLimit(raw string) (int, error) {
	if raw == "" {
		return 50, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 1 || value > 200 {
		return 0, domain.NewError(domain.CodeInvalidInput, "limit must be from 1 to 200")
	}
	return value, nil
}
