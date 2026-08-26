package workflow

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"time"

	"water-pipeline-isolation-verification/domain"
)

type randomTokens struct{}

func (randomTokens) NewToken() (string, error) {
	value := make([]byte, 32)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}
	return hex.EncodeToString(value), nil
}

// TokenSource makes acceptance-lock credentials deterministic in tests.
type TokenSource interface{ NewToken() (string, error) }

// NewServiceWithTokens constructs a service with an injectable lock-token source.
func NewServiceWithTokens(repository Repository, clock Clock, ids IDGenerator, tokens TokenSource) (*Service, error) {
	service, err := NewService(repository, clock, ids)
	if err != nil {
		return nil, err
	}
	if tokens == nil {
		return nil, domain.NewError(domain.CodeInvalidInput, "token source is required")
	}
	service.tokens = tokens
	return service, nil
}

func (s *Service) operations() (OperationsRepository, error) {
	repository, ok := s.repository.(OperationsRepository)
	if !ok {
		return nil, domain.NewError(domain.CodeUnavailable, "durable workflow operations are unavailable")
	}
	return repository, nil
}

func recordRejected(ctx context.Context, repository OperationsRepository, workID, action string, change Mutation, original error) error {
	if original == nil {
		return nil
	}
	if err := repository.RecordRejection(ctx, workID, action, change, original); err != nil {
		return domain.NewError(domain.CodeUnavailable, "rejection audit could not be committed")
	}
	return original
}

// CreateSegment registers enabled segment master data.
func (s *Service) CreateSegment(ctx context.Context, name, location string) (domain.Segment, error) {
	repository, err := s.operations()
	if err != nil {
		return domain.Segment{}, err
	}
	id, err := s.ids.NewID("segment")
	if err != nil {
		return domain.Segment{}, domain.NewError(domain.CodeUnavailable, "could not allocate segment identity")
	}
	segment := domain.Segment{ID: id, Name: strings.TrimSpace(name), Location: strings.TrimSpace(location), Enabled: true, Revision: 1}
	if err := segment.Validate(); err != nil {
		return domain.Segment{}, err
	}
	if err := repository.CreateSegment(ctx, segment); err != nil {
		return domain.Segment{}, err
	}
	return segment, nil
}

// GetSegment returns segment master data.
func (s *Service) GetSegment(ctx context.Context, id string) (domain.Segment, error) {
	repository, err := s.operations()
	if err != nil {
		return domain.Segment{}, err
	}
	return repository.GetSegment(ctx, strings.TrimSpace(id))
}

// CreateValve adds an enabled physical valve to a registered segment.
func (s *Service) CreateValve(ctx context.Context, segmentID, fieldNumber string) (domain.Valve, error) {
	repository, err := s.operations()
	if err != nil {
		return domain.Valve{}, err
	}
	id, err := s.ids.NewID("valve")
	if err != nil {
		return domain.Valve{}, domain.NewError(domain.CodeUnavailable, "could not allocate valve identity")
	}
	valve := domain.Valve{ID: id, SegmentID: strings.TrimSpace(segmentID), FieldNumber: strings.TrimSpace(fieldNumber), Enabled: true}
	if err := valve.Validate(); err != nil {
		return domain.Valve{}, err
	}
	if err := repository.CreateValve(ctx, valve); err != nil {
		return domain.Valve{}, err
	}
	return valve, nil
}

// ListValves returns field valves for one segment.
func (s *Service) ListValves(ctx context.Context, segmentID string) ([]domain.Valve, error) {
	repository, err := s.operations()
	if err != nil {
		return nil, err
	}
	return repository.ListValves(ctx, strings.TrimSpace(segmentID))
}

// CreateInstrument registers a calibrated pressure instrument.
func (s *Service) CreateInstrument(ctx context.Context, serial string, from, until time.Time) (domain.Instrument, error) {
	repository, err := s.operations()
	if err != nil {
		return domain.Instrument{}, err
	}
	id, err := s.ids.NewID("instrument")
	if err != nil {
		return domain.Instrument{}, domain.NewError(domain.CodeUnavailable, "could not allocate instrument identity")
	}
	instrument := domain.Instrument{ID: id, SerialNumber: strings.TrimSpace(serial), CalibratedFrom: from.UTC(), CalibratedUntil: until.UTC(), Revision: 1, Enabled: true}
	if err := instrument.Validate(); err != nil {
		return domain.Instrument{}, err
	}
	if err := repository.CreateInstrument(ctx, instrument); err != nil {
		return domain.Instrument{}, err
	}
	return instrument, nil
}

// GetInstrument returns current calibration master data.
func (s *Service) GetInstrument(ctx context.Context, id string) (domain.Instrument, error) {
	repository, err := s.operations()
	if err != nil {
		return domain.Instrument{}, err
	}
	return repository.GetInstrument(ctx, strings.TrimSpace(id))
}

