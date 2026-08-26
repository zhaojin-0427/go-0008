package domain

// PressureKPa stores pressure as an integer to avoid floating-point ambiguity.
type PressureKPa int64

// MaxPressureKPa is the explicit accepted input ceiling.
const MaxPressureKPa PressureKPa = 2_000_000

// ValidatePressure checks the documented non-negative bounded representation.
func ValidatePressure(value PressureKPa) error {
	if value < 0 || value > MaxPressureKPa {
		return NewError(CodeInvalidInput, "pressure is outside the supported range")
	}
	return nil
}

// AbsolutePressureDifference returns |left-right| without signed overflow for valid values.
func AbsolutePressureDifference(left, right PressureKPa) PressureKPa {
	if left >= right {
		return left - right
	}
	return right - left
}

// IsolationWithinLimit applies value_kpa <= isolation_max_kpa.
func IsolationWithinLimit(value, maximum PressureKPa) bool {
	return value <= maximum
}

// RestorationWithinTolerance applies abs(value-baseline) <= tolerance.
func RestorationWithinTolerance(value, baseline, tolerance PressureKPa) bool {
	return AbsolutePressureDifference(value, baseline) <= tolerance
}
