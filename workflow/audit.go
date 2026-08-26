package workflow

import (
	"context"
	"strings"

	"water-pipeline-isolation-verification/audit"
	"water-pipeline-isolation-verification/domain"
)

// AuditEvents returns events after a sequence number, preserving chain order.
func (s *Service) AuditEvents(ctx context.Context, workID string, after uint64, limit int) ([]audit.Event, error) {
	if strings.TrimSpace(workID) == "" || limit < 1 || limit > 200 {
		return nil, domain.NewError(domain.CodeInvalidInput, "work identity and limit from 1 to 200 are required")
	}
	return s.repository.AuditEvents(ctx, workID, after, limit)
}

// VerifyAudit verifies the complete chain even when clients consume paginated events.
func (s *Service) VerifyAudit(ctx context.Context, workID string) (audit.Verification, error) {
	if strings.TrimSpace(workID) == "" {
		return audit.Verification{}, domain.NewError(domain.CodeInvalidInput, "work identity is required")
	}
	events, err := s.repository.AllAuditEvents(ctx, workID)
	if err != nil {
		return audit.Verification{}, err
	}
	return audit.Verify(events), nil
}
