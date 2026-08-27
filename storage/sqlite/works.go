package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"water-pipeline-isolation-verification/audit"
	"water-pipeline-isolation-verification/domain"
	"water-pipeline-isolation-verification/workflow"
)

// CreateWork persists a valid plan, three empty evidence streams, valve membership, and audit atomically.
func (s *Store) CreateWork(ctx context.Context, work domain.Work, event audit.Event) error {
	if err := work.ValidatePlan(); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var enabled int
	if err := tx.QueryRowContext(ctx, `SELECT enabled FROM segments WHERE id=?`, work.SegmentID).Scan(&enabled); errors.Is(err, sql.ErrNoRows) {
		return domain.NewError(domain.CodeNotFound, "segment was not found")
	} else if err != nil {
		return err
	}
	if enabled == 0 {
		return domain.NewError(domain.CodeConflict, "segment is disabled")
	}
	for _, valveID := range work.ValveIDs {
		var segment string
		var valveEnabled int
		err := tx.QueryRowContext(ctx, `SELECT segment_id,enabled FROM valves WHERE id=?`, valveID).Scan(&segment, &valveEnabled)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.NewError(domain.CodeNotFound, "valve was not found")
		}
		if err != nil {
			return err
		}
		if segment != work.SegmentID || valveEnabled == 0 {
			return domain.NewError(domain.CodeConflict, "valve is unavailable for this segment")
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO works(id,segment_id,stage,revision,isolation_max_kpa,restore_tolerance_kpa,created_by,created_at) VALUES(?,?,?,?,?,?,?,?)`, work.ID, work.SegmentID, work.Stage, work.Revision, work.IsolationMaxKPa, work.RestoreToleranceKPa, work.CreatedBy, work.CreatedAt.UTC().Format(timeFormat))
	if err != nil {
		return sqliteError(err, "work identity already exists")
	}
	for _, valveID := range work.ValveIDs {
		if _, err = tx.ExecContext(ctx, `INSERT INTO work_valves(work_id,valve_id) VALUES(?,?)`, work.ID, valveID); err != nil {
			return err
		}
	}
	for _, category := range []domain.MeasurementCategory{domain.MeasurementBaseline, domain.MeasurementIsolation, domain.MeasurementRestoration} {
		if _, err = tx.ExecContext(ctx, `INSERT INTO measurement_streams(work_id,category,stream_version) VALUES(?,?,0)`, work.ID, category); err != nil {
			return err
		}
	}
	if err = appendAudit(ctx, tx, event); err != nil {
		return err
	}
	return tx.Commit()
}

// UpdatePlan conditionally replaces planned valves and thresholds.
func (s *Store) UpdatePlan(ctx context.Context, id string, revision uint64, valves []string, maximum, tolerance domain.PressureKPa, actor string, at time.Time) (domain.Work, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Work{}, err
	}
	defer tx.Rollback()
	work, err := getWorkTx(ctx, tx, id)
	if err != nil {
		return domain.Work{}, err
	}
	if work.Stage == domain.StageAccepted {
		return domain.Work{}, domain.NewError(domain.CodeTerminalLocked, "accepted work is immutable")
	}
	if work.Revision != revision {
		return domain.Work{}, domain.NewError(domain.CodeStaleRevision, "work revision is stale")
	}
	if work.Stage != domain.StagePlanned {
		return domain.Work{}, domain.NewError(domain.CodeInvalidStage, "only planned work can be edited")
	}
	seen := map[string]bool{}
	for _, valve := range valves {
		if valve == "" || seen[valve] {
			return domain.Work{}, domain.NewError(domain.CodeInvalidInput, "valve identities must be nonempty and unique")
		}
		seen[valve] = true
		var segment string
		var enabled int
		if err := tx.QueryRowContext(ctx, `SELECT segment_id,enabled FROM valves WHERE id=?`, valve).Scan(&segment, &enabled); err != nil {
			return domain.Work{}, domain.NewError(domain.CodeNotFound, "valve was not found")
		}
		if segment != work.SegmentID || enabled == 0 {
			return domain.Work{}, domain.NewError(domain.CodeConflict, "valve is unavailable for segment")
		}
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM work_valves WHERE work_id=?`, id); err != nil {
		return domain.Work{}, err
	}
	for _, valve := range valves {
		if _, err = tx.ExecContext(ctx, `INSERT INTO work_valves(work_id,valve_id) VALUES(?,?)`, id, valve); err != nil {
			return domain.Work{}, err
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE works SET isolation_max_kpa=?,restore_tolerance_kpa=?,revision=revision+1 WHERE id=?`, maximum, tolerance, id); err != nil {
		return domain.Work{}, err
	}
	updated, err := getWorkTx(ctx, tx, id)
	if err != nil {
		return domain.Work{}, err
	}
	event, err := auditFor(updated, "PLAN_UPDATED", audit.ResultSucceeded, actor, "", revision, updated.Revision, at.UTC().Format(timeFormat))
	if err != nil {
		return domain.Work{}, err
	}
	if err = appendAudit(ctx, tx, event); err != nil {
		return domain.Work{}, err
	}
	if err = tx.Commit(); err != nil {
		return domain.Work{}, err
	}
	return updated, nil
}

// StartIsolation acquires all physical valve occupations in the same transaction.
func (s *Store) StartIsolation(ctx context.Context, id string, change workflow.Mutation) (domain.Work, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Work{}, err
	}
	defer tx.Rollback()
	work, err := getWorkTx(ctx, tx, id)
	if err != nil {
		return domain.Work{}, err
	}
	if work.Stage == domain.StageAccepted {
		return domain.Work{}, domain.NewError(domain.CodeTerminalLocked, "accepted work is immutable")
	}
	if work.Revision != change.ExpectedRevision {
		return domain.Work{}, domain.NewError(domain.CodeStaleRevision, "work revision is stale")
	}
	if work.Stage != domain.StagePlanned {
		return domain.Work{}, domain.NewError(domain.CodeInvalidStage, "isolation can only start from planned")
	}
	var baseline string
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE(authoritative_measurement_id,'') FROM measurement_streams WHERE work_id=? AND category='BASELINE'`, id).Scan(&baseline); err != nil {
		return domain.Work{}, err
	}
	if baseline == "" {
		return domain.Work{}, domain.NewError(domain.CodePrecondition, "authoritative baseline is required")
	}
	for _, valve := range work.ValveIDs {
		result, execErr := tx.ExecContext(ctx, `UPDATE work_valves SET occupied_at=? WHERE work_id=? AND valve_id=? AND occupied_at IS NULL`, change.At.Format(timeFormat), id, valve)
		if execErr != nil {
			return domain.Work{}, sqliteError(execErr, "a valve is occupied by another work")
		}
		changed, _ := result.RowsAffected()
		if changed != 1 {
			return domain.Work{}, domain.NewError(domain.CodeConflict, "valve occupation could not be acquired")
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE works SET stage='ISOLATING',revision=revision+1,isolation_started_at=? WHERE id=?`, change.At.Format(timeFormat), id); err != nil {
		return domain.Work{}, err
	}
	updated, err := getWorkTx(ctx, tx, id)
	if err != nil {
		return domain.Work{}, err
	}
	event, err := auditFor(updated, "ISOLATION_STARTED", audit.ResultSucceeded, change.Actor, change.IdempotencyKey, work.Revision, updated.Revision, change.At.Format(timeFormat))
	if err != nil {
		return domain.Work{}, err
	}
	if err = appendAudit(ctx, tx, event); err != nil {
		return domain.Work{}, err
	}
	if err = tx.Commit(); err != nil {
		return domain.Work{}, err
	}
	return updated, nil
}

// GetWorkDetail reconstructs all restart-sensitive work state.
// All four reads run in one read transaction so the aggregate, valve occupations,
// measurement streams, and acceptance lock share a single WAL snapshot; a
// concurrent mutation (e.g. StartIsolation) cannot commit between them and
// yield stage/revision from before the occupation alongside occupied_at from
// after it.
func (s *Store) GetWorkDetail(ctx context.Context, id string) (domain.WorkDetail, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.WorkDetail{}, err
	}
	defer tx.Rollback()

	work, err := getWorkTx(ctx, tx, id)
	if err != nil {
		return domain.WorkDetail{}, err
	}
	detail := domain.WorkDetail{Work: work}
	rows, err := tx.QueryContext(ctx, `SELECT wv.valve_id,wv.occupied_at,wv.released_at,
		COALESCE(SUM(CASE WHEN vc.phase='ISOLATION_CLOSE' AND vc.counts=1 THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN vc.phase='RESTORATION_OPEN' AND vc.counts=1 THEN 1 ELSE 0 END),0)
		FROM work_valves wv LEFT JOIN valve_confirmations vc ON vc.work_id=wv.work_id AND vc.valve_id=wv.valve_id WHERE wv.work_id=? GROUP BY wv.valve_id,wv.occupied_at,wv.released_at ORDER BY wv.valve_id`, id)
	if err != nil {
		return detail, err
	}
	for rows.Next() {
		var state domain.WorkValveState
		var occupied, released sql.NullString
		if err := rows.Scan(&state.ValveID, &occupied, &released, &state.CloseConfirmations, &state.OpenConfirmations); err != nil {
			rows.Close()
			return detail, err
		}
		state.OccupiedAt, _ = nullableTime(occupied)
		state.ReleasedAt, _ = nullableTime(released)
		detail.Valves = append(detail.Valves, state)
	}
	if err = rows.Close(); err != nil {
		return detail, err
	}
	streamRows, err := tx.QueryContext(ctx, `SELECT category,stream_version,COALESCE(authoritative_measurement_id,''),authoritative_measured_at FROM measurement_streams WHERE work_id=? ORDER BY category`, id)
	if err != nil {
		return detail, err
	}
	for streamRows.Next() {
		var stream domain.MeasurementStream
		var category string
		var measured sql.NullString
		stream.WorkID = id
		if err := streamRows.Scan(&category, &stream.StreamVersion, &stream.AuthoritativeMeasurementID, &measured); err != nil {
			streamRows.Close()
			return detail, err
		}
		stream.Category = domain.MeasurementCategory(category)
		stream.AuthoritativeMeasuredAt, _ = nullableTime(measured)
		detail.Streams = append(detail.Streams, stream)
	}
	if err = streamRows.Close(); err != nil {
		return detail, err
	}
	var lock domain.AcceptanceLock
	var acquired string
	var finalized sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT holder,fence_version,acquired_at,finalized_at FROM acceptance_locks WHERE work_id=?`, id).Scan(&lock.Holder, &lock.FenceVersion, &acquired, &finalized)
	if err == nil {
		lock.WorkID = id
		lock.AcquiredAt, _ = parseTime(acquired)
		lock.FinalizedAt, _ = nullableTime(finalized)
		detail.Lock = &lock
	} else if !errors.Is(err, sql.ErrNoRows) {
		return detail, fmt.Errorf("load acceptance lock: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return detail, err
	}
	return detail, nil
}
