package domain

import "fmt"

// WorkStage is the persisted safety state of a pipeline work order.
type WorkStage string

const (
	StagePlanned        WorkStage = "PLANNED"
	StageIsolating      WorkStage = "ISOLATING"
	StageIsolated       WorkStage = "ISOLATED"
	StageRetestRequired WorkStage = "RETEST_REQUIRED"
	StageRestoreReady   WorkStage = "RESTORE_READY"
	StageRestoring      WorkStage = "RESTORING"
	StageAccepted       WorkStage = "ACCEPTED"
)

var transitions = map[WorkStage]map[WorkStage]struct{}{
	StagePlanned:        {StageIsolating: {}},
	StageIsolating:      {StageIsolated: {}},
	StageIsolated:       {StageRetestRequired: {}, StageRestoreReady: {}},
	StageRetestRequired: {StageRestoreReady: {}},
	StageRestoreReady:   {StageRestoring: {}},
	StageRestoring:      {StageAccepted: {}},
}

// Valid reports whether the stage belongs to the documented state machine.
func (s WorkStage) Valid() bool {
	switch s {
	case StagePlanned, StageIsolating, StageIsolated, StageRetestRequired,
		StageRestoreReady, StageRestoring, StageAccepted:
		return true
	default:
		return false
	}
}

// CanTransitionTo reports whether a forward stage change is permitted.
func (s WorkStage) CanTransitionTo(next WorkStage) bool {
	_, ok := transitions[s][next]
	return ok
}

// RequireTransition rejects stage skips and terminal-state writes.
func RequireTransition(current, next WorkStage) error {
	if current == StageAccepted {
		return NewError(CodeTerminalLocked, "accepted work is immutable")
	}
	if !current.Valid() || !next.Valid() || !current.CanTransitionTo(next) {
		return NewError(CodeInvalidStage, fmt.Sprintf("cannot transition from %s to %s", current, next))
	}
	return nil
}

// IsolationMeasurementStage selects the only permitted isolation pressure outcome.
func IsolationMeasurementStage(current WorkStage, valueKPa, limitKPa PressureKPa) (WorkStage, error) {
	if current != StageIsolated && current != StageRetestRequired {
		return "", NewError(CodeInvalidStage, "isolation pressure is not allowed in this stage")
	}
	if err := ValidatePressure(valueKPa); err != nil {
		return "", err
	}
	if err := ValidatePressure(limitKPa); err != nil {
		return "", err
	}
	if IsolationWithinLimit(valueKPa, limitKPa) {
		return StageRestoreReady, nil
	}
	return StageRetestRequired, nil
}
