package workflow_test

import (
	"context"
	"testing"
	"time"

	"water-pipeline-isolation-verification/audit"
	"water-pipeline-isolation-verification/domain"
	"water-pipeline-isolation-verification/workflow"
)

type fixedClock struct{ value time.Time }

func (clock fixedClock) Now() time.Time { return clock.value }

type fixedIDs struct{ value string }

func (ids fixedIDs) NewID(string) (string, error) { return ids.value, nil }

func newService(t *testing.T) (*workflow.Service, *workflow.MemoryRepository) {
	t.Helper()
	repository := workflow.NewMemoryRepository()
	service, err := workflow.NewService(repository,
		fixedClock{time.Date(2026, 8, 20, 1, 2, 3, 0, time.UTC)}, fixedIDs{"work-fixed"})
	if err != nil {
		t.Fatal(err)
	}
	return service, repository
}

func TestCreateWorkPersistsPlanAndAuditAtomically(t *testing.T) {
	service, _ := newService(t)
	work, err := service.CreateWork(context.Background(), workflow.CreateWorkInput{
		SegmentID: "segment-1", ValveIDs: []string{"valve-a", "valve-b"},
		IsolationMaxKPa: 50, RestoreToleranceKPa: 20,
		Actor: "operator-a", IdempotencyKey: "request-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if work.Stage != domain.StagePlanned || work.Revision != 1 {
		t.Fatalf("unexpected work: %+v", work)
	}
	events, err := service.AuditEvents(context.Background(), work.ID, 0, 10)
	if err != nil || len(events) != 1 || events[0].Action != "WORK_CREATED" {
		t.Fatalf("unexpected audit events: %+v, %v", events, err)
	}
	if verification := audit.Verify(events); !verification.Valid {
		t.Fatalf("invalid audit chain: %+v", verification)
	}
}

func TestCreateWorkRejectsDuplicateValveWithoutPartialWrite(t *testing.T) {
	service, _ := newService(t)
	_, err := service.CreateWork(context.Background(), workflow.CreateWorkInput{
		SegmentID: "segment-1", ValveIDs: []string{"valve-a", "valve-a"},
		IsolationMaxKPa: 50, RestoreToleranceKPa: 20, Actor: "operator-a",
	})
	if err == nil || domain.ErrorCodeOf(err) != domain.CodeInvalidInput {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, getErr := service.GetWork(context.Background(), "work-fixed"); domain.ErrorCodeOf(getErr) != domain.CodeNotFound {
		t.Fatalf("invalid plan leaked into repository: %v", getErr)
	}
}

func TestRepositorySnapshotsDoNotAliasCallers(t *testing.T) {
	service, _ := newService(t)
	input := workflow.CreateWorkInput{
		SegmentID: "segment-1", ValveIDs: []string{"valve-a"},
		IsolationMaxKPa: 50, RestoreToleranceKPa: 20, Actor: "operator-a",
	}
	work, err := service.CreateWork(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	work.ValveIDs[0] = "changed"
	stored, err := service.GetWork(context.Background(), work.ID)
	if err != nil || stored.ValveIDs[0] != "valve-a" {
		t.Fatalf("stored snapshot was aliased: %+v, %v", stored, err)
	}
}

func TestAuditPaginationPreservesSequence(t *testing.T) {
	service, _ := newService(t)
	work, err := service.CreateWork(context.Background(), workflow.CreateWorkInput{
		SegmentID: "segment-1", ValveIDs: []string{"valve-a"}, Actor: "operator-a",
	})
	if err != nil {
		t.Fatal(err)
	}
	page, err := service.AuditEvents(context.Background(), work.ID, 0, 1)
	if err != nil || len(page) != 1 || page[0].Sequence != 1 {
		t.Fatalf("unexpected page: %+v, %v", page, err)
	}
}
