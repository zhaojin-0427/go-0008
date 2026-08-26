package sqlite_test

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"water-pipeline-isolation-verification/domain"
	"water-pipeline-isolation-verification/storage/sqlite"
	"water-pipeline-isolation-verification/workflow"
)

type integrationClock struct{ now time.Time }

func (c integrationClock) Now() time.Time { return c.now }

type sequenceIDs struct{ next int }

func (g *sequenceIDs) NewID(prefix string) (string, error) {
	g.next++
	return fmt.Sprintf("%s-%d", prefix, g.next), nil
}

type fixedTokens struct{}

func (fixedTokens) NewToken() (string, error) { return "fixed-acceptance-token", nil }

type fixture struct {
	service    *workflow.Service
	store      *sqlite.Store
	now        time.Time
	segment    domain.Segment
	valves     []domain.Valve
	instrument domain.Instrument
}

func newFixture(t *testing.T, path string) *fixture {
	t.Helper()
	store, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 8, 20, 12, 0, 0, 0, time.UTC)
	service, err := workflow.NewServiceWithTokens(store, integrationClock{now}, &sequenceIDs{}, fixedTokens{})
	if err != nil {
		t.Fatal(err)
	}
	segment, err := service.CreateSegment(context.Background(), "北区干管", "建设路")
	if err != nil {
		t.Fatal(err)
	}
	v1, err := service.CreateValve(context.Background(), segment.ID, "V-01")
	if err != nil {
		t.Fatal(err)
	}
	v2, err := service.CreateValve(context.Background(), segment.ID, "V-02")
	if err != nil {
		t.Fatal(err)
	}
	instrument, err := service.CreateInstrument(context.Background(), "P-100", now.Add(-24*time.Hour), now.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{service: service, store: store, now: now, segment: segment, valves: []domain.Valve{v1, v2}, instrument: instrument}
}

func (f *fixture) planned(t *testing.T, actor string) domain.Work {
	t.Helper()
	work, err := f.service.CreateWork(context.Background(), workflow.CreateWorkInput{SegmentID: f.segment.ID, ValveIDs: []string{f.valves[0].ID, f.valves[1].ID}, IsolationMaxKPa: 50, RestoreToleranceKPa: 20, Actor: actor})
	if err != nil {
		t.Fatal(err)
	}
	baseline, err := f.service.SubmitMeasurement(context.Background(), workflow.MeasurementInput{WorkID: work.ID, Category: domain.MeasurementBaseline, ExpectedStreamVersion: 0, InstrumentID: f.instrument.ID, ValueKPa: 600, MeasuredAt: f.now.Add(-time.Hour), Mutation: workflow.Mutation{Actor: actor, ExpectedRevision: work.Revision}})
	if err != nil {
		t.Fatal(err)
	}
	return baseline.Work
}

