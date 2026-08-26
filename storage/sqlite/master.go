package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"water-pipeline-isolation-verification/domain"
)

// CreateSegment persists registered pipeline master data.
func (s *Store) CreateSegment(ctx context.Context, segment domain.Segment) error {
	if err := segment.Validate(); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO segments(id,name,location,enabled,revision) VALUES(?,?,?,?,?)`, segment.ID, segment.Name, segment.Location, boolInt(segment.Enabled), segment.Revision)
	return sqliteError(err, "segment already exists")
}

// GetSegment returns one registered segment.
func (s *Store) GetSegment(ctx context.Context, id string) (domain.Segment, error) {
	var segment domain.Segment
	var enabled int
	err := s.db.QueryRowContext(ctx, `SELECT id,name,location,enabled,revision FROM segments WHERE id=?`, id).Scan(&segment.ID, &segment.Name, &segment.Location, &enabled, &segment.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return segment, domain.NewError(domain.CodeNotFound, "segment was not found")
	}
	segment.Enabled = enabled != 0
	return segment, err
}

// CreateValve persists a valve belonging to an existing segment.
func (s *Store) CreateValve(ctx context.Context, valve domain.Valve) error {
	if err := valve.Validate(); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO valves(id,segment_id,field_number,enabled) VALUES(?,?,?,?)`, valve.ID, valve.SegmentID, valve.FieldNumber, boolInt(valve.Enabled))
	return sqliteError(err, "valve identity or field number conflicts")
}

// ListValves returns valves ordered by their field number.
func (s *Store) ListValves(ctx context.Context, segmentID string) ([]domain.Valve, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,segment_id,field_number,enabled FROM valves WHERE segment_id=? ORDER BY field_number`, segmentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]domain.Valve, 0)
	for rows.Next() {
		var valve domain.Valve
		var enabled int
		if err := rows.Scan(&valve.ID, &valve.SegmentID, &valve.FieldNumber, &enabled); err != nil {
			return nil, err
		}
		valve.Enabled = enabled != 0
		result = append(result, valve)
	}
	return result, rows.Err()
}

// CreateInstrument persists a calibrated pressure instrument.
func (s *Store) CreateInstrument(ctx context.Context, instrument domain.Instrument) error {
	if err := instrument.Validate(); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO instruments(id,serial_number,calibrated_from,calibrated_until,revision,enabled) VALUES(?,?,?,?,?,?)`, instrument.ID, instrument.SerialNumber, instrument.CalibratedFrom.UTC().Format(timeFormat), instrument.CalibratedUntil.UTC().Format(timeFormat), instrument.Revision, boolInt(instrument.Enabled))
	return sqliteError(err, "instrument identity or serial number conflicts")
}

const timeFormat = "2006-01-02T15:04:05.999999999Z07:00"

// GetInstrument returns current calibration details.
func (s *Store) GetInstrument(ctx context.Context, id string) (domain.Instrument, error) {
	var instrument domain.Instrument
	var from, until string
	var enabled int
	err := s.db.QueryRowContext(ctx, `SELECT id,serial_number,calibrated_from,calibrated_until,revision,enabled FROM instruments WHERE id=?`, id).Scan(&instrument.ID, &instrument.SerialNumber, &from, &until, &instrument.Revision, &enabled)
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

// UpdateCalibration applies an If-Match style conditional update.
func (s *Store) UpdateCalibration(ctx context.Context, id string, revision uint64, update domain.CalibrationUpdate) (domain.Instrument, error) {
	result, err := s.db.ExecContext(ctx, `UPDATE instruments SET calibrated_from=?,calibrated_until=?,revision=revision+1 WHERE id=? AND revision=?`, update.CalibratedFrom.UTC().Format(timeFormat), update.CalibratedUntil.UTC().Format(timeFormat), id, revision)
	if err != nil {
		return domain.Instrument{}, err
	}
	changed, _ := result.RowsAffected()
	if changed == 0 {
		if _, findErr := s.GetInstrument(ctx, id); findErr != nil {
			return domain.Instrument{}, findErr
		}
		return domain.Instrument{}, domain.NewError(domain.CodeStaleRevision, "instrument revision is stale")
	}
	return s.GetInstrument(ctx, id)
}
