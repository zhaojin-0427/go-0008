package domain_test

import (
	"testing"

	"water-pipeline-isolation-verification/domain"
)

func TestPressureToleranceBoundaries(t *testing.T) {
	tests := []struct {
		name string
		got  bool
		want bool
	}{
		{"isolation equals limit", domain.IsolationWithinLimit(40, 40), true},
		{"restoration equals tolerance", domain.RestorationWithinTolerance(990, 1000, 10), true},
		{"restoration exceeds by one", domain.RestorationWithinTolerance(989, 1000, 10), false},
		{"absolute direction independent", domain.AbsolutePressureDifference(900, 1000) == 100, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if test.got != test.want {
				t.Fatalf("got %v, want %v", test.got, test.want)
			}
		})
	}
}

func TestPressureRangeIsExplicit(t *testing.T) {
	for _, value := range []domain.PressureKPa{-1, domain.MaxPressureKPa + 1} {
		if err := domain.ValidatePressure(value); err == nil {
			t.Fatalf("pressure %d should be invalid", value)
		}
	}
	if err := domain.ValidatePressure(domain.MaxPressureKPa); err != nil {
		t.Fatalf("maximum pressure should be valid: %v", err)
	}
}
