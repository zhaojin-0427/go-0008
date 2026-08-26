package domain

import (
	"strings"
	"time"
)

// Segment is a maintained pipeline segment on which one work can be planned.
type Segment struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Location string `json:"location"`
	Enabled  bool   `json:"enabled"`
	Revision uint64 `json:"revision"`
}

// Validate checks segment master-data invariants.
func (s Segment) Validate() error {
	if strings.TrimSpace(s.ID) == "" || strings.TrimSpace(s.Name) == "" || s.Revision == 0 {
		return NewError(CodeInvalidInput, "segment identity, name, and revision are required")
	}
	return nil
}

// Valve belongs to exactly one segment and has a unique field number there.
type Valve struct {
	ID          string `json:"id"`
	SegmentID   string `json:"segment_id"`
	FieldNumber string `json:"field_number"`
	Enabled     bool   `json:"enabled"`
}

// Validate checks valve master-data invariants.
func (v Valve) Validate() error {
	if strings.TrimSpace(v.ID) == "" || strings.TrimSpace(v.SegmentID) == "" || strings.TrimSpace(v.FieldNumber) == "" {
		return NewError(CodeInvalidInput, "valve identity, segment, and field number are required")
	}
	return nil
}

// CalibrationUpdate is a revision-guarded replacement calibration interval.
type CalibrationUpdate struct {
	CalibratedFrom  time.Time `json:"calibrated_from"`
	CalibratedUntil time.Time `json:"calibrated_until"`
}

// Validate checks the half-open interval before it reaches storage.
func (u CalibrationUpdate) Validate() error {
	if u.CalibratedFrom.IsZero() || !u.CalibratedFrom.Before(u.CalibratedUntil) {
		return NewError(CodeCalibration, "calibration window is invalid")
	}
	return nil
}
