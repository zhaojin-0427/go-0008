package domain

import "time"

// MeasurementCategory gives each evidence stream an independent version.
type MeasurementCategory string

const (
	MeasurementBaseline    MeasurementCategory = "BASELINE"
	MeasurementIsolation   MeasurementCategory = "ISOLATION"
	MeasurementRestoration MeasurementCategory = "RESTORATION"
)

// MeasurementStatus describes whether evidence became authoritative.
type MeasurementStatus string

const (
	MeasurementAuthoritative  MeasurementStatus = "AUTHORITATIVE"
	MeasurementLateSuperseded MeasurementStatus = "LATE_SUPERSEDED"
)

// Measurement is versioned pressure evidence.
type Measurement struct {
	ID            string              `json:"id"`
	WorkID        string              `json:"work_id"`
	Category      MeasurementCategory `json:"category"`
	StreamVersion uint64              `json:"stream_version"`
	InstrumentID  string              `json:"instrument_id"`
	ValueKPa      PressureKPa         `json:"value_kpa"`
	MeasuredAt    time.Time           `json:"measured_at"`
	ReceivedAt    time.Time           `json:"received_at"`
	Status        MeasurementStatus   `json:"status"`
	WithinLimit   bool                `json:"within_limit"`
}

// EvidenceStatus preserves late evidence without replacing an equal or newer authority.
func EvidenceStatus(measuredAt time.Time, authoritativeAt *time.Time) MeasurementStatus {
	if authoritativeAt != nil && !measuredAt.After(*authoritativeAt) {
		return MeasurementLateSuperseded
	}
	return MeasurementAuthoritative
}
