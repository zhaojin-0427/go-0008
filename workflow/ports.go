package workflow

import (
	"context"
	"time"

	"water-pipeline-isolation-verification/audit"
	"water-pipeline-isolation-verification/domain"
)

// Clock makes business timestamps deterministic in tests.
type Clock interface {
	Now() time.Time
}

// IDGenerator makes aggregate and later evidence identities injectable.
type IDGenerator interface {
	NewID(prefix string) (string, error)
}

// Repository is the transaction boundary for the initial work aggregate.
// CreateWork must store the work and its success event atomically.
type Repository interface {
	CreateWork(context.Context, domain.Work, audit.Event) error
	GetWork(context.Context, string) (domain.Work, error)
	AuditEvents(context.Context, string, uint64, int) ([]audit.Event, error)
	AllAuditEvents(context.Context, string) ([]audit.Event, error)
	Ready(context.Context) error
}

// Readiness is the common boundary used by the HTTP readiness endpoint.
type Readiness interface {
	Ready(context.Context) error
}
