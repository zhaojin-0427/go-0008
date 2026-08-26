package domain

import "time"

// AcceptanceLock is the durable restoration fence exposed without its token digest.
type AcceptanceLock struct {
	WorkID       string     `json:"work_id"`
	Holder       string     `json:"holder"`
	FenceVersion uint64     `json:"fence_version"`
	AcquiredAt   time.Time  `json:"acquired_at"`
	FinalizedAt  *time.Time `json:"finalized_at,omitempty"`
}

// WorkValveState describes occupation and both verification counts for a work valve.
type WorkValveState struct {
	ValveID            string     `json:"valve_id"`
	OccupiedAt         *time.Time `json:"occupied_at,omitempty"`
	ReleasedAt         *time.Time `json:"released_at,omitempty"`
	CloseConfirmations int        `json:"close_confirmations"`
	OpenConfirmations  int        `json:"open_confirmations"`
}

// MeasurementStream exposes optimistic stream state and current authority.
type MeasurementStream struct {
	WorkID                     string              `json:"work_id"`
	Category                   MeasurementCategory `json:"category"`
	StreamVersion              uint64              `json:"stream_version"`
	AuthoritativeMeasurementID string              `json:"authoritative_measurement_id,omitempty"`
	AuthoritativeMeasuredAt    *time.Time          `json:"authoritative_measured_at,omitempty"`
}

// WorkDetail combines the aggregate with safety evidence needed by field clients.
type WorkDetail struct {
	Work    Work                `json:"work"`
	Valves  []WorkValveState    `json:"valves"`
	Streams []MeasurementStream `json:"streams"`
	Lock    *AcceptanceLock     `json:"acceptance_lock,omitempty"`
}
