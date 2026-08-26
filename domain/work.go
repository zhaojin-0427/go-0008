package domain

import "time"

// Work is the stable aggregate snapshot exposed by workflow and HTTP layers.
type Work struct {
	ID                   string      `json:"id"`
	SegmentID            string      `json:"segment_id"`
	ValveIDs             []string    `json:"valve_ids"`
	Stage                WorkStage   `json:"stage"`
	Revision             uint64      `json:"revision"`
	IsolationMaxKPa      PressureKPa `json:"isolation_max_kpa"`
	RestoreToleranceKPa  PressureKPa `json:"restore_tolerance_kpa"`
	CreatedBy            string      `json:"created_by"`
	CreatedAt            time.Time   `json:"created_at"`
	IsolationStartedAt   *time.Time  `json:"isolation_started_at,omitempty"`
	IsolatedAt           *time.Time  `json:"isolated_at,omitempty"`
	RestorationStartedAt *time.Time  `json:"restoration_started_at,omitempty"`
	AcceptedAt           *time.Time  `json:"accepted_at,omitempty"`
}

// ValidatePlan checks the immutable minimum needed to establish a PLANNED work.
func (w Work) ValidatePlan() error {
	if w.ID == "" || w.SegmentID == "" || w.CreatedBy == "" || len(w.ValveIDs) == 0 {
		return NewError(CodeInvalidInput, "work identity, segment, actor, and valves are required")
	}
	if w.Stage != StagePlanned || w.Revision == 0 || w.CreatedAt.IsZero() {
		return NewError(CodeInvalidInput, "new work must be a revisioned PLANNED aggregate")
	}
	if err := ValidatePressure(w.IsolationMaxKPa); err != nil {
		return err
	}
	if err := ValidatePressure(w.RestoreToleranceKPa); err != nil {
		return err
	}
	seen := make(map[string]struct{}, len(w.ValveIDs))
	for _, valveID := range w.ValveIDs {
		if valveID == "" {
			return NewError(CodeInvalidInput, "valve identity is required")
		}
		if _, exists := seen[valveID]; exists {
			return NewError(CodeInvalidInput, "work valve identities must be unique")
		}
		seen[valveID] = struct{}{}
	}
	return nil
}

// Clone returns a snapshot whose valve list cannot alias storage state.
func (w Work) Clone() Work {
	w.ValveIDs = append([]string(nil), w.ValveIDs...)
	return w
}
