package domain

import "time"

// ValveObservation is the physical state seen by a field operator.
type ValveObservation string

const (
	ObservationClosed ValveObservation = "CLOSED"
	ObservationOpen   ValveObservation = "OPEN"
)

// ConfirmationPhase identifies which two-person check is being performed.
type ConfirmationPhase string

const (
	PhaseIsolationClose  ConfirmationPhase = "ISOLATION_CLOSE"
	PhaseRestorationOpen ConfirmationPhase = "RESTORATION_OPEN"
)

// RequiredObservation returns the observation that counts for a phase.
func (p ConfirmationPhase) RequiredObservation() (ValveObservation, error) {
	switch p {
	case PhaseIsolationClose:
		return ObservationClosed, nil
	case PhaseRestorationOpen:
		return ObservationOpen, nil
	default:
		return "", NewError(CodeInvalidInput, "unknown confirmation phase")
	}
}

// ValveConfirmation is immutable field evidence from one actor.
type ValveConfirmation struct {
	WorkID      string            `json:"work_id"`
	ValveID     string            `json:"valve_id"`
	Phase       ConfirmationPhase `json:"phase"`
	Actor       string            `json:"actor"`
	Observation ValveObservation  `json:"observation"`
	ConfirmedAt time.Time         `json:"confirmed_at"`
}

// Counts reports whether this evidence contributes to the two-person rule.
func (c ValveConfirmation) Counts() bool {
	required, err := c.Phase.RequiredObservation()
	return err == nil && c.Actor != "" && c.Observation == required
}

// HasTwoDistinctConfirmers applies the documented per-valve two-person rule.
func HasTwoDistinctConfirmers(confirmations []ValveConfirmation) bool {
	actors := make(map[string]struct{}, 2)
	for _, confirmation := range confirmations {
		if confirmation.Counts() {
			actors[confirmation.Actor] = struct{}{}
		}
	}
	return len(actors) >= 2
}
