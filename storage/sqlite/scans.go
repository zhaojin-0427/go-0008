package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"water-pipeline-isolation-verification/domain"
)

type scanner interface{ Scan(...any) error }

func scanWork(row scanner) (domain.Work, error) {
	var work domain.Work
	var stage, created string
	var isolationStarted, isolated, restorationStarted, accepted sql.NullString
	err := row.Scan(&work.ID, &work.SegmentID, &stage, &work.Revision, &work.IsolationMaxKPa,
		&work.RestoreToleranceKPa, &work.CreatedBy, &created, &isolationStarted, &isolated, &restorationStarted, &accepted)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Work{}, domain.NewError(domain.CodeNotFound, "work was not found")
	}
	if err != nil {
		return domain.Work{}, err
	}
	work.Stage = domain.WorkStage(stage)
	work.CreatedAt, err = parseTime(created)
	if err != nil {
		return domain.Work{}, err
	}
	if work.IsolationStartedAt, err = nullableTime(isolationStarted); err != nil {
		return domain.Work{}, err
	}
	if work.IsolatedAt, err = nullableTime(isolated); err != nil {
		return domain.Work{}, err
	}
	if work.RestorationStartedAt, err = nullableTime(restorationStarted); err != nil {
		return domain.Work{}, err
	}
	if work.AcceptedAt, err = nullableTime(accepted); err != nil {
		return domain.Work{}, err
	}
	return work, nil
}

const workColumns = `id,segment_id,stage,revision,isolation_max_kpa,restore_tolerance_kpa,created_by,created_at,
	isolation_started_at,isolated_at,restoration_started_at,accepted_at`

func getWorkTx(ctx context.Context, tx *sql.Tx, id string) (domain.Work, error) {
	work, err := scanWork(tx.QueryRowContext(ctx, `SELECT `+workColumns+` FROM works WHERE id=?`, id))
	if err != nil {
		return domain.Work{}, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT valve_id FROM work_valves WHERE work_id=? ORDER BY valve_id`, id)
	if err != nil {
		return domain.Work{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var valve string
		if err := rows.Scan(&valve); err != nil {
			return domain.Work{}, err
		}
		work.ValveIDs = append(work.ValveIDs, valve)
	}
	return work, rows.Err()
}

func (s *Store) GetWork(ctx context.Context, id string) (domain.Work, error) {
	work, err := scanWork(s.db.QueryRowContext(ctx, `SELECT `+workColumns+` FROM works WHERE id=?`, id))
	if err != nil {
		return domain.Work{}, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT valve_id FROM work_valves WHERE work_id=? ORDER BY valve_id`, id)
	if err != nil {
		return domain.Work{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var valve string
		if err := rows.Scan(&valve); err != nil {
			return domain.Work{}, err
		}
		work.ValveIDs = append(work.ValveIDs, valve)
	}
	return work, rows.Err()
}
