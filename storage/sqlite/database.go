package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
	"water-pipeline-isolation-verification/domain"
)

// Store is the durable SQLite implementation of the workflow transaction boundary.
type Store struct{ db *sql.DB }

// Open creates or reopens a database, applies the idempotent migration, and validates it.
func Open(path string) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("database path is required")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	dsn := "file:" + filepath.ToSlash(absolute) + "?_foreign_keys=on&_journal_mode=WAL&_busy_timeout=5000&_synchronous=FULL&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetConnMaxLifetime(0)
	store := &Store{db: db}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := store.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := store.CheckIntegrity(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return store, nil
}

func (s *Store) migrate(ctx context.Context) error {
	if err := ValidateSchema(); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, Schema()); err != nil {
		return fmt.Errorf("apply schema: %w", err)
	}
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO schema_migrations(version, applied_at) VALUES (?, ?)`, SchemaVersion, time.Now().UTC().Format(time.RFC3339Nano))
	return err
}

// Close flushes and closes the SQLite handle.
func (s *Store) Close() error { return s.db.Close() }

// Ready verifies write access and restart-sensitive lock/audit invariants.
func (s *Store) Ready(ctx context.Context) error { return s.CheckIntegrity(ctx) }

// CheckIntegrity runs bounded SQLite, migration, lock, and audit-chain checks.
func (s *Store) CheckIntegrity(ctx context.Context) error {
	var quick string
	if err := s.db.QueryRowContext(ctx, `PRAGMA quick_check`).Scan(&quick); err != nil || quick != "ok" {
		if err != nil {
			return err
		}
		return fmt.Errorf("sqlite quick check: %s", quick)
	}
	var version int
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(version),0) FROM schema_migrations`).Scan(&version); err != nil || version != SchemaVersion {
		if err != nil {
			return err
		}
		return fmt.Errorf("unsupported schema version %d", version)
	}
	var inconsistent int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM acceptance_locks l JOIN works w ON w.id=l.work_id
		WHERE (l.finalized_at IS NULL AND w.stage<>'RESTORING') OR (l.finalized_at IS NOT NULL AND w.stage<>'ACCEPTED')`).Scan(&inconsistent)
	if err != nil {
		return err
	}
	if inconsistent != 0 {
		return domain.NewError(domain.CodeUnavailable, "acceptance lock state is inconsistent")
	}
	return s.verifyAllAudit(ctx)
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func parseTime(raw string) (time.Time, error) { return time.Parse(time.RFC3339Nano, raw) }

func nullableTime(value sql.NullString) (*time.Time, error) {
	if !value.Valid {
		return nil, nil
	}
	parsed, err := parseTime(value.String)
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}

func sqliteError(err error, conflictMessage string) error {
	if err == nil {
		return nil
	}
	if strings.Contains(err.Error(), "UNIQUE constraint failed") || strings.Contains(err.Error(), "FOREIGN KEY constraint failed") {
		return domain.NewError(domain.CodeConflict, conflictMessage)
	}
	if strings.Contains(err.Error(), "database is locked") || strings.Contains(err.Error(), "database is busy") {
		return domain.NewError(domain.CodeUnavailable, "database remained busy")
	}
	return err
}
