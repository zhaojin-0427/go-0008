package sqlite

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"

	"water-pipeline-isolation-verification/audit"
	"water-pipeline-isolation-verification/domain"
	"water-pipeline-isolation-verification/workflow"
)

// SubmitMeasurement appends exactly one stream version and conditionally promotes authority/stage.
func (s *Store) SubmitMeasurement(ctx context.Context, id string, input workflow.MeasurementInput) (workflow.MeasurementResult, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return workflow.MeasurementResult{}, err
	}
	defer tx.Rollback()
	work, err := getWorkTx(ctx, tx, input.WorkID)
	if err != nil {
		return workflow.MeasurementResult{}, err
	}
	if work.Stage == domain.StageAccepted {
		return workflow.MeasurementResult{}, domain.NewError(domain.CodeTerminalLocked, "accepted work is immutable")
	}
	if work.Revision != input.Mutation.ExpectedRevision {
		return workflow.MeasurementResult{}, domain.NewError(domain.CodeStaleRevision, "work revision is stale")
	}
	if err = measurementStageAllowed(work.Stage, input.Category); err != nil {
		return workflow.MeasurementResult{}, err
	}
	instrument, err := instrumentTx(ctx, tx, input.InstrumentID)
	if err != nil {
		return workflow.MeasurementResult{}, err
	}
	if err = instrument.ValidMeasurementTime(input.MeasuredAt, input.Mutation.At); err != nil {
		return workflow.MeasurementResult{}, err
	}
	var current uint64
	var authorityID string
	var authorityTime sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT stream_version,COALESCE(authoritative_measurement_id,''),authoritative_measured_at FROM measurement_streams WHERE work_id=? AND category=?`, input.WorkID, input.Category).Scan(&current, &authorityID, &authorityTime)
	if err != nil {
		return workflow.MeasurementResult{}, err
	}
	if current != input.ExpectedStreamVersion {
		return workflow.MeasurementResult{}, domain.NewError(domain.CodeStaleStream, "measurement stream version is stale")
	}
	var authorityAt *time.Time
	if authorityTime.Valid {
		parsed, parseErr := parseTime(authorityTime.String)
		if parseErr != nil {
			return workflow.MeasurementResult{}, parseErr
		}
		authorityAt = &parsed
	}
	status := domain.EvidenceStatus(input.MeasuredAt, authorityAt)
	within := true
	switch input.Category {
	case domain.MeasurementIsolation:
		within = domain.IsolationWithinLimit(input.ValueKPa, work.IsolationMaxKPa)
	case domain.MeasurementRestoration:
		baseline, baselineErr := baselineValue(ctx, tx, input.WorkID)
		if baselineErr != nil {
			return workflow.MeasurementResult{}, baselineErr
		}
		within = domain.RestorationWithinTolerance(input.ValueKPa, baseline, work.RestoreToleranceKPa)
		if err = verifyLockTx(ctx, tx, input.WorkID, input.Mutation.Actor, input.LockToken, input.FenceVersion); err != nil {
			return workflow.MeasurementResult{}, err
		}
	}
	measurement := domain.Measurement{ID: id, WorkID: input.WorkID, Category: input.Category, StreamVersion: current + 1, InstrumentID: input.InstrumentID, ValueKPa: input.ValueKPa, MeasuredAt: input.MeasuredAt.UTC(), ReceivedAt: input.Mutation.At.UTC(), Status: status, WithinLimit: within}
	_, err = tx.ExecContext(ctx, `INSERT INTO measurements(id,work_id,category,stream_version,instrument_id,value_kpa,measured_at,received_at,within_limit,status) VALUES(?,?,?,?,?,?,?,?,?,?)`, measurement.ID, measurement.WorkID, measurement.Category, measurement.StreamVersion, measurement.InstrumentID, measurement.ValueKPa, measurement.MeasuredAt.Format(timeFormat), measurement.ReceivedAt.Format(timeFormat), boolInt(within), measurement.Status)
	if err != nil {
		return workflow.MeasurementResult{}, sqliteError(err, "measurement identity or stream version conflicts")
	}
	if status == domain.MeasurementAuthoritative {
		_, err = tx.ExecContext(ctx, `UPDATE measurement_streams SET stream_version=?,authoritative_measurement_id=?,authoritative_measured_at=? WHERE work_id=? AND category=? AND stream_version=?`, measurement.StreamVersion, measurement.ID, measurement.MeasuredAt.Format(timeFormat), input.WorkID, input.Category, current)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE measurement_streams SET stream_version=? WHERE work_id=? AND category=? AND stream_version=?`, measurement.StreamVersion, input.WorkID, input.Category, current)
	}
	if err != nil {
		return workflow.MeasurementResult{}, err
	}
	nextStage := work.Stage
	if status == domain.MeasurementAuthoritative && input.Category == domain.MeasurementIsolation {
		nextStage, err = domain.IsolationMeasurementStage(work.Stage, input.ValueKPa, work.IsolationMaxKPa)
		if err != nil {
			return workflow.MeasurementResult{}, err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE works SET stage=?,revision=revision+1 WHERE id=? AND revision=?`, nextStage, input.WorkID, work.Revision)
	if err != nil {
		return workflow.MeasurementResult{}, err
	}
	updated, err := getWorkTx(ctx, tx, input.WorkID)
	if err != nil {
		return workflow.MeasurementResult{}, err
	}
	event, err := auditFor(updated, "MEASUREMENT_SUBMITTED", audit.ResultSucceeded, input.Mutation.Actor, input.Mutation.IdempotencyKey, work.Revision, updated.Revision, input.Mutation.At.Format(timeFormat))
	if err != nil {
		return workflow.MeasurementResult{}, err
	}
	if err = appendAudit(ctx, tx, event); err != nil {
		return workflow.MeasurementResult{}, err
	}
	if err = tx.Commit(); err != nil {
		return workflow.MeasurementResult{}, err
	}
	return workflow.MeasurementResult{Measurement: measurement, Work: updated, Promoted: status == domain.MeasurementAuthoritative}, nil
}

func measurementStageAllowed(stage domain.WorkStage, category domain.MeasurementCategory) error {
	switch category {
	case domain.MeasurementBaseline:
		if stage != domain.StagePlanned {
			return domain.NewError(domain.CodeInvalidStage, "baseline is only accepted while planned")
		}
	case domain.MeasurementIsolation:
		if stage != domain.StageIsolated && stage != domain.StageRetestRequired && stage != domain.StageRestoreReady && stage != domain.StageRestoring {
			return domain.NewError(domain.CodeInvalidStage, "isolation measurement is not allowed")
		}
	case domain.MeasurementRestoration:
		if stage != domain.StageRestoring {
			return domain.NewError(domain.CodeInvalidStage, "restoration measurement is not allowed")
		}
	default:
		return domain.NewError(domain.CodeInvalidInput, "measurement category is invalid")
	}
	return nil
}

func instrumentTx(ctx context.Context, tx *sql.Tx, id string) (domain.Instrument, error) {
	var instrument domain.Instrument
	var from, until string
	var enabled int
	err := tx.QueryRowContext(ctx, `SELECT id,serial_number,calibrated_from,calibrated_until,revision,enabled FROM instruments WHERE id=?`, id).Scan(&instrument.ID, &instrument.SerialNumber, &from, &until, &instrument.Revision, &enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return instrument, domain.NewError(domain.CodeNotFound, "instrument was not found")
	}
	if err != nil {
		return instrument, err
	}
	instrument.CalibratedFrom, err = parseTime(from)
	if err != nil {
		return instrument, err
	}
	instrument.CalibratedUntil, err = parseTime(until)
	instrument.Enabled = enabled != 0
	return instrument, err
}

func baselineValue(ctx context.Context, tx *sql.Tx, workID string) (domain.PressureKPa, error) {
	var value domain.PressureKPa
	err := tx.QueryRowContext(ctx, `SELECT m.value_kpa FROM measurement_streams ms JOIN measurements m ON m.id=ms.authoritative_measurement_id WHERE ms.work_id=? AND ms.category='BASELINE'`, workID).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, domain.NewError(domain.CodePrecondition, "authoritative baseline is required")
	}
	return value, err
}

func tokenDigest(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:])
}

func verifyLockTx(ctx context.Context, tx *sql.Tx, workID, actor, token string, fence uint64) error {
	var digest, holder string
	var current uint64
	var finalized sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT token_digest,holder,fence_version,finalized_at FROM acceptance_locks WHERE work_id=?`, workID).Scan(&digest, &holder, &current, &finalized)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.NewError(domain.CodePrecondition, "acceptance lock is required")
	}
	if err != nil {
		return err
	}
	if finalized.Valid || digest != tokenDigest(token) || holder != actor || current != fence {
		return domain.NewError(domain.CodeLockMismatch, "acceptance lock credential does not match")
	}
	return nil
}