func TestFullAcceptancePersistsAcrossRestartAndReleasesValves(t *testing.T) {
	path := filepath.Join(t.TempDir(), "water.db")
	f := newFixture(t, path)
	work := f.planned(t, "leader")
	work, err := f.service.StartIsolation(context.Background(), work.ID, work.Revision, "leader", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, valve := range f.valves {
		for _, actor := range []string{"closer-a", "closer-b"} {
			result, confirmErr := f.service.ConfirmValve(context.Background(), workflow.ConfirmationInput{WorkID: work.ID, ValveID: valve.ID, Phase: domain.PhaseIsolationClose, Observation: domain.ObservationClosed, Mutation: workflow.Mutation{Actor: actor, ExpectedRevision: work.Revision}})
			if confirmErr != nil {
				t.Fatal(confirmErr)
			}
			work = result.Work
		}
	}
	if work.Stage != domain.StageIsolated {
		t.Fatalf("close confirmations left stage %s", work.Stage)
	}
	isolation, err := f.service.SubmitMeasurement(context.Background(), workflow.MeasurementInput{WorkID: work.ID, Category: domain.MeasurementIsolation, ExpectedStreamVersion: 0, InstrumentID: f.instrument.ID, ValueKPa: 40, MeasuredAt: f.now.Add(-30 * time.Minute), Mutation: workflow.Mutation{Actor: "leader", ExpectedRevision: work.Revision}})
	if err != nil {
		t.Fatal(err)
	}
	lock, err := f.service.StartRestoration(context.Background(), work.ID, isolation.Work.Revision, "leader", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = f.store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	service, err := workflow.NewServiceWithTokens(reopened, integrationClock{f.now}, &sequenceIDs{}, fixedTokens{})
	if err != nil {
		t.Fatal(err)
	}
	work = lock.Work
	for _, valve := range f.valves {
		for _, actor := range []string{"opener-a", "opener-b"} {
			result, confirmErr := service.ConfirmValve(context.Background(), workflow.ConfirmationInput{WorkID: work.ID, ValveID: valve.ID, Phase: domain.PhaseRestorationOpen, Observation: domain.ObservationOpen, Mutation: workflow.Mutation{Actor: actor, ExpectedRevision: work.Revision}})
			if confirmErr != nil {
				t.Fatal(confirmErr)
			}
			work = result.Work
		}
	}
	restored, err := service.SubmitMeasurement(context.Background(), workflow.MeasurementInput{WorkID: work.ID, Category: domain.MeasurementRestoration, ExpectedStreamVersion: 0, InstrumentID: f.instrument.ID, ValueKPa: 615, MeasuredAt: f.now.Add(-10 * time.Minute), LockToken: lock.LockToken, FenceVersion: lock.FenceVersion, Mutation: workflow.Mutation{Actor: "leader", ExpectedRevision: work.Revision}})
	if err != nil {
		t.Fatal(err)
	}
	accepted, err := service.Accept(context.Background(), work.ID, restored.Work.Revision, "leader", "", lock.LockToken, lock.FenceVersion)
	if err != nil {
		t.Fatal(err)
	}
	if accepted.Stage != domain.StageAccepted {
		t.Fatalf("stage = %s", accepted.Stage)
	}
	detail, err := service.GetWorkDetail(context.Background(), work.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, valve := range detail.Valves {
		if valve.ReleasedAt == nil {
			t.Fatalf("valve %s remained occupied", valve.ValveID)
		}
	}
	verification, err := service.VerifyAudit(context.Background(), work.ID)
	if err != nil || !verification.Valid {
		t.Fatalf("audit verification %+v, %v", verification, err)
	}
	_, lockedErr := service.SubmitMeasurement(context.Background(), workflow.MeasurementInput{WorkID: work.ID, Category: domain.MeasurementRestoration, ExpectedStreamVersion: 1, InstrumentID: f.instrument.ID, ValueKPa: 600, MeasuredAt: f.now.Add(-time.Minute), LockToken: lock.LockToken, FenceVersion: lock.FenceVersion, Mutation: workflow.Mutation{Actor: "leader", ExpectedRevision: accepted.Revision}})
	if domain.ErrorCodeOf(lockedErr) != domain.CodeTerminalLocked {
		t.Fatalf("terminal measurement error = %v", lockedErr)
	}
	afterRejection, err := service.VerifyAudit(context.Background(), work.ID)
	if err != nil || !afterRejection.Valid || afterRejection.CheckedEvents != verification.CheckedEvents+1 {
		t.Fatalf("rejection was not appended: before=%+v after=%+v err=%v", verification, afterRejection, err)
	}
}

func TestValveConflictRollsBackEveryOccupation(t *testing.T) {
	f := newFixture(t, filepath.Join(t.TempDir(), "water.db"))
	defer f.store.Close()
	first := f.planned(t, "first")
	first, err := f.service.StartIsolation(context.Background(), first.ID, first.Revision, "first", "")
	if err != nil {
		t.Fatal(err)
	}
	second := f.planned(t, "second")
	_, err = f.service.StartIsolation(context.Background(), second.ID, second.Revision, "second", "")
	if domain.ErrorCodeOf(err) != domain.CodeConflict {
		t.Fatalf("error = %v", err)
	}
	detail, err := f.service.GetWorkDetail(context.Background(), second.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Work.Stage != domain.StagePlanned {
		t.Fatalf("stage changed to %s", detail.Work.Stage)
	}
	for _, valve := range detail.Valves {
		if valve.OccupiedAt != nil {
			t.Fatalf("partial occupation for %s", valve.ValveID)
		}
	}
	_ = first
}

func TestIdempotentResponseReplaysAfterDatabaseReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "water.db")
	store, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	record := workflow.IdempotencyRecord{Actor: "leader", Method: "POST", Path: "/api/works/w/restoration/start", Key: "same-key", RequestDigest: "digest"}
	existing, err := store.ClaimIdempotency(context.Background(), record, time.Now())
	if err != nil || existing != nil {
		t.Fatalf("claim %+v %v", existing, err)
	}
	record.ResponseStatus = 200
	record.ResponseBody = []byte(`{"lock_token":"secret"}`)
	if err = store.CompleteIdempotency(context.Background(), record); err != nil {
		t.Fatal(err)
	}
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	existing, err = reopened.ClaimIdempotency(context.Background(), record, time.Now())
	if err != nil || existing == nil || string(existing.ResponseBody) != string(record.ResponseBody) {
		t.Fatalf("replay %+v %v", existing, err)
	}
	different := record
	different.RequestDigest = "different"
	if _, err = reopened.ClaimIdempotency(context.Background(), different, time.Now()); domain.ErrorCodeOf(err) != domain.CodeIdempotency {
		t.Fatalf("different payload error = %v", err)
	}
}
