package workflow

import (
	"context"
	"time"

	"water-pipeline-isolation-verification/domain"
)

// Mutation identifies the request identity shared by transactional workflow actions.
type Mutation struct {
	Actor            string
	ExpectedRevision uint64
	IdempotencyKey   string
	At               time.Time
}

// MeasurementInput is a version-guarded pressure evidence submission.
type MeasurementInput struct {
	WorkID                string
	Category              domain.MeasurementCategory
	ExpectedStreamVersion uint64
	InstrumentID          string
	ValueKPa              domain.PressureKPa
	MeasuredAt            time.Time
	LockToken             string
	FenceVersion          uint64
	Mutation              Mutation
}

// MeasurementResult reports stream authority, tolerance, and stage progression.
type MeasurementResult struct {
	Measurement domain.Measurement `json:"measurement"`
	Work        domain.Work        `json:"work"`
	Promoted    bool               `json:"promoted"`
}

// ConfirmationInput is one immutable physical observation.
type ConfirmationInput struct {
	WorkID      string
	ValveID     string
	Phase       domain.ConfirmationPhase
	Observation domain.ValveObservation
	Mutation    Mutation
}

// ConfirmationResult reports whether evidence counted and whether the stage advanced.
type ConfirmationResult struct {
	Confirmation domain.ValveConfirmation `json:"confirmation"`
	Counted      bool                     `json:"counted"`
	Advanced     bool                     `json:"advanced"`
	Work         domain.Work              `json:"work"`
}

// RestorationResult returns the only plaintext lock token, plus its durable fence.
type RestorationResult struct {
	Work         domain.Work `json:"work"`
	LockToken    string      `json:"lock_token"`
	FenceVersion uint64      `json:"fence_version"`
}

// IdempotencyRecord is the persisted HTTP response for one scoped request.
type IdempotencyRecord struct {
	Actor, Method, Path, Key string
	RequestDigest            string
	Completed                bool
	ResponseStatus           int
	ResponseBody             []byte
}

// OperationsRepository is the durable transaction boundary for the full workflow.
type OperationsRepository interface {
	Repository
	CreateSegment(context.Context, domain.Segment) error
	GetSegment(context.Context, string) (domain.Segment, error)
	CreateValve(context.Context, domain.Valve) error
	ListValves(context.Context, string) ([]domain.Valve, error)
	CreateInstrument(context.Context, domain.Instrument) error
	GetInstrument(context.Context, string) (domain.Instrument, error)
	UpdateCalibration(context.Context, string, uint64, domain.CalibrationUpdate) (domain.Instrument, error)
	UpdatePlan(context.Context, string, uint64, []string, domain.PressureKPa, domain.PressureKPa, string, time.Time) (domain.Work, error)
	StartIsolation(context.Context, string, Mutation) (domain.Work, error)
	ConfirmValve(context.Context, ConfirmationInput) (ConfirmationResult, error)
	SubmitMeasurement(context.Context, string, MeasurementInput) (MeasurementResult, error)
	StartRestoration(context.Context, string, Mutation, string) (RestorationResult, error)
	Accept(context.Context, string, Mutation, string, uint64) (domain.Work, error)
	GetWorkDetail(context.Context, string) (domain.WorkDetail, error)
	ClaimIdempotency(context.Context, IdempotencyRecord, time.Time) (*IdempotencyRecord, error)
	CompleteIdempotency(context.Context, IdempotencyRecord) error
	AbandonIdempotency(context.Context, IdempotencyRecord) error
	CheckIntegrity(context.Context) error
	RecordRejection(context.Context, string, string, Mutation, error) error
	Close() error
}
