package sqlite

import (
	"context"

	"water-pipeline-isolation-verification/audit"
	"water-pipeline-isolation-verification/domain"
	"water-pipeline-isolation-verification/workflow"
)

// ConfirmValve records immutable evidence and advances after every valve has two valid actors.
func (s *Store) ConfirmValve(ctx context.Context, input workflow.ConfirmationInput) (workflow.ConfirmationResult, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return workflow.ConfirmationResult{}, err
	}
	defer tx.Rollback()
	work, err := getWorkTx(ctx, tx, input.WorkID)
	if err != nil {
		return workflow.ConfirmationResult{}, err
	}
	if work.Stage == domain.StageAccepted {
		return workflow.ConfirmationResult{}, domain.NewError(domain.CodeTerminalLocked, "accepted work is immutable")
	}
	if work.Revision != input.Mutation.ExpectedRevision {
		return workflow.ConfirmationResult{}, domain.NewError(domain.CodeStaleRevision, "work revision is stale")
	}
	wantStage := domain.StageIsolating
	if input.Phase == domain.PhaseRestorationOpen {
		wantStage = domain.StageRestoring
	}
	if work.Stage != wantStage {
		return workflow.ConfirmationResult{}, domain.NewError(domain.CodeInvalidStage, "confirmation phase does not match work stage")
	}
	var member int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM work_valves WHERE work_id=? AND valve_id=? AND occupied_at IS NOT NULL AND released_at IS NULL`, input.WorkID, input.ValveID).Scan(&member); err != nil {
		return workflow.ConfirmationResult{}, err
	}
	if member != 1 {
		return workflow.ConfirmationResult{}, domain.NewError(domain.CodeConflict, "valve is not actively occupied by work")
	}
	confirmation := domain.ValveConfirmation{WorkID: input.WorkID, ValveID: input.ValveID, Phase: input.Phase, Actor: input.Mutation.Actor, Observation: input.Observation, ConfirmedAt: input.Mutation.At}
	counted := confirmation.Counts()
	advanced := false
	updated := work
	if counted {
		_, err = tx.ExecContext(ctx, `INSERT INTO valve_confirmations(work_id,valve_id,phase,actor,observation,confirmed_at,counts) VALUES(?,?,?,?,?,?,?)`, confirmation.WorkID, confirmation.ValveID, confirmation.Phase, confirmation.Actor, confirmation.Observation, confirmation.ConfirmedAt.Format(timeFormat), boolInt(counted))
		if err != nil {
			return workflow.ConfirmationResult{}, sqliteError(err, "actor already confirmed this valve and phase")
		}
		var incomplete int
		err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM work_valves wv WHERE wv.work_id=? AND (SELECT COUNT(*) FROM valve_confirmations vc WHERE vc.work_id=wv.work_id AND vc.valve_id=wv.valve_id AND vc.phase=? AND vc.counts=1)<2`, input.WorkID, input.Phase).Scan(&incomplete)
		if err != nil {
			return workflow.ConfirmationResult{}, err
		}
		if incomplete == 0 {
			next := domain.StageIsolated
			if input.Phase == domain.PhaseRestorationOpen {
				next = domain.StageRestoring
			}
			if next != work.Stage {
				timestampColumn := "isolated_at"
				if input.Phase == domain.PhaseRestorationOpen {
					timestampColumn = "restoration_started_at"
				}
				query := `UPDATE works SET stage=?,revision=revision+1,` + timestampColumn + `=? WHERE id=? AND revision=?`
				result, execErr := tx.ExecContext(ctx, query, next, input.Mutation.At.Format(timeFormat), input.WorkID, work.Revision)
				if execErr != nil {
					return workflow.ConfirmationResult{}, execErr
				}
				changed, _ := result.RowsAffected()
				advanced = changed == 1
				if advanced {
					updated, err = getWorkTx(ctx, tx, input.WorkID)
					if err != nil {
						return workflow.ConfirmationResult{}, err
					}
				}
			}
		}
	}
	resultName := audit.ResultSucceeded
	if !counted {
		resultName = audit.ResultRejected
	}
	event, err := auditFor(updated, "VALVE_CONFIRMED", resultName, input.Mutation.Actor, input.Mutation.IdempotencyKey, work.Revision, updated.Revision, input.Mutation.At.Format(timeFormat))
	if err != nil {
		return workflow.ConfirmationResult{}, err
	}
	if err = appendAudit(ctx, tx, event); err != nil {
		return workflow.ConfirmationResult{}, err
	}
	if err = tx.Commit(); err != nil {
		return workflow.ConfirmationResult{}, err
	}
	return workflow.ConfirmationResult{Confirmation: confirmation, Counted: counted, Advanced: advanced, Work: updated}, nil
}
