package httpapi

import (
	"net/http"

	"water-pipeline-isolation-verification/domain"
	"water-pipeline-isolation-verification/workflow"
)

type confirmationRequest struct {
	Phase       domain.ConfirmationPhase `json:"phase"`
	Observation domain.ValveObservation  `json:"observation"`
}

func (api *API) confirmValve(response http.ResponseWriter, request *http.Request) {
	revision, err := expectedRevision(request)
	if err != nil {
		writeDomainError(response, err)
		return
	}
	var payload confirmationRequest
	raw, err := decodeBody(response, request, &payload)
	if err != nil {
		writeProblem(response, 422, string(domain.CodeInvalidInput))
		return
	}
	api.mutate(response, request, raw, func(actor, key string) (mutationOutcome, error) {
		result, err := api.service.ConfirmValve(request.Context(), workflow.ConfirmationInput{WorkID: request.PathValue("id"), ValveID: request.PathValue("valveID"), Phase: payload.Phase, Observation: payload.Observation, Mutation: workflow.Mutation{Actor: actor, ExpectedRevision: revision, IdempotencyKey: key}})
		return mutationOutcome{status: 201, body: result, etag: result.Work.Revision}, err
	})
}

func (api *API) startRestoration(response http.ResponseWriter, request *http.Request) {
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
		result, err := api.service.StartRestoration(request.Context(), request.PathValue("id"), revision, actor, key)
		return mutationOutcome{status: 200, body: result, etag: result.Work.Revision}, err
	})
}

type acceptRequest struct {
	LockToken    string `json:"lock_token"`
	FenceVersion uint64 `json:"fence_version"`
}

func (api *API) acceptWork(response http.ResponseWriter, request *http.Request) {
	revision, err := expectedRevision(request)
	if err != nil {
		writeDomainError(response, err)
		return
	}
	var payload acceptRequest
	raw, err := decodeBody(response, request, &payload)
	if err != nil {
		writeProblem(response, 422, string(domain.CodeInvalidInput))
		return
	}
	api.mutate(response, request, raw, func(actor, key string) (mutationOutcome, error) {
		work, err := api.service.Accept(request.Context(), request.PathValue("id"), revision, actor, key, payload.LockToken, payload.FenceVersion)
		return mutationOutcome{status: 200, body: work, etag: work.Revision}, err
	})
}