// UpdateCalibration replaces a calibration window under an expected revision.
func (s *Service) UpdateCalibration(ctx context.Context, id string, revision uint64, update domain.CalibrationUpdate) (domain.Instrument, error) {
	repository, err := s.operations()
	if err != nil {
		return domain.Instrument{}, err
	}
	if revision == 0 {
		return domain.Instrument{}, domain.NewError(domain.CodePrecondition, "If-Match revision is required")
	}
	if err := update.Validate(); err != nil {
		return domain.Instrument{}, err
	}
	return repository.UpdateCalibration(ctx, strings.TrimSpace(id), revision, update)
}

// UpdatePlan changes valve selection and thresholds while a work remains PLANNED.
func (s *Service) UpdatePlan(ctx context.Context, id string, revision uint64, valves []string, maximum, tolerance domain.PressureKPa, actor string) (domain.Work, error) {
	repository, err := s.operations()
	if err != nil {
		return domain.Work{}, err
	}
	if revision == 0 || strings.TrimSpace(actor) == "" || len(valves) == 0 {
		return domain.Work{}, domain.NewError(domain.CodeInvalidInput, "revision, actor, and valves are required")
	}
	if err := domain.ValidatePressure(maximum); err != nil {
		return domain.Work{}, err
	}
	if err := domain.ValidatePressure(tolerance); err != nil {
		return domain.Work{}, err
	}
	for index := range valves {
		valves[index] = strings.TrimSpace(valves[index])
	}
	workID, at := strings.TrimSpace(id), s.clock.Now().UTC()
	work, err := repository.UpdatePlan(ctx, workID, revision, valves, maximum, tolerance, strings.TrimSpace(actor), at)
	if err != nil {
		return domain.Work{}, recordRejected(ctx, repository, workID, "PLAN_UPDATE_REJECTED", Mutation{Actor: strings.TrimSpace(actor), ExpectedRevision: revision, At: at}, err)
	}
	return work, nil
}

func mutation(actor string, revision uint64, key string, at time.Time) (Mutation, error) {
	actor, key = strings.TrimSpace(actor), strings.TrimSpace(key)
	if actor == "" || revision == 0 {
		return Mutation{}, domain.NewError(domain.CodeInvalidInput, "actor and expected revision are required")
	}
	return Mutation{Actor: actor, ExpectedRevision: revision, IdempotencyKey: key, At: at.UTC()}, nil
}

// StartIsolation atomically occupies every planned valve and advances the work.
func (s *Service) StartIsolation(ctx context.Context, id string, revision uint64, actor, key string) (domain.Work, error) {
	repository, err := s.operations()
	if err != nil {
		return domain.Work{}, err
	}
	change, err := mutation(actor, revision, key, s.clock.Now())
	if err != nil {
		return domain.Work{}, err
	}
	workID := strings.TrimSpace(id)
	work, err := repository.StartIsolation(ctx, workID, change)
	if err != nil {
		return domain.Work{}, recordRejected(ctx, repository, workID, "ISOLATION_START_REJECTED", change, err)
	}
	return work, nil
}

// ConfirmValve records one close/open observation and advances only after all two-person checks.
func (s *Service) ConfirmValve(ctx context.Context, input ConfirmationInput) (ConfirmationResult, error) {
	repository, err := s.operations()
	if err != nil {
		return ConfirmationResult{}, err
	}
	input.WorkID, input.ValveID = strings.TrimSpace(input.WorkID), strings.TrimSpace(input.ValveID)
	input.Mutation.Actor = strings.TrimSpace(input.Mutation.Actor)
	if input.Mutation.At.IsZero() {
		input.Mutation.At = s.clock.Now().UTC()
	}
	if input.Mutation.Actor == "" || input.Mutation.ExpectedRevision == 0 {
		return ConfirmationResult{}, domain.NewError(domain.CodeInvalidInput, "actor and expected revision are required")
	}
	if input.WorkID == "" || input.ValveID == "" {
		failure := domain.NewError(domain.CodeInvalidInput, "work and valve are required")
		return ConfirmationResult{}, recordRejected(ctx, repository, input.WorkID, "VALVE_CONFIRMATION_REJECTED", input.Mutation, failure)
	}
	if _, err := input.Phase.RequiredObservation(); err != nil {
		return ConfirmationResult{}, err
	}
	if input.Observation != domain.ObservationClosed && input.Observation != domain.ObservationOpen {
		failure := domain.NewError(domain.CodeInvalidInput, "observation is invalid")
		return ConfirmationResult{}, recordRejected(ctx, repository, input.WorkID, "VALVE_CONFIRMATION_REJECTED", input.Mutation, failure)
	}
	result, err := repository.ConfirmValve(ctx, input)
	if err != nil {
		return ConfirmationResult{}, recordRejected(ctx, repository, input.WorkID, "VALVE_CONFIRMATION_REJECTED", input.Mutation, err)
	}
	return result, nil
}

