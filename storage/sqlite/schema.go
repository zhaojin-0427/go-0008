// Package sqlite defines the durable SQLite boundary for the service foundation.
package sqlite

import "strings"

// SchemaVersion is the first migration version understood by this foundation.
const SchemaVersion = 1

const schema = `
PRAGMA journal_mode = WAL;
PRAGMA foreign_keys = ON;

CREATE TABLE IF NOT EXISTS schema_migrations (
    version INTEGER PRIMARY KEY,
    applied_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS segments (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    location TEXT NOT NULL,
    enabled INTEGER NOT NULL CHECK (enabled IN (0, 1)),
    revision INTEGER NOT NULL CHECK (revision > 0)
);

CREATE TABLE IF NOT EXISTS valves (
    id TEXT PRIMARY KEY,
    segment_id TEXT NOT NULL REFERENCES segments(id),
    field_number TEXT NOT NULL,
    enabled INTEGER NOT NULL CHECK (enabled IN (0, 1)),
    UNIQUE (segment_id, field_number)
);

CREATE TABLE IF NOT EXISTS instruments (
    id TEXT PRIMARY KEY,
    serial_number TEXT NOT NULL UNIQUE,
    calibrated_from TEXT NOT NULL,
    calibrated_until TEXT NOT NULL,
    revision INTEGER NOT NULL CHECK (revision > 0),
    enabled INTEGER NOT NULL CHECK (enabled IN (0, 1))
);

CREATE TABLE IF NOT EXISTS works (
    id TEXT PRIMARY KEY,
    segment_id TEXT NOT NULL REFERENCES segments(id),
    stage TEXT NOT NULL CHECK (stage IN ('PLANNED','ISOLATING','ISOLATED','RETEST_REQUIRED','RESTORE_READY','RESTORING','ACCEPTED')),
    revision INTEGER NOT NULL CHECK (revision > 0),
    isolation_max_kpa INTEGER NOT NULL CHECK (isolation_max_kpa BETWEEN 0 AND 2000000),
    restore_tolerance_kpa INTEGER NOT NULL CHECK (restore_tolerance_kpa BETWEEN 0 AND 2000000),
    created_by TEXT NOT NULL,
    created_at TEXT NOT NULL,
    isolation_started_at TEXT,
    isolated_at TEXT,
    restoration_started_at TEXT,
    accepted_at TEXT
);

CREATE TABLE IF NOT EXISTS work_valves (
    work_id TEXT NOT NULL REFERENCES works(id),
    valve_id TEXT NOT NULL REFERENCES valves(id),
    occupied_at TEXT,
    released_at TEXT,
    PRIMARY KEY (work_id, valve_id)
);

CREATE UNIQUE INDEX IF NOT EXISTS one_active_work_per_valve
    ON work_valves(valve_id) WHERE released_at IS NULL AND occupied_at IS NOT NULL;

CREATE TABLE IF NOT EXISTS valve_confirmations (
    work_id TEXT NOT NULL REFERENCES works(id),
    valve_id TEXT NOT NULL REFERENCES valves(id),
    phase TEXT NOT NULL CHECK (phase IN ('ISOLATION_CLOSE','RESTORATION_OPEN')),
    actor TEXT NOT NULL,
    observation TEXT NOT NULL CHECK (observation IN ('CLOSED','OPEN')),
    confirmed_at TEXT NOT NULL,
    counts INTEGER NOT NULL CHECK (counts IN (0, 1)),
    PRIMARY KEY (work_id, valve_id, phase, actor)
);

CREATE TABLE IF NOT EXISTS measurement_streams (
    work_id TEXT NOT NULL REFERENCES works(id),
    category TEXT NOT NULL CHECK (category IN ('BASELINE','ISOLATION','RESTORATION')),
    stream_version INTEGER NOT NULL DEFAULT 0,
    authoritative_measurement_id TEXT,
    authoritative_measured_at TEXT,
    PRIMARY KEY (work_id, category)
);

CREATE TABLE IF NOT EXISTS measurements (
    id TEXT PRIMARY KEY,
    work_id TEXT NOT NULL,
    category TEXT NOT NULL,
    stream_version INTEGER NOT NULL CHECK (stream_version > 0),
    instrument_id TEXT NOT NULL REFERENCES instruments(id),
    value_kpa INTEGER NOT NULL CHECK (value_kpa BETWEEN 0 AND 2000000),
    measured_at TEXT NOT NULL,
    received_at TEXT NOT NULL,
    within_limit INTEGER NOT NULL CHECK (within_limit IN (0, 1)),
    status TEXT NOT NULL CHECK (status IN ('AUTHORITATIVE','LATE_SUPERSEDED')),
    UNIQUE (work_id, category, stream_version),
    FOREIGN KEY (work_id, category) REFERENCES measurement_streams(work_id, category)
);

CREATE TABLE IF NOT EXISTS acceptance_locks (
    work_id TEXT PRIMARY KEY REFERENCES works(id),
    token_digest TEXT NOT NULL,
    holder TEXT NOT NULL,
    fence_version INTEGER NOT NULL CHECK (fence_version > 0),
    acquired_at TEXT NOT NULL,
    finalized_at TEXT
);

CREATE TABLE IF NOT EXISTS idempotency_records (
    actor TEXT NOT NULL,
    method TEXT NOT NULL,
    normalized_path TEXT NOT NULL,
    idempotency_key TEXT NOT NULL,
    request_digest TEXT NOT NULL,
    processing_status TEXT NOT NULL CHECK (processing_status IN ('PROCESSING','COMPLETED')),
    response_status INTEGER,
    response_body BLOB,
    created_at TEXT NOT NULL,
    PRIMARY KEY (actor, method, normalized_path, idempotency_key)
);

CREATE TABLE IF NOT EXISTS audit_events (
    work_id TEXT NOT NULL REFERENCES works(id),
    sequence INTEGER NOT NULL CHECK (sequence > 0),
    action TEXT NOT NULL,
    result TEXT NOT NULL CHECK (result IN ('SUCCEEDED','REJECTED')),
    actor TEXT NOT NULL,
    revision_before INTEGER NOT NULL,
    revision_after INTEGER NOT NULL,
    idempotency_key TEXT NOT NULL DEFAULT '',
    resource_digest TEXT NOT NULL,
    previous_digest TEXT NOT NULL,
    digest TEXT NOT NULL,
    occurred_at TEXT NOT NULL,
    PRIMARY KEY (work_id, sequence)
);
`

// Schema returns the initial idempotent migration SQL.
func Schema() string {
	return schema
}

// ValidateSchema checks that safety-critical persistence contracts are present.
func ValidateSchema() error {
	required := []string{
		"PRAGMA journal_mode = WAL", "PRAGMA foreign_keys = ON",
		"one_active_work_per_valve", "acceptance_locks", "idempotency_records",
		"audit_events", "LATE_SUPERSEDED", "RETEST_REQUIRED",
	}
	for _, fragment := range required {
		if !strings.Contains(schema, fragment) {
			return &SchemaError{Missing: fragment}
		}
	}
	return nil
}
