package sqlite_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	sqlite3 "modernc.org/sqlite"
	"water-pipeline-isolation-verification/domain"
	storesqlite "water-pipeline-isolation-verification/storage/sqlite"
)

func TestModel_WorkDetailUsesSingleSnapshot(t *testing.T) {
	type model struct {
		stage                 domain.WorkStage
		revision              uint64
		occupied, released    bool
		closeCount, openCount int
		streams               [3]uint64
		lock, finalized       bool
	}
	type testCase struct {
		name          string
		before, after model
	}

	cases := []testCase{
		{
			name:   "isolation start changes occupation with stage",
			before: model{stage: domain.StagePlanned, revision: 2, streams: [3]uint64{1, 0, 0}},
			after:  model{stage: domain.StageIsolating, revision: 3, occupied: true, streams: [3]uint64{1, 0, 0}},
		},
		{
			name:   "confirmation count changes with revision",
			before: model{stage: domain.StageIsolating, revision: 3, occupied: true, streams: [3]uint64{1, 0, 0}},
			after:  model{stage: domain.StageIsolating, revision: 4, occupied: true, closeCount: 1, streams: [3]uint64{1, 0, 0}},
		},
		{
			name:   "measurement stream changes with aggregate",
			before: model{stage: domain.StageIsolated, revision: 7, occupied: true, closeCount: 2, streams: [3]uint64{1, 0, 0}},
			after:  model{stage: domain.StageRestoreReady, revision: 8, occupied: true, closeCount: 2, streams: [3]uint64{1, 1, 0}},
		},
		{
			name:   "restoration lock appears with restoring stage",
			before: model{stage: domain.StageRestoreReady, revision: 8, occupied: true, closeCount: 2, streams: [3]uint64{1, 1, 0}},
			after:  model{stage: domain.StageRestoring, revision: 9, occupied: true, closeCount: 2, streams: [3]uint64{1, 1, 0}, lock: true},
		},
		{
			name:   "acceptance releases valve and finalizes lock",
			before: model{stage: domain.StageRestoring, revision: 13, occupied: true, closeCount: 2, openCount: 2, streams: [3]uint64{1, 1, 1}, lock: true},
			after:  model{stage: domain.StageAccepted, revision: 14, occupied: true, released: true, closeCount: 2, openCount: 2, streams: [3]uint64{1, 1, 1}, lock: true, finalized: true},
		},
	}

	for caseIndex, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			path := filepath.Join(t.TempDir(), "water.db")
			gateName := fmt.Sprintf("work_detail_snapshot_gate_%d_%d", time.Now().UnixNano(), caseIndex)
			entered := make(chan struct{})
			release := make(chan struct{})
			var enterOnce, releaseOnce sync.Once
			if err := sqlite3.RegisterScalarFunction(gateName, 0, func(_ *sqlite3.FunctionContext, _ []driver.Value) (driver.Value, error) {
				enterOnce.Do(func() {
					close(entered)
					<-release
				})
				return int64(1), nil
			}); err != nil {
				t.Fatal(err)
			}
			defer releaseOnce.Do(func() { close(release) })

			store, err := storesqlite.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()

			dsn := "file:" + filepath.ToSlash(path) + "?_foreign_keys=on&_journal_mode=WAL&_busy_timeout=0&_synchronous=FULL&_txlock=immediate"
			writer, err := sql.Open("sqlite", dsn)
			if err != nil {
				t.Fatal(err)
			}
			writer.SetMaxOpenConns(1)
			defer writer.Close()

			if _, err = writer.ExecContext(ctx, `
				INSERT INTO segments(id,name,location,enabled,revision) VALUES('segment-1','north','road',1,1);
				INSERT INTO valves(id,segment_id,field_number,enabled) VALUES('valve-1','segment-1','V-01',1);
				INSERT INTO works(id,segment_id,stage,revision,isolation_max_kpa,restore_tolerance_kpa,created_by,created_at)
					VALUES('work-1','segment-1','PLANNED',1,50,20,'planner','2026-08-20T12:00:00Z');
				INSERT INTO work_valves(work_id,valve_id) VALUES('work-1','valve-1');
				INSERT INTO measurement_streams(work_id,category,stream_version) VALUES
					('work-1','BASELINE',0),('work-1','ISOLATION',0),('work-1','RESTORATION',0);
			`); err != nil {
				t.Fatal(err)
			}

			type execer interface {
				ExecContext(context.Context, string, ...any) (sql.Result, error)
			}
			writeModel := func(target execer, state model, valveTable string) error {
				stamp := "2026-08-20T12:05:00Z"
				var occupied, released any
				if state.occupied {
					occupied = stamp
				}
				if state.released {
					released = "2026-08-20T13:00:00Z"
				}
				if _, err := target.ExecContext(ctx, `UPDATE works SET stage=?,revision=? WHERE id='work-1'`, state.stage, state.revision); err != nil {
					return err
				}
				if _, err := target.ExecContext(ctx, `UPDATE `+valveTable+` SET occupied_at=?,released_at=? WHERE work_id='work-1'`, occupied, released); err != nil {
					return err
				}
				if _, err := target.ExecContext(ctx, `DELETE FROM valve_confirmations WHERE work_id='work-1'`); err != nil {
					return err
				}
				for phase, count := range map[string]int{"ISOLATION_CLOSE": state.closeCount, "RESTORATION_OPEN": state.openCount} {
					observation := "CLOSED"
					if phase == "RESTORATION_OPEN" {
						observation = "OPEN"
					}
					for i := 0; i < count; i++ {
						if _, err := target.ExecContext(ctx, `INSERT INTO valve_confirmations(work_id,valve_id,phase,actor,observation,confirmed_at,counts) VALUES('work-1','valve-1',?,?,?,?,1)`, phase, fmt.Sprintf("operator-%s-%d", phase, i), observation, stamp); err != nil {
							return err
						}
					}
				}
				for i, category := range []string{"BASELINE", "ISOLATION", "RESTORATION"} {
					version := state.streams[i]
					var authority, measured any
					if version != 0 {
						authority = fmt.Sprintf("measurement-%s-%d", category, version)
						measured = stamp
					}
					if _, err := target.ExecContext(ctx, `UPDATE measurement_streams SET stream_version=?,authoritative_measurement_id=?,authoritative_measured_at=? WHERE work_id='work-1' AND category=?`, version, authority, measured, category); err != nil {
						return err
					}
				}
				if _, err := target.ExecContext(ctx, `DELETE FROM acceptance_locks WHERE work_id='work-1'`); err != nil {
					return err
				}
				if state.lock {
					var finalized any
					if state.finalized {
						finalized = "2026-08-20T13:00:00Z"
					}
					if _, err := target.ExecContext(ctx, `INSERT INTO acceptance_locks(work_id,token_digest,holder,fence_version,acquired_at,finalized_at) VALUES('work-1','digest','leader',7,?,?)`, stamp, finalized); err != nil {
						return err
					}
				}
				return nil
			}

			seedTx, err := writer.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			if err = writeModel(seedTx, tc.before, "work_valves"); err != nil {
				seedTx.Rollback()
				t.Fatal(err)
			}
			if err = seedTx.Commit(); err != nil {
				t.Fatal(err)
			}
			if _, err = writer.ExecContext(ctx, `ALTER TABLE work_valves RENAME TO work_valves_snapshot_data`); err != nil {
				t.Fatal(err)
			}
			if _, err = writer.ExecContext(ctx, `CREATE VIEW work_valves AS SELECT work_id,valve_id,occupied_at,released_at FROM work_valves_snapshot_data WHERE `+gateName+`()=1`); err != nil {
				t.Fatal(err)
			}

			type detailResult struct {
				detail domain.WorkDetail
				err    error
			}
			result := make(chan detailResult, 1)
			go func() {
				detail, detailErr := store.GetWorkDetail(ctx, "work-1")
				result <- detailResult{detail: detail, err: detailErr}
			}()

			select {
			case <-entered:
			case <-time.After(3 * time.Second):
				t.Fatal("detail read did not reach the valve snapshot gate")
			}

			mutationTx, mutationErr := writer.BeginTx(ctx, nil)
			if mutationErr == nil {
				mutationErr = writeModel(mutationTx, tc.after, "work_valves_snapshot_data")
				if mutationErr == nil {
					mutationErr = mutationTx.Commit()
				} else {
					mutationTx.Rollback()
				}
			}
			if mutationErr != nil && !strings.Contains(mutationErr.Error(), "locked") && !strings.Contains(mutationErr.Error(), "busy") {
				t.Fatalf("concurrent mutation failed unexpectedly: %v", mutationErr)
			}
			releaseOnce.Do(func() { close(release) })

			var got domain.WorkDetail
			select {
			case read := <-result:
				if read.err != nil {
					t.Fatal(read.err)
				}
				got = read.detail
			case <-time.After(3 * time.Second):
				t.Fatal("detail read remained blocked")
			}

			fingerprintModel := func(state model) string {
				lock := "none"
				if state.lock {
					lock = fmt.Sprintf("leader:7:final=%t", state.finalized)
				}
				return fmt.Sprintf("%s/%d|valves=valve-1|occupied=%t:released=%t:close=%d:open=%d|streams=BASELINE:%d:measurement-BASELINE-%d;ISOLATION:%d:measurement-ISOLATION-%d;RESTORATION:%d:measurement-RESTORATION-%d|lock=%s",
					state.stage, state.revision, state.occupied, state.released, state.closeCount, state.openCount,
					state.streams[0], state.streams[0], state.streams[1], state.streams[1], state.streams[2], state.streams[2], lock)
			}
			fingerprintDetail := func(detail domain.WorkDetail) string {
				valvePart := "missing"
				if len(detail.Valves) == 1 {
					valve := detail.Valves[0]
					valvePart = fmt.Sprintf("occupied=%t:released=%t:close=%d:open=%d", valve.OccupiedAt != nil, valve.ReleasedAt != nil, valve.CloseConfirmations, valve.OpenConfirmations)
				}
				streamParts := make([]string, 0, len(detail.Streams))
				for _, stream := range detail.Streams {
					authority := stream.AuthoritativeMeasurementID
					if authority == "" {
						authority = fmt.Sprintf("measurement-%s-0", stream.Category)
					}
					streamParts = append(streamParts, fmt.Sprintf("%s:%d:%s", stream.Category, stream.StreamVersion, authority))
				}
				lock := "none"
				if detail.Lock != nil {
					lock = fmt.Sprintf("%s:%d:final=%t", detail.Lock.Holder, detail.Lock.FenceVersion, detail.Lock.FinalizedAt != nil)
				}
				return fmt.Sprintf("%s/%d|valves=%s|%s|streams=%s|lock=%s", detail.Work.Stage, detail.Work.Revision, strings.Join(detail.Work.ValveIDs, ","), valvePart, strings.Join(streamParts, ";"), lock)
			}

			actual := fingerprintDetail(got)
			before := fingerprintModel(tc.before)
			after := fingerprintModel(tc.after)
			if actual != before && actual != after {
				t.Fatalf("detail combined different database snapshots\n got: %s\npre: %s\npost:%s", actual, before, after)
			}
		})
	}
}
