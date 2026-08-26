package domain_test

import (
	"testing"
	"time"

	"water-pipeline-isolation-verification/domain"
)

func TestCalibrationWindowIsHalfOpenAndRejectsFuture(t *testing.T) {
	from := time.Date(2026, 8, 1, 0, 0, 0, 0, time.FixedZone("CST", 8*60*60))
	until := from.Add(30 * 24 * time.Hour)
	instrument := domain.Instrument{
		ID: "meter-1", SerialNumber: "SN-1", CalibratedFrom: from,
		CalibratedUntil: until, Revision: 1, Enabled: true,
	}
	tests := []struct {
		name       string
		measuredAt time.Time
		now        time.Time
		wantError  bool
	}{
		{"start included", from, from, false},
		{"end excluded", until, until, true},
		{"future rejected", from.Add(time.Hour), from, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := instrument.ValidMeasurementTime(test.measuredAt, test.now)
			if (err != nil) != test.wantError {
				t.Fatalf("error = %v, wantError = %v", err, test.wantError)
			}
		})
	}
}

func TestLateEvidenceDoesNotBecomeAuthoritative(t *testing.T) {
	authoritative := time.Date(2026, 8, 20, 2, 0, 0, 0, time.UTC)
	if got := domain.EvidenceStatus(authoritative, &authoritative); got != domain.MeasurementLateSuperseded {
		t.Fatalf("equal timestamp got %s", got)
	}
	if got := domain.EvidenceStatus(authoritative.Add(time.Second), &authoritative); got != domain.MeasurementAuthoritative {
		t.Fatalf("newer timestamp got %s", got)
	}
}
