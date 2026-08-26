package domain

import "time"

// Instrument describes a registered pressure instrument and its calibration window.
type Instrument struct {
	ID              string    `json:"id"`
	SerialNumber    string    `json:"serial_number"`
	CalibratedFrom  time.Time `json:"calibrated_from"`
	CalibratedUntil time.Time `json:"calibrated_until"`
	Revision        uint64    `json:"revision"`
	Enabled         bool      `json:"enabled"`
}

// Validate checks stable instrument master-data invariants.
func (i Instrument) Validate() error {
	if i.ID == "" || i.SerialNumber == "" {
		return NewError(CodeInvalidInput, "instrument identity is required")
	}
	if i.CalibratedFrom.IsZero() || !i.CalibratedFrom.Before(i.CalibratedUntil) {
		return NewError(CodeCalibration, "calibration window is invalid")
	}
	return nil
}

// ValidMeasurementTime enforces from <= measured_at < until and rejects future evidence.
func (i Instrument) ValidMeasurementTime(measuredAt, now time.Time) error {
	if err := i.Validate(); err != nil {
		return err
	}
	measuredAt = measuredAt.UTC()
	now = now.UTC()
	if measuredAt.After(now) {
		return NewError(CodeFutureMeasure, "measurement time is in the future")
	}
	from := i.CalibratedFrom.UTC()
	until := i.CalibratedUntil.UTC()
	if measuredAt.Before(from) || !measuredAt.Before(until) {
		return NewError(CodeCalibration, "instrument was not calibrated at measurement time")
	}
	if !i.Enabled {
		return NewError(CodeCalibration, "instrument is disabled")
	}
	return nil
}
