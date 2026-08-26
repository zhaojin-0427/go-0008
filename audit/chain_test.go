package audit_test

import (
	"testing"
	"time"

	"water-pipeline-isolation-verification/audit"
)

func sealedChain() []audit.Event {
	now := time.Date(2026, 8, 20, 0, 0, 0, 0, time.UTC)
	events := make([]audit.Event, 0, 3)
	previous := ""
	for index, result := range []audit.Result{audit.ResultSucceeded, audit.ResultRejected, audit.ResultSucceeded} {
		event := audit.Event{
			WorkID: "work-1", Sequence: uint64(index + 1), Action: "ACTION",
			Result: result, Actor: "operator", RevisionBefore: uint64(index),
			RevisionAfter: uint64(index + 1), ResourceDigest: "resource",
			OccurredAt: now.Add(time.Duration(index) * time.Second),
		}
		event = audit.Seal(event, previous)
		events = append(events, event)
		previous = event.Digest
	}
	return events
}

func TestVerifyAcceptsNormalChainIncludingRejection(t *testing.T) {
	verification := audit.Verify(sealedChain())
	if !verification.Valid || verification.CheckedEvents != 3 {
		t.Fatalf("unexpected verification: %+v", verification)
	}
}

func TestVerifyRejectsTamperedEvent(t *testing.T) {
	events := sealedChain()
	events[1].Actor = "tampered"
	verification := audit.Verify(events)
	if verification.Valid || verification.BrokenSequence != 2 {
		t.Fatalf("tamper was not located: %+v", verification)
	}
}

func TestVerifyRejectsSequenceGap(t *testing.T) {
	events := sealedChain()
	events[1].Sequence = 9
	verification := audit.Verify(events)
	if verification.Valid || verification.CheckedEvents != 1 {
		t.Fatalf("gap was not detected: %+v", verification)
	}
}

func TestEmptyChainIsValid(t *testing.T) {
	verification := audit.Verify(nil)
	if !verification.Valid || verification.CheckedEvents != 0 {
		t.Fatalf("empty chain result: %+v", verification)
	}
}
