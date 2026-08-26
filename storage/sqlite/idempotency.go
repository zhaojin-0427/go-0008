package sqlite

import (
	"context"
	"database/sql"
	"time"

	"water-pipeline-isolation-verification/domain"
	"water-pipeline-isolation-verification/workflow"
)

// ClaimIdempotency creates PROCESSING or returns an exact completed response.
func (s *Store) ClaimIdempotency(ctx context.Context, record workflow.IdempotencyRecord, at time.Time) (*workflow.IdempotencyRecord, error) {
	result, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO idempotency_records(actor,method,normalized_path,idempotency_key,request_digest,processing_status,created_at) VALUES(?,?,?,?,?,'PROCESSING',?)`, record.Actor, record.Method, record.Path, record.Key, record.RequestDigest, at.Format(timeFormat))
	if err != nil {
		return nil, err
	}
	changed, _ := result.RowsAffected()
	if changed == 1 {
		return nil, nil
	}
	var existing workflow.IdempotencyRecord
	var status string
	var responseStatus sql.NullInt64
	var body []byte
	err = s.db.QueryRowContext(ctx, `SELECT actor,method,normalized_path,idempotency_key,request_digest,processing_status,response_status,response_body FROM idempotency_records WHERE actor=? AND method=? AND normalized_path=? AND idempotency_key=?`, record.Actor, record.Method, record.Path, record.Key).Scan(&existing.Actor, &existing.Method, &existing.Path, &existing.Key, &existing.RequestDigest, &status, &responseStatus, &body)
	if err != nil {
		return nil, err
	}
	if existing.RequestDigest != record.RequestDigest {
		return nil, domain.NewError(domain.CodeIdempotency, "idempotency key was used with a different request")
	}
	existing.Completed = status == "COMPLETED"
	existing.ResponseStatus = int(responseStatus.Int64)
	existing.ResponseBody = append([]byte(nil), body...)
	if existing.Completed {
		return &existing, nil
	}
	// A PROCESSING row can only survive a process interruption because the HTTP layer serializes claims.
	_, err = s.db.ExecContext(ctx, `UPDATE idempotency_records SET created_at=? WHERE actor=? AND method=? AND normalized_path=? AND idempotency_key=? AND processing_status='PROCESSING'`, at.Format(timeFormat), record.Actor, record.Method, record.Path, record.Key)
	return nil, err
}

// CompleteIdempotency stores exact status and JSON bytes for restart-safe replay.
func (s *Store) CompleteIdempotency(ctx context.Context, record workflow.IdempotencyRecord) error {
	result, err := s.db.ExecContext(ctx, `UPDATE idempotency_records SET processing_status='COMPLETED',response_status=?,response_body=? WHERE actor=? AND method=? AND normalized_path=? AND idempotency_key=? AND request_digest=? AND processing_status='PROCESSING'`, record.ResponseStatus, record.ResponseBody, record.Actor, record.Method, record.Path, record.Key, record.RequestDigest)
	if err != nil {
		return err
	}
	changed, _ := result.RowsAffected()
	if changed != 1 {
		return domain.NewError(domain.CodeConflict, "idempotency claim was lost")
	}
	return nil
}

// AbandonIdempotency removes only the caller's unfinished matching claim.
func (s *Store) AbandonIdempotency(ctx context.Context, record workflow.IdempotencyRecord) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM idempotency_records WHERE actor=? AND method=? AND normalized_path=? AND idempotency_key=? AND request_digest=? AND processing_status='PROCESSING'`, record.Actor, record.Method, record.Path, record.Key, record.RequestDigest)
	return err
}
