package sqlite

import (
	"context"
	"fmt"
)

// SchemaError reports a missing safety-critical migration clause.
type SchemaError struct {
	Missing string
}

func (e *SchemaError) Error() string {
	return fmt.Sprintf("sqlite foundation schema is missing %q", e.Missing)
}

// Probe is a dependency check composed into database readiness.
type Probe func(context.Context) error

// Readiness validates the SQLite migration contract and runtime dependencies.
type Readiness struct {
	probes []Probe
}

// NewReadiness creates the checker used by GET /readyz.
func NewReadiness(probes ...Probe) *Readiness {
	return &Readiness{probes: append([]Probe(nil), probes...)}
}

// Ready fails closed when the schema contract or a repository probe fails.
func (r *Readiness) Ready(ctx context.Context) error {
	if err := ValidateSchema(); err != nil {
		return err
	}
	for _, probe := range r.probes {
		if probe == nil {
			return fmt.Errorf("sqlite readiness probe is nil")
		}
		if err := probe(ctx); err != nil {
			return err
		}
	}
	return nil
}
