package workflow

import (
	"context"
	"sync"

	"water-pipeline-isolation-verification/audit"
	"water-pipeline-isolation-verification/domain"
)

// MemoryRepository is the small runnable foundation adapter. The SQLite package
// defines the durable schema contract that a later session can implement behind Repository.
type MemoryRepository struct {
	mu     sync.RWMutex
	works  map[string]domain.Work
	events map[string][]audit.Event
}

// NewMemoryRepository constructs an empty process-local repository.
func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{
		works: make(map[string]domain.Work), events: make(map[string][]audit.Event),
	}
}

// CreateWork atomically adds the aggregate and its first sealed audit event.
func (r *MemoryRepository) CreateWork(_ context.Context, work domain.Work, event audit.Event) error {
	if err := work.ValidatePlan(); err != nil {
		return err
	}
	if err := audit.ValidateDraft(event); err != nil {
		return domain.NewError(domain.CodeInvalidInput, err.Error())
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.works[work.ID]; exists {
		return domain.NewError(domain.CodeConflict, "work identity already exists")
	}
	event.Sequence = 1
	event = audit.Seal(event, "")
	r.works[work.ID] = work.Clone()
	r.events[work.ID] = []audit.Event{event}
	return nil
}

// GetWork returns an isolated copy of the current snapshot.
func (r *MemoryRepository) GetWork(_ context.Context, workID string) (domain.Work, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	work, exists := r.works[workID]
	if !exists {
		return domain.Work{}, domain.NewError(domain.CodeNotFound, "work was not found")
	}
	return work.Clone(), nil
}

// AuditEvents returns a detached ordered page after the given sequence.
func (r *MemoryRepository) AuditEvents(_ context.Context, workID string, after uint64, limit int) ([]audit.Event, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if _, exists := r.works[workID]; !exists {
		return nil, domain.NewError(domain.CodeNotFound, "work was not found")
	}
	events := r.events[workID]
	page := make([]audit.Event, 0, limit)
	for _, event := range events {
		if event.Sequence > after {
			page = append(page, event)
			if len(page) == limit {
				break
			}
		}
	}
	return page, nil
}

// AllAuditEvents returns a detached complete chain for integrity verification.
func (r *MemoryRepository) AllAuditEvents(_ context.Context, workID string) ([]audit.Event, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if _, exists := r.works[workID]; !exists {
		return nil, domain.NewError(domain.CodeNotFound, "work was not found")
	}
	return append([]audit.Event(nil), r.events[workID]...), nil
}

// Ready reports that the process-local transaction boundary is initialized.
func (r *MemoryRepository) Ready(context.Context) error {
	return nil
}

var _ Repository = (*MemoryRepository)(nil)
