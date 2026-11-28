package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/geofence-tracker/backend/internal/domain"
	"github.com/jackc/pgx/v5"
)

// ErrUnknownGeofence and ErrUnknownVehicle explain which reference of an
// alert rule does not exist.
var (
	ErrUnknownGeofence = errors.New("geofence not found")
	ErrUnknownVehicle  = errors.New("vehicle not found")
)

const alertRuleSelect = `
	SELECT r.id, r.geofence_id, g.name, r.vehicle_id, v.vehicle_number, r.event_type, r.status, r.created_at
	FROM alert_rules r
	JOIN geofences g ON g.id = r.geofence_id
	LEFT JOIN vehicles v ON v.id = r.vehicle_id`

func scanAlertRule(row pgx.Row) (domain.AlertRule, error) {
	var r domain.AlertRule
	err := row.Scan(&r.ID, &r.GeofenceID, &r.GeofenceName, &r.VehicleID, &r.VehicleNumber, &r.EventType, &r.Status, &r.CreatedAt)
	return r, err
}

// CreateAlertRule stores a rule. It returns ErrUnknownGeofence /
// ErrUnknownVehicle for dangling references and domain.ErrConflict when an
// identical rule already exists.
func (s *Store) CreateAlertRule(ctx context.Context, in domain.CreateAlertRuleInput) (domain.AlertRule, error) {
	if ok, err := s.GeofenceExists(ctx, in.GeofenceID); err != nil {
		return domain.AlertRule{}, err
	} else if !ok {
		return domain.AlertRule{}, ErrUnknownGeofence
	}
	if in.VehicleID != nil {
		if ok, err := s.VehicleExists(ctx, *in.VehicleID); err != nil {
			return domain.AlertRule{}, err
		} else if !ok {
			return domain.AlertRule{}, ErrUnknownVehicle
		}
	}

	id := domain.NewID("alert")
	_, err := s.pool.Exec(ctx, `
		INSERT INTO alert_rules (id, geofence_id, vehicle_id, event_type, status)
		VALUES ($1, $2, $3, $4, 'active')`, id, in.GeofenceID, in.VehicleID, in.EventType)
	switch {
	case isUniqueViolation(err):
		return domain.AlertRule{}, domain.ErrConflict
	case isForeignKeyViolation(err): // deleted between the checks and the insert
		return domain.AlertRule{}, ErrUnknownGeofence
	case err != nil:
		return domain.AlertRule{}, fmt.Errorf("insert alert rule: %w", err)
	}
	return s.GetAlertRule(ctx, id)
}

// GetAlertRule returns one rule or domain.ErrNotFound.
func (s *Store) GetAlertRule(ctx context.Context, id string) (domain.AlertRule, error) {
	r, err := scanAlertRule(s.pool.QueryRow(ctx, alertRuleSelect+` WHERE r.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.AlertRule{}, domain.ErrNotFound
	}
	return r, err
}

// ListAlertRules returns one page of rules, newest first, and the total count.
func (s *Store) ListAlertRules(ctx context.Context, geofenceID, vehicleID string, page domain.Page) ([]domain.AlertRule, int, error) {
	const where = ` WHERE ($1 = '' OR r.geofence_id = $1) AND ($2 = '' OR r.vehicle_id = $2)`
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM alert_rules r`+where, geofenceID, vehicleID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count alert rules: %w", err)
	}
	rows, err := s.pool.Query(ctx, alertRuleSelect+where+` ORDER BY r.created_at DESC, r.id LIMIT $3 OFFSET $4`,
		geofenceID, vehicleID, page.Limit, page.Offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list alert rules: %w", err)
	}
	rules, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.AlertRule, error) { return scanAlertRule(row) })
	if err != nil {
		return nil, 0, fmt.Errorf("scan alert rules: %w", err)
	}
	return rules, total, nil
}

// SetAlertRuleStatus switches a rule between active and inactive.
func (s *Store) SetAlertRuleStatus(ctx context.Context, id, status string) (domain.AlertRule, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE alert_rules SET status = $2 WHERE id = $1`, id, status)
	if err != nil {
		return domain.AlertRule{}, fmt.Errorf("update alert rule: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.AlertRule{}, domain.ErrNotFound
	}
	return s.GetAlertRule(ctx, id)
}

// DeleteAlertRule removes a rule.
func (s *Store) DeleteAlertRule(ctx context.Context, id string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM alert_rules WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete alert rule: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// RecentAlerts returns the most recently delivered alerts, newest first.
func (s *Store) RecentAlerts(ctx context.Context, page domain.Page) ([]domain.AlertMessage, int, error) {
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM alerts`).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count alerts: %w", err)
	}
	rows, err := s.pool.Query(ctx, `SELECT payload FROM alerts ORDER BY created_at DESC, id LIMIT $1 OFFSET $2`,
		page.Limit, page.Offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list alerts: %w", err)
	}
	alerts, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.AlertMessage, error) {
		var raw []byte
		var m domain.AlertMessage
		if err := row.Scan(&raw); err != nil {
			return m, err
		}
		return m, json.Unmarshal(raw, &m)
	})
	if err != nil {
		return nil, 0, fmt.Errorf("scan alerts: %w", err)
	}
	return alerts, total, nil
}

// EventFilter narrows the geofence event history.
type EventFilter struct {
	VehicleID  string
	GeofenceID string
	EventType  string
	Start      *time.Time
	End        *time.Time
}

// ListEvents returns one page of entry/exit events, newest first, and the
// total number of events matching the filter.
func (s *Store) ListEvents(ctx context.Context, f EventFilter, page domain.Page) ([]domain.GeofenceEvent, int, error) {
	const where = `
		WHERE ($1 = '' OR e.vehicle_id = $1)
		  AND ($2 = '' OR e.geofence_id = $2)
		  AND ($3 = '' OR e.event_type = $3)
		  AND ($4::timestamptz IS NULL OR e.occurred_at >= $4)
		  AND ($5::timestamptz IS NULL OR e.occurred_at <= $5)`
	args := []any{f.VehicleID, f.GeofenceID, f.EventType, f.Start, f.End}

	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM geofence_events e`+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count events: %w", err)
	}
	rows, err := s.pool.Query(ctx, `
		SELECT e.id, e.vehicle_id, v.vehicle_number, v.driver_name, e.geofence_id, g.name, g.category,
		       e.event_type, ST_Y(e.location), ST_X(e.location), e.occurred_at
		FROM geofence_events e
		JOIN vehicles v ON v.id = e.vehicle_id
		JOIN geofences g ON g.id = e.geofence_id`+where+`
		ORDER BY e.occurred_at DESC, e.id DESC
		LIMIT $6 OFFSET $7`, append(args, page.Limit, page.Offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list events: %w", err)
	}
	events, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.GeofenceEvent, error) {
		var e domain.GeofenceEvent
		err := row.Scan(&e.ID, &e.VehicleID, &e.VehicleNumber, &e.DriverName, &e.GeofenceID, &e.GeofenceName,
			&e.Category, &e.EventType, &e.Latitude, &e.Longitude, &e.OccurredAt)
		return e, err
	})
	if err != nil {
		return nil, 0, fmt.Errorf("scan events: %w", err)
	}
	return events, total, nil
}
