package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"water-pipeline-isolation-verification/audit"
	"water-pipeline-isolation-verification/domain"
	"water-pipeline-isolation-verification/workflow"
)

// StartRestoration wins a single persistent lock and advances by conditional transaction.
func (s *Store) StartRestoration(ctx context.Context, id string, change workflow.Mutation, token string) (workflow.RestorationResult, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return workflow.RestorationResult{}, err
	}
	defer tx.Rollback()
	work, err := getWorkTx(ctx, tx, id)
	if err != nil {
		return workflow.RestorationResult{}, err
	}
	if work.Stage == domain.StageAccepted {
		return workflow.RestorationResult{}, domain.NewError(domain.CodeTerminalLocked, "accepted work is immutable")
	}
	if work.Revision != change.ExpectedRevision {
		return workflow.RestorationResult{}, domain.NewError(domain.CodeStaleRevision, "work revision is stale")
	}
	if work.Stage != domain.StageRestoreReady {
		return workflow.RestorationResult{}, domain.NewError(domain.CodeInvalidStage, "restoration is not ready")
	}
	fence := uint64(1)
	var previous uint64
	err = tx.QueryRowContext(ctx, `SELECT fence_version FROM acceptance_locks WHERE work_id=?`, id).Scan(&previous)
	if err == nil {
		fence = previous + 1
	} else if !errors.Is(err, sql.ErrNoRows) {
		return workflow.RestorationResult{}, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO acceptance_locks(work_id,token_digest,holder,fence_version,acquired_at) VALUES(?,?,?,?,?)`, id, tokenDigest(token), change.Actor, fence, change.At.Format(timeFormat))
	if err != nil {
		return workflow.RestorationResult{}, sqliteError(err, "restoration lock was already acquired")
	}
	result, err := tx.ExecContext(ctx, `UPDATE works SET stage='RESTORING',revision=revision+1,restoration_started_at=? WHERE id=? AND stage='RESTORE_READY' AND revision=?`, change.At.Format(timeFormat), id, work.Revision)
	if err != nil {
		return workflow.RestorationResult{}, err
	}
	changed, _ := result.RowsAffected()
	if changed != 1 {
		return workflow.RestorationResult{}, domain.NewError(domain.CodeConflict, "restoration lock competition was lost")
	}
	updated, err := getWorkTx(ctx, tx, id)
	if err != nil {
		return workflow.RestorationResult{}, err
	}
	event, err := auditFor(updated, "RESTORATION_STARTED", audit.ResultSucceeded, change.Actor, change.IdempotencyKey, work.Revision, updated.Revision, change.At.Format(timeFormat))
	if err != nil {
		return workflow.RestorationResult{}, err
	}
	if err = appendAudit(ctx, tx, event); err != nil {
		return workflow.RestorationResult{}, err
	}
	if err = tx.Commit(); err != nil {
		return workflow.RestorationResult{}, err
	}
	return workflow.RestorationResult{Work: updated, LockToken: token, FenceVersion: fence}, nil
}

// Accept verifies lock, valve checks, and authoritative restoration pressure before finalizing.
func (s *Store) Accept(ctx context.Context, id string, change workflow.Mutation, token string, fence uint64) (domain.Work, error) {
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
	if work.Stage != domain.StageRestoring {
		return domain.Work{}, domain.NewError(domain.CodeInvalidStage, "work is not restoring")
	}
	if err = verifyLockTx(ctx, tx, id, change.Actor, token, fence); err != nil {
		return domain.Work{}, err
	}
	var incomplete int
	err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM work_valves wv WHERE wv.work_id=? AND (SELECT COUNT(*) FROM valve_confirmations vc WHERE vc.work_id=wv.work_id AND vc.valve_id=wv.valve_id AND vc.phase='RESTORATION_OPEN' AND vc.counts=1)<2`, id).Scan(&incomplete)
	if err != nil {
		return domain.Work{}, err
	}
	if incomplete != 0 {
		return domain.Work{}, domain.NewError(domain.CodePrecondition, "two open confirmations are required for every valve")
	}
	var qualified int
	err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM measurement_streams ms JOIN measurements m ON m.id=ms.authoritative_measurement_id WHERE ms.work_id=? AND ms.category='RESTORATION' AND m.within_limit=1`, id).Scan(&qualified)
	if err != nil {
		return domain.Work{}, err
	}
	if qualified != 1 {
		return domain.Work{}, domain.NewError(domain.CodePrecondition, "qualified authoritative restoration pressure is required")
	}
	result, err := tx.ExecContext(ctx, `UPDATE works SET stage='ACCEPTED',revision=revision+1,accepted_at=? WHERE id=? AND stage='RESTORING' AND revision=?`, change.At.Format(timeFormat), id, work.Revision)
	if err != nil {
		return domain.Work{}, err
	}
	changed, _ := result.RowsAffected()
	if changed != 1 {
		return domain.Work{}, domain.NewError(domain.CodeConflict, "acceptance competition was lost")
	}
	if _, err = tx.ExecContext(ctx, `UPDATE work_valves SET released_at=? WHERE work_id=? AND released_at IS NULL`, change.At.Format(timeFormat), id); err != nil {
		return domain.Work{}, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE acceptance_locks SET finalized_at=? WHERE work_id=? AND fence_version=?`, change.At.Format(timeFormat), id, fence); err != nil {
		return domain.Work{}, err
	}
	updated, err := getWorkTx(ctx, tx, id)
	if err != nil {
		return domain.Work{}, err
	}
	event, err := auditFor(updated, "WORK_ACCEPTED", audit.ResultSucceeded, change.Actor, change.IdempotencyKey, work.Revision, updated.Revision, change.At.Format(timeFormat))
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
