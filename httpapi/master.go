package httpapi

import (
	"net/http"
	"time"

	"water-pipeline-isolation-verification/domain"
)

type segmentRequest struct {
	Name     string `json:"name"`
	Location string `json:"location"`
}

func (api *API) createSegment(response http.ResponseWriter, request *http.Request) {
	var payload segmentRequest
	raw, err := decodeBody(response, request, &payload)
	if err != nil {
		writeProblem(response, 422, string(domain.CodeInvalidInput))
		return
	}
	api.mutate(response, request, raw, func(_, _ string) (mutationOutcome, error) {
		segment, err := api.service.CreateSegment(request.Context(), payload.Name, payload.Location)
		return mutationOutcome{status: 201, body: segment, etag: segment.Revision}, err
	})
}
func (api *API) getSegment(response http.ResponseWriter, request *http.Request) {
	segment, err := api.service.GetSegment(request.Context(), request.PathValue("id"))
	if err != nil {
		writeDomainError(response, err)
		return
	}
	writeJSON(response, 200, segment)
}

type valveRequest struct {
	FieldNumber string `json:"field_number"`
}

func (api *API) createValve(response http.ResponseWriter, request *http.Request) {
	var payload valveRequest
	raw, err := decodeBody(response, request, &payload)
	if err != nil {
		writeProblem(response, 422, string(domain.CodeInvalidInput))
		return
	}
	api.mutate(response, request, raw, func(_, _ string) (mutationOutcome, error) {
		valve, err := api.service.CreateValve(request.Context(), request.PathValue("id"), payload.FieldNumber)
		return mutationOutcome{status: 201, body: valve}, err
	})
}
func (api *API) listValves(response http.ResponseWriter, request *http.Request) {
	valves, err := api.service.ListValves(request.Context(), request.PathValue("id"))
	if err != nil {
		writeDomainError(response, err)
		return
	}
	writeJSON(response, 200, map[string]any{"valves": valves})
}

type instrumentRequest struct {
	SerialNumber    string    `json:"serial_number"`
	CalibratedFrom  time.Time `json:"calibrated_from"`
	CalibratedUntil time.Time `json:"calibrated_until"`
}

func (api *API) createInstrument(response http.ResponseWriter, request *http.Request) {
	var payload instrumentRequest
	raw, err := decodeBody(response, request, &payload)
	if err != nil {
		writeProblem(response, 422, string(domain.CodeInvalidInput))
		return
	}
	api.mutate(response, request, raw, func(_, _ string) (mutationOutcome, error) {
		instrument, err := api.service.CreateInstrument(request.Context(), payload.SerialNumber, payload.CalibratedFrom, payload.CalibratedUntil)
		return mutationOutcome{status: 201, body: instrument, etag: instrument.Revision}, err
	})
}
func (api *API) getInstrument(response http.ResponseWriter, request *http.Request) {
	instrument, err := api.service.GetInstrument(request.Context(), request.PathValue("id"))
	if err != nil {
		writeDomainError(response, err)
		return
	}
	writeJSON(response, 200, instrument)
}
func (api *API) updateCalibration(response http.ResponseWriter, request *http.Request) {
	revision, err := expectedRevision(request)
	if err != nil {
		writeDomainError(response, err)
		return
	}
	var payload domain.CalibrationUpdate
	raw, err := decodeBody(response, request, &payload)
	if err != nil {
		writeProblem(response, 422, string(domain.CodeInvalidInput))
		return
	}
	api.mutate(response, request, raw, func(_, _ string) (mutationOutcome, error) {
		instrument, err := api.service.UpdateCalibration(request.Context(), request.PathValue("id"), revision, payload)
		return mutationOutcome{status: 200, body: instrument, etag: instrument.Revision}, err
	})
}
