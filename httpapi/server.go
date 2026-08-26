// Package httpapi exposes the documented JSON and health boundaries.
package httpapi

import (
	"fmt"
	"net/http"
	"sync"

	"water-pipeline-isolation-verification/site"
	"water-pipeline-isolation-verification/workflow"
)

// API binds HTTP transport concerns to the workflow service.
type API struct {
	service       *workflow.Service
	readiness     workflow.Readiness
	site          http.Handler
	idempotencyMu sync.Mutex
}

// New builds the runnable HTTP handler with all foundation components connected.
func New(service *workflow.Service, readiness workflow.Readiness) (http.Handler, error) {
	if service == nil || readiness == nil {
		return nil, fmt.Errorf("workflow service and readiness are required")
	}
	api := &API{service: service, readiness: readiness, site: site.Handler()}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", api.health)
	mux.HandleFunc("GET /readyz", api.ready)
	mux.HandleFunc("POST /api/segments", api.createSegment)
	mux.HandleFunc("GET /api/segments/{id}", api.getSegment)
	mux.HandleFunc("POST /api/segments/{id}/valves", api.createValve)
	mux.HandleFunc("GET /api/segments/{id}/valves", api.listValves)
	mux.HandleFunc("POST /api/instruments", api.createInstrument)
	mux.HandleFunc("GET /api/instruments/{id}", api.getInstrument)
	mux.HandleFunc("PUT /api/instruments/{id}/calibration", api.updateCalibration)
	mux.HandleFunc("POST /api/works", api.createWork)
	mux.HandleFunc("PATCH /api/works/{id}/plan", api.updatePlan)
	mux.HandleFunc("POST /api/works/{id}/baseline", api.submitBaseline)
	mux.HandleFunc("POST /api/works/{id}/isolation/start", api.startIsolation)
	mux.HandleFunc("POST /api/works/{id}/valves/{valveID}/confirmations", api.confirmValve)
	mux.HandleFunc("POST /api/works/{id}/measurements", api.submitMeasurement)
	mux.HandleFunc("POST /api/works/{id}/restoration/start", api.startRestoration)
	mux.HandleFunc("POST /api/works/{id}/accept", api.acceptWork)
	mux.HandleFunc("GET /api/works/{id}/detail", api.getWorkDetail)
	mux.HandleFunc("GET /api/works/{id}/audit/verify", api.verifyAudit)
	mux.HandleFunc("GET /api/works/{id}/audit", api.listAudit)
	mux.HandleFunc("GET /api/works/{id}", api.getWork)
	mux.Handle("GET /", api.site)
	return recoverMiddleware(jsonDefaults(mux)), nil
}