// SubmitMeasurement validates pressure/time and appends one stream version transactionally.
func (s *Service) SubmitMeasurement(ctx context.Context, input MeasurementInput) (MeasurementResult, error) {
	repository, err := s.operations()
	if err != nil {
		return MeasurementResult{}, err
	}
	input.WorkID, input.InstrumentID = strings.TrimSpace(input.WorkID), strings.TrimSpace(input.InstrumentID)
	input.Mutation.Actor = strings.TrimSpace(input.Mutation.Actor)
	if input.Mutation.At.IsZero() {
		input.Mutation.At = s.clock.Now().UTC()
	}
	if input.Mutation.Actor == "" || input.Mutation.ExpectedRevision == 0 {
		return MeasurementResult{}, domain.NewError(domain.CodeInvalidInput, "actor and expected revision are required")
	}
	if input.WorkID == "" || input.InstrumentID == "" || input.MeasuredAt.IsZero() {
		failure := domain.NewError(domain.CodeInvalidInput, "work, instrument, and measurement time are required")
		return MeasurementResult{}, recordRejected(ctx, repository, input.WorkID, "MEASUREMENT_REJECTED", input.Mutation, failure)
	}
	if err := domain.ValidatePressure(input.ValueKPa); err != nil {
		return MeasurementResult{}, recordRejected(ctx, repository, input.WorkID, "MEASUREMENT_REJECTED", input.Mutation, err)
	}
	if input.MeasuredAt.After(s.clock.Now()) {
		failure := domain.NewError(domain.CodeFutureMeasure, "measurement time is in the future")
		return MeasurementResult{}, recordRejected(ctx, repository, input.WorkID, "MEASUREMENT_REJECTED", input.Mutation, failure)
	}
	id, err := s.ids.NewID("measurement")
	if err != nil {
		return MeasurementResult{}, domain.NewError(domain.CodeUnavailable, "could not allocate measurement identity")
	}
	result, err := repository.SubmitMeasurement(ctx, id, input)
	if err != nil {
		return MeasurementResult{}, recordRejected(ctx, repository, input.WorkID, "MEASUREMENT_REJECTED", input.Mutation, err)
	}
	return result, nil
}

// StartRestoration persists a non-expiring fencing lock and returns its plaintext token once.
func (s *Service) StartRestoration(ctx context.Context, id string, revision uint64, actor, key string) (RestorationResult, error) {
	repository, err := s.operations()
	if err != nil {
		return RestorationResult{}, err
	}
	change, err := mutation(actor, revision, key, s.clock.Now())
	if err != nil {
		return RestorationResult{}, err
	}
	token, err := s.tokens.NewToken()
	if err != nil {
		return RestorationResult{}, domain.NewError(domain.CodeUnavailable, "could not allocate lock token")
	}
	workID := strings.TrimSpace(id)
	result, err := repository.StartRestoration(ctx, workID, change, token)
	if err != nil {
		return RestorationResult{}, recordRejected(ctx, repository, workID, "RESTORATION_START_REJECTED", change, err)
	}
	return result, nil
}

// Accept finalizes a qualified restoration and atomically releases every valve.
func (s *Service) Accept(ctx context.Context, id string, revision uint64, actor, key, token string, fence uint64) (domain.Work, error) {
	repository, err := s.operations()
	if err != nil {
		return domain.Work{}, err
	}
	change, err := mutation(actor, revision, key, s.clock.Now())
	if err != nil {
		return domain.Work{}, err
	}
	if strings.TrimSpace(token) == "" || fence == 0 {
		failure := domain.NewError(domain.CodePrecondition, "lock token and fence are required")
		return domain.Work{}, recordRejected(ctx, repository, strings.TrimSpace(id), "ACCEPTANCE_REJECTED", change, failure)
	}
	workID := strings.TrimSpace(id)
	work, err := repository.Accept(ctx, workID, change, token, fence)
	if err != nil {
		return domain.Work{}, recordRejected(ctx, repository, workID, "ACCEPTANCE_REJECTED", change, err)
	}
	return work, nil
}

// GetWorkDetail returns aggregate, occupation, evidence streams, and lock metadata.
func (s *Service) GetWorkDetail(ctx context.Context, id string) (domain.WorkDetail, error) {
	repository, err := s.operations()
	if err != nil {
		return domain.WorkDetail{}, err
	}
	return repository.GetWorkDetail(ctx, strings.TrimSpace(id))
}

// IdempotencyClaim claims or retrieves a durable scoped HTTP response record.
func (s *Service) IdempotencyClaim(ctx context.Context, record IdempotencyRecord) (*IdempotencyRecord, error) {
	repository, err := s.operations()
	if err != nil {
		return nil, err
	}
	return repository.ClaimIdempotency(ctx, record, s.clock.Now().UTC())
}

// IdempotencyComplete stores exact response bytes for restart-safe replay.
func (s *Service) IdempotencyComplete(ctx context.Context, record IdempotencyRecord) error {
	repository, err := s.operations()
	if err != nil {
		return err
	}
	return repository.CompleteIdempotency(ctx, record)
}

// IdempotencyAbandon removes a failed processing claim so a retry can execute.
func (s *Service) IdempotencyAbandon(ctx context.Context, record IdempotencyRecord) error {
	repository, err := s.operations()
	if err != nil {
		return err
	}
	return repository.AbandonIdempotency(ctx, record)
}
