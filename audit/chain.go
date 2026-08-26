package audit

import "fmt"

// Verification describes the first broken audit link, if any.
type Verification struct {
	Valid          bool   `json:"valid"`
	CheckedEvents  int    `json:"checked_events"`
	BrokenSequence uint64 `json:"broken_sequence,omitempty"`
}

// Verify validates sequence continuity, previous links, and event digests.
func Verify(events []Event) Verification {
	previous := ""
	for index, event := range events {
		expectedSequence := uint64(index + 1)
		if event.Sequence != expectedSequence || event.PreviousDigest != previous {
			return Verification{Valid: false, CheckedEvents: index, BrokenSequence: event.Sequence}
		}
		resealed := Seal(event, previous)
		if resealed.Digest != event.Digest {
			return Verification{Valid: false, CheckedEvents: index, BrokenSequence: event.Sequence}
		}
		previous = event.Digest
	}
	return Verification{Valid: true, CheckedEvents: len(events)}
}

// ValidateDraft checks fields required before a repository assigns sequence and digest.
func ValidateDraft(event Event) error {
	if event.WorkID == "" || event.Action == "" || event.Actor == "" || event.OccurredAt.IsZero() {
		return fmt.Errorf("audit event identity, action, actor, and time are required")
	}
	if event.Result != ResultSucceeded && event.Result != ResultRejected {
		return fmt.Errorf("audit result is invalid")
	}
	return nil
}
