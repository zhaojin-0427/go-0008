package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"water-pipeline-isolation-verification/audit"
	"water-pipeline-isolation-verification/domain"
	"water-pipeline-isolation-verification/workflow"
)

func appendAudit(ctx context.Context, tx *sql.Tx, event audit.Event) error {
	if err := audit.ValidateDraft(event); err != nil {
		return err
	}
	var sequence uint64
	var previous string
	err := tx.QueryRowContext(ctx, `SELECT sequence,digest FROM audit_events WHERE work_id=? ORDER BY sequence DESC LIMIT 1`, event.WorkID).Scan(&sequence, &previous)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	event.Sequence = sequence + 1
	event = audit.Seal(event, previous)
	_, err = tx.ExecContext(ctx, `INSERT INTO audit_events(work_id,sequence,action,result,actor,revision_before,revision_after,idempotency_key,resource_digest,previous_digest,digest,occurred_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, event.WorkID, event.Sequence, event.Action, event.Result, event.Actor, event.RevisionBefore, event.RevisionAfter, event.IdempotencyKey, event.ResourceDigest, event.PreviousDigest, event.Digest, event.OccurredAt.UTC().Format(timeFormat))
	return err
}

func auditFor(work domain.Work, action string, result audit.Result, actor, key string, before, after uint64, at string) (audit.Event, error) {
	digest, err := audit.ResourceDigest(map[string]any{"work": work, "action": action, "result": result})
	if err != nil {
		return audit.Event{}, err
	}
	occurred, err := parseTime(at)
	if err != nil {
		return audit.Event{}, err
	}
	return audit.Event{WorkID: work.ID, Action: action, Result: result, Actor: actor, RevisionBefore: before, RevisionAfter: after, IdempotencyKey: key, ResourceDigest: digest, OccurredAt: occurred}, nil
}

// AuditEvents returns a stable ordered page.
func (s *Store) AuditEvents(ctx context.Context, workID string, after uint64, limit int) ([]audit.Event, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT work_id,sequence,action,result,actor,revision_before,revision_after,idempotency_key,resource_digest,previous_digest,digest,occurred_at
		FROM audit_events WHERE work_id=? AND sequence>? ORDER BY sequence LIMIT ?`, workID, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := make([]audit.Event, 0)
	for rows.Next() {
		event, err := scanAudit(rows)
		if err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(events) == 0 {
		var exists int
		err := s.db.QueryRowContext(ctx, `SELECT 1 FROM works WHERE id=?`, workID).Scan(&exists)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.NewError(domain.CodeNotFound, "work was not found")
		}
		if err != nil {
			return nil, err
		}
	}
	return events, nil
}

func scanAudit(row scanner) (audit.Event, error) {
	var event audit.Event
	var result, occurred string
	err := row.Scan(&event.WorkID, &event.Sequence, &event.Action, &result, &event.Actor, &event.RevisionBefore, &event.RevisionAfter, &event.IdempotencyKey, &event.ResourceDigest, &event.PreviousDigest, &event.Digest, &occurred)
	event.Result = audit.Result(result)
	if err == nil {
		event.OccurredAt, err = parseTime(occurred)
	}
	return event, err
}

// AllAuditEvents returns the complete chain for verification.
func (s *Store) AllAuditEvents(ctx context.Context, workID string) ([]audit.Event, error) {
	return s.AuditEvents(ctx, workID, 0, 1_000_000)
}

func (s *Store) verifyAllAudit(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT work_id FROM audit_events ORDER BY work_id`)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, id := range ids {
		events, err := s.AllAuditEvents(ctx, id)
		if err != nil {
			return err
		}
		verification := audit.Verify(events)
		if !verification.Valid {
			return domain.NewError(domain.CodeUnavailable, "audit digest chain is broken")
		}
	}
	return nil
}

// RecordRejection appends a determinable failed business decision without changing work state.
func (s *Store) RecordRejection(ctx context.Context, workID, action string, change workflow.Mutation, cause error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	work, err := getWorkTx(ctx, tx, workID)
	if err != nil {
		if domain.ErrorCodeOf(err) == domain.CodeNotFound {
			return nil
		}
		return err
	}
	digest, err := audit.ResourceDigest(map[string]any{"error_code": domain.ErrorCodeOf(cause), "stage": work.Stage, "revision": work.Revision})
	if err != nil {
		return err
	}
	event := audit.Event{WorkID: work.ID, Action: action, Result: audit.ResultRejected, Actor: change.Actor, RevisionBefore: work.Revision, RevisionAfter: work.Revision, IdempotencyKey: change.IdempotencyKey, ResourceDigest: digest, OccurredAt: change.At.UTC()}
	if event.Actor == "" {
		event.Actor = "unknown"
	}
	if event.OccurredAt.IsZero() {
		event.OccurredAt = time.Now().UTC()
	}
	if err = appendAudit(ctx, tx, event); err != nil {
		return err
	}
	return tx.Commit()
}
