package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"water-pipeline-isolation-verification/domain"
	"water-pipeline-isolation-verification/httpapi"
	"water-pipeline-isolation-verification/workflow"
)

type fixedClock struct{}

func (fixedClock) Now() time.Time {
	return time.Date(2026, 8, 20, 1, 2, 3, 0, time.UTC)
}

type fixedIDs struct{}

func (fixedIDs) NewID(string) (string, error) { return "work-http", nil }

type readyCheck struct{ err error }

func (check readyCheck) Ready(context.Context) error { return check.err }

func handler(t *testing.T, readiness workflow.Readiness) http.Handler {
	t.Helper()
	service, err := workflow.NewService(workflow.NewMemoryRepository(), fixedClock{}, fixedIDs{})
	if err != nil {
		t.Fatal(err)
	}
	handler, err := httpapi.New(service, readiness)
	if err != nil {
		t.Fatal(err)
	}
	return handler
}

func TestHealthAndEmbeddedSiteAreReachable(t *testing.T) {
	server := handler(t, readyCheck{})
	for _, test := range []struct {
		path       string
		wantStatus int
		wantBody   string
	}{
		{"/healthz", http.StatusOK, "alive"},
		{"/", http.StatusOK, "fetch('/api/works/'"},
	} {
		t.Run(test.path, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, test.path, nil)
			response := httptest.NewRecorder()
			server.ServeHTTP(response, request)
			if response.Code != test.wantStatus || !strings.Contains(response.Body.String(), test.wantBody) {
				t.Fatalf("status %d body %q", response.Code, response.Body.String())
			}
		})
	}
}

func TestReadinessFailsClosedWithRetryAdvice(t *testing.T) {
	server := handler(t, readyCheck{err: errors.New("broken audit chain")})
	response := httptest.NewRecorder()
	server.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if response.Code != http.StatusServiceUnavailable || response.Header().Get("Retry-After") != "1" {
		t.Fatalf("status %d headers %v", response.Code, response.Header())
	}
}

func TestCreateGetAndVerifyAudit(t *testing.T) {
	server := handler(t, readyCheck{})
	body := []byte(`{"segment_id":"segment-1","valve_ids":["valve-1"],"isolation_max_kpa":50,"restore_tolerance_kpa":20}`)
	request := httptest.NewRequest(http.MethodPost, "/api/works", bytes.NewReader(body))
	request.Header.Set("X-Actor", "operator-a")
	request.Header.Set("Idempotency-Key", "request-a")
	created := httptest.NewRecorder()
	server.ServeHTTP(created, request)
	if created.Code != http.StatusCreated || created.Header().Get("ETag") != `"1"` {
		t.Fatalf("status %d headers %v body %s", created.Code, created.Header(), created.Body.String())
	}

	got := httptest.NewRecorder()
	server.ServeHTTP(got, httptest.NewRequest(http.MethodGet, "/api/works/work-http", nil))
	var work domain.Work
	if err := json.NewDecoder(got.Body).Decode(&work); err != nil {
		t.Fatal(err)
	}
	if got.Code != http.StatusOK || work.Stage != domain.StagePlanned {
		t.Fatalf("status %d work %+v", got.Code, work)
	}

	verified := httptest.NewRecorder()
	server.ServeHTTP(verified, httptest.NewRequest(http.MethodGet, "/api/works/work-http/audit/verify", nil))
	if verified.Code != http.StatusOK || !strings.Contains(verified.Body.String(), `"valid":true`) {
		t.Fatalf("status %d body %s", verified.Code, verified.Body.String())
	}
}

func TestCreateRequiresActorAndIdempotencyKey(t *testing.T) {
	server := handler(t, readyCheck{})
	response := httptest.NewRecorder()
	server.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/works", strings.NewReader(`{}`)))
	if response.Code != http.StatusUnprocessableEntity || !strings.Contains(response.Body.String(), "invalid_input") {
		t.Fatalf("status %d body %s", response.Code, response.Body.String())
	}
}
