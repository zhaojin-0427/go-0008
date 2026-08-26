package workflow

import (
	"context"
	"strings"

	"water-pipeline-isolation-verification/audit"
	"water-pipeline-isolation-verification/domain"
)

// Service coordinates domain rules with an atomic repository boundary.
type Service struct {
	repository Repository
	clock      Clock
	ids        IDGenerator
	tokens     TokenSource
}

// NewService builds the workflow coordinator from injectable infrastructure.
func NewService(repository Repository, clock Clock, ids IDGenerator) (*Service, error) {
	if repository == nil || clock == nil || ids == nil {
		return nil, domain.NewError(domain.CodeInvalidInput, "repository, clock, and ID generator are required")
	}
	return &Service{repository: repository, clock: clock, ids: ids, tokens: randomTokens{}}, nil
}

// CreateWorkInput contains the stable fields needed for a PLANNED work.
type CreateWorkInput struct {
	SegmentID           string
	ValveIDs            []string
	IsolationMaxKPa     domain.PressureKPa
	RestoreToleranceKPa domain.PressureKPa
	Actor               string
	IdempotencyKey      string
}

// CreateWork creates a revision-one PLANNED aggregate and audit event atomically.
func (s *Service) CreateWork(ctx context.Context, input CreateWorkInput) (domain.Work, error) {
	id, err := s.ids.NewID("work")
	if err != nil {
		return domain.Work{}, domain.NewError(domain.CodeUnavailable, "could not allocate work identity")
	}
	now := s.clock.Now().UTC()
	work := domain.Work{
		ID: id, SegmentID: strings.TrimSpace(input.SegmentID),
		ValveIDs: append([]string(nil), input.ValveIDs...), Stage: domain.StagePlanned,
		Revision: 1, IsolationMaxKPa: input.IsolationMaxKPa,
		RestoreToleranceKPa: input.RestoreToleranceKPa,
		CreatedBy:           strings.TrimSpace(input.Actor), CreatedAt: now,
	}
	for index := range work.ValveIDs {
		work.ValveIDs[index] = strings.TrimSpace(work.ValveIDs[index])
	}
	if err := work.ValidatePlan(); err != nil {
		return domain.Work{}, err
	}
	resourceDigest, err := audit.ResourceDigest(work)
	if err != nil {
		return domain.Work{}, domain.NewError(domain.CodeUnavailable, "could not digest work")
	}
	event := audit.Event{
		WorkID: work.ID, Action: "WORK_CREATED", Result: audit.ResultSucceeded,
		Actor: work.CreatedBy, RevisionBefore: 0, RevisionAfter: work.Revision,
		IdempotencyKey: input.IdempotencyKey, ResourceDigest: resourceDigest, OccurredAt: now,
	}
	if err := s.repository.CreateWork(ctx, work, event); err != nil {
		return domain.Work{}, err
	}
	return work.Clone(), nil
}

// GetWork returns a detached aggregate snapshot.
func (s *Service) GetWork(ctx context.Context, workID string) (domain.Work, error) {
	if strings.TrimSpace(workID) == "" {
		return domain.Work{}, domain.NewError(domain.CodeInvalidInput, "work identity is required")
	}
	return s.repository.GetWork(ctx, workID)
}

// Ready checks the workflow repository boundary.
func (s *Service) Ready(ctx context.Context) error {
	return s.repository.Ready(ctx)
}
