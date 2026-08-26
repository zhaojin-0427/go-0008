package audit

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"
)

// Result is the stable outcome recorded for a business decision.
type Result string

const (
	ResultSucceeded Result = "SUCCEEDED"
	ResultRejected  Result = "REJECTED"
)

// Event is one immutable link in a per-work audit chain.
type Event struct {
	WorkID         string    `json:"work_id"`
	Sequence       uint64    `json:"sequence"`
	Action         string    `json:"action"`
	Result         Result    `json:"result"`
	Actor          string    `json:"actor"`
	RevisionBefore uint64    `json:"revision_before"`
	RevisionAfter  uint64    `json:"revision_after"`
	IdempotencyKey string    `json:"idempotency_key,omitempty"`
	ResourceDigest string    `json:"resource_digest"`
	PreviousDigest string    `json:"previous_digest"`
	Digest         string    `json:"digest"`
	OccurredAt     time.Time `json:"occurred_at"`
}

type digestPayload struct {
	WorkID         string `json:"work_id"`
	Sequence       uint64 `json:"sequence"`
	Action         string `json:"action"`
	Result         Result `json:"result"`
	Actor          string `json:"actor"`
	RevisionBefore uint64 `json:"revision_before"`
	RevisionAfter  uint64 `json:"revision_after"`
	IdempotencyKey string `json:"idempotency_key"`
	ResourceDigest string `json:"resource_digest"`
	PreviousDigest string `json:"previous_digest"`
	OccurredAt     string `json:"occurred_at"`
}

// Seal links an event to the prior digest and computes its canonical SHA-256 digest.
func Seal(event Event, previousDigest string) Event {
	event.OccurredAt = event.OccurredAt.UTC()
	event.PreviousDigest = previousDigest
	payload := digestPayload{
		WorkID: event.WorkID, Sequence: event.Sequence, Action: event.Action,
		Result: event.Result, Actor: event.Actor, RevisionBefore: event.RevisionBefore,
		RevisionAfter: event.RevisionAfter, IdempotencyKey: event.IdempotencyKey,
		ResourceDigest: event.ResourceDigest, PreviousDigest: event.PreviousDigest,
		OccurredAt: event.OccurredAt.Format(time.RFC3339Nano),
	}
	encoded, _ := json.Marshal(payload)
	digest := sha256.Sum256(encoded)
	event.Digest = hex.EncodeToString(digest[:])
	return event
}

// ResourceDigest returns a stable SHA-256 digest for canonical JSON resource bytes.
func ResourceDigest(resource any) (string, error) {
	encoded, err := json.Marshal(resource)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}
