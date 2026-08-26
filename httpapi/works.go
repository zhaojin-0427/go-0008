package httpapi

import (
	"fmt"
	"net/http"
	"time"

	"water-pipeline-isolation-verification/domain"
	"water-pipeline-isolation-verification/workflow"
)

type createWorkRequest struct {
	SegmentID           string             `json:"segment_id"`
	ValveIDs            []string           `json:"valve_ids"`
	IsolationMaxKPa     domain.PressureKPa `json:"isolation_max_kpa"`
	RestoreToleranceKPa domain.PressureKPa `json:"restore_tolerance_kpa"`
}

func (api *API) createWork(response http.ResponseWriter, request *http.Request) {
	var payload createWorkRequest
	raw, err := decodeBody(response, request, &payload)
	if err != nil {
		writeProblem(response, http.StatusUnprocessableEntity, string(domain.CodeInvalidInput))
		return
	}
	api.mutate(response, request, raw, func(actor, key string) (mutationOutcome, error) {
		work, err := api.service.CreateWork(request.Context(), workflow.CreateWorkInput{SegmentID: payload.SegmentID, ValveIDs: payload.ValveIDs, IsolationMaxKPa: payload.IsolationMaxKPa, RestoreToleranceKPa: payload.RestoreToleranceKPa, Actor: actor, IdempotencyKey: key})
		if err != nil {
			return mutationOutcome{}, err
		}
		response.Header().Set("Location", "/api/works/"+work.ID)
		return mutationOutcome{status: http.StatusCreated, body: work, etag: work.Revision}, nil
	})
}

func (api *API) getWork(response http.ResponseWriter, request *http.Request) {
	work, err := api.service.GetWork(request.Context(), request.PathValue("id"))
	if err != nil {
		writeDomainError(response, err)
		return
	}
	response.Header().Set("ETag", fmt.Sprintf("\"%d\"", work.Revision))
	writeJSON(response, http.StatusOK, work)
}

func (api *API) getWorkDetail(response http.ResponseWriter, request *http.Request) {
	detail, err := api.service.GetWorkDetail(request.Context(), request.PathValue("id"))
	if err != nil {
		writeDomainError(response, err)
		return
	}
	response.Header().Set("ETag", fmt.Sprintf("\"%d\"", detail.Work.Revision))
	writeJSON(response, http.StatusOK, detail)
}

type planRequest struct {
	ValveIDs            []string           `json:"valve_ids"`
	IsolationMaxKPa     domain.PressureKPa `json:"isolation_max_kpa"`
	RestoreToleranceKPa domain.PressureKPa `json:"restore_tolerance_kpa"`
}

func (api *API) updatePlan(response http.ResponseWriter, request *http.Request) {
	revision, err := expectedRevision(request)
	if err != nil {
		writeDomainError(response, err)
		return
	}
	var payload planRequest
	raw, err := decodeBody(response, request, &payload)
	if err != nil {
		writeProblem(response, 422, string(domain.CodeInvalidInput))
		return
	}
	api.mutate(response, request, raw, func(actor, key string) (mutationOutcome, error) {
		work, err := api.service.UpdatePlan(request.Context(), request.PathValue("id"), revision, payload.ValveIDs, payload.IsolationMaxKPa, payload.RestoreToleranceKPa, actor)
		return mutationOutcome{status: 200, body: work, etag: work.Revision}, err
	})
}

type measurementRequest struct {
	Category              domain.MeasurementCategory `json:"category"`
	ExpectedStreamVersion uint64                     `json:"expected_stream_version"`
	InstrumentID          string                     `json:"instrument_id"`
	ValueKPa              domain.PressureKPa         `json:"value_kpa"`
	MeasuredAt            time.Time                  `json:"measured_at"`
	LockToken             string                     `json:"lock_token,omitempty"`
	FenceVersion          uint64                     `json:"fence_version,omitempty"`
}

func (api *API) submitBaseline(response http.ResponseWriter, request *http.Request) {
	api.submitMeasurementAs(response, request, domain.MeasurementBaseline)
}
func (api *API) submitMeasurement(response http.ResponseWriter, request *http.Request) {
	api.submitMeasurementAs(response, request, "")
}
func (api *API) submitMeasurementAs(response http.ResponseWriter, request *http.Request, forced domain.MeasurementCategory) {
	revision, err := expectedRevision(request)
	if err != nil {
		writeDomainError(response, err)
		return
	}
	var payload measurementRequest
	raw, err := decodeBody(response, request, &payload)
	if err != nil {
		writeProblem(response, 422, string(domain.CodeInvalidInput))
		return
	}
	if forced != "" {
		payload.Category = forced
	}
	api.mutate(response, request, raw, func(actor, key string) (mutationOutcome, error) {
		result, err := api.service.SubmitMeasurement(request.Context(), workflow.MeasurementInput{WorkID: request.PathValue("id"), Category: payload.Category, ExpectedStreamVersion: payload.ExpectedStreamVersion, InstrumentID: payload.InstrumentID, ValueKPa: payload.ValueKPa, MeasuredAt: payload.MeasuredAt, LockToken: payload.LockToken, FenceVersion: payload.FenceVersion, Mutation: workflow.Mutation{Actor: actor, ExpectedRevision: revision, IdempotencyKey: key}})
		return mutationOutcome{status: 201, body: result, etag: result.Work.Revision}, err
	})
}

func (api *API) startIsolation(response http.ResponseWriter, request *http.Request) {
	revision, err := expectedRevision(request)
	if err != nil {
		writeDomainError(response, err)
		return
	}
	raw, err := optionalEmptyBody(response, request)
	if err != nil {
		writeProblem(response, 422, string(domain.CodeInvalidInput))
		return
	}
	api.mutate(response, request, raw, func(actor, key string) (mutationOutcome, error) {
		work, err := api.service.StartIsolation(request.Context(), request.PathValue("id"), revision, actor, key)
		return mutationOutcome{status: 200, body: work, etag: work.Revision}, err
	})
}

func optionalEmptyBody(response http.ResponseWriter, request *http.Request) ([]byte, error) {
	if request.Body == nil || request.ContentLength == 0 {
		return []byte("{}"), nil
	}
	var payload struct{}
	return decodeBody(response, request, &payload)
}
