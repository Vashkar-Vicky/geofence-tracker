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

// LocationResult is the outcome of recording one location update.
type LocationResult struct {
	// CurrentGeofences are the geofences the vehicle is inside after the update.
	CurrentGeofences []domain.GeofenceRef
	// Events are the entry/exit events this update caused.
	Events []domain.GeofenceEvent
	// Alerts are the events that matched an alert rule, ready to broadcast.
	Alerts []domain.AlertMessage
	// Stale is true when the update was older than the vehicle's latest known
	// position: it is kept in the history but does not change geofence state.
	Stale bool
}

// RecordLocation stores a location update and, in the same transaction,
// detects geofence entries/exits, records them, and records the alerts they
// trigger. The vehicle row is locked for the duration so concurrent updates
// for the same vehicle are applied one at a time and never double-fire.
func (s *Store) RecordLocation(ctx context.Context, in domain.LocationUpdateInput, alwaysAlertRestricted bool) (LocationResult, error) {
	var res LocationResult
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var vehicleNumber, driverName string
		var lastAt *time.Time
		err := tx.QueryRow(ctx,
			`SELECT vehicle_number, driver_name, last_location_at FROM vehicles WHERE id = $1 FOR UPDATE`,
			in.VehicleID).Scan(&vehicleNumber, &driverName, &lastAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("lock vehicle: %w", err)
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO vehicle_locations (vehicle_id, location, recorded_at)
			VALUES ($1, ST_SetSRID(ST_MakePoint($2, $3), 4326), $4)`,
			in.VehicleID, in.Longitude, in.Latitude, in.Timestamp); err != nil {
			return fmt.Errorf("insert location: %w", err)
		}

		// An out-of-order (older) report is history, not the present.
		if lastAt != nil && in.Timestamp.Before(*lastAt) {
			res.Stale = true
			res.CurrentGeofences, err = currentGeofences(ctx, tx, in.VehicleID)
			return err
		}

		if _, err := tx.Exec(ctx, `
			UPDATE vehicles SET last_location = ST_SetSRID(ST_MakePoint($2, $3), 4326), last_location_at = $4
			WHERE id = $1`, in.VehicleID, in.Longitude, in.Latitude, in.Timestamp); err != nil {
			return fmt.Errorf("update last location: %w", err)
		}

		// Point-in-polygon: the GiST index on boundary narrows candidates by
		// bounding box, then ST_Covers does the exact test. ST_Covers (unlike
		// ST_Contains) treats a point exactly on the boundary as inside.
		rows, err := tx.Query(ctx, `
			SELECT id, name, category FROM geofences
			WHERE status = 'active' AND ST_Covers(boundary, ST_SetSRID(ST_MakePoint($1, $2), 4326))
			ORDER BY name, id`, in.Longitude, in.Latitude)
		if err != nil {
			return fmt.Errorf("point-in-polygon query: %w", err)
		}
		current, err := pgx.CollectRows(rows, scanGeofenceRef)
		if err != nil {
			return fmt.Errorf("scan containing geofences: %w", err)
		}
		res.CurrentGeofences = current

		rows, err = tx.Query(ctx, `
			SELECT g.id, g.name, g.category FROM vehicle_geofence_state s
			JOIN geofences g ON g.id = s.geofence_id
			WHERE s.vehicle_id = $1`, in.VehicleID)
		if err != nil {
			return fmt.Errorf("load previous geofences: %w", err)
		}
		previous, err := pgx.CollectRows(rows, scanGeofenceRef)
		if err != nil {
			return fmt.Errorf("scan previous geofences: %w", err)
		}

		refs := make(map[string]domain.GeofenceRef, len(current)+len(previous))
		prevIDs := make([]string, 0, len(previous))
		for _, g := range previous {
			refs[g.ID] = g
			prevIDs = append(prevIDs, g.ID)
		}
		currIDs := make([]string, 0, len(current))
		for _, g := range current {
			refs[g.ID] = g
			currIDs = append(currIDs, g.ID)
		}
		entered, exited := domain.Transitions(prevIDs, currIDs)
		if len(entered) == 0 && len(exited) == 0 {
			return nil
		}

		if len(entered) > 0 {
			if _, err := tx.Exec(ctx, `
				INSERT INTO vehicle_geofence_state (vehicle_id, geofence_id, entered_at)
				SELECT $1, unnest($2::text[]), $3
				ON CONFLICT DO NOTHING`, in.VehicleID, entered, in.Timestamp); err != nil {
				return fmt.Errorf("record entries: %w", err)
			}
		}
		if len(exited) > 0 {
			if _, err := tx.Exec(ctx,
				`DELETE FROM vehicle_geofence_state WHERE vehicle_id = $1 AND geofence_id = ANY($2)`,
				in.VehicleID, exited); err != nil {
				return fmt.Errorf("record exits: %w", err)
			}
		}

		newEvent := func(geofenceID, eventType string) domain.GeofenceEvent {
			g := refs[geofenceID]
			return domain.GeofenceEvent{
				ID:            domain.NewID("viol"),
				VehicleID:     in.VehicleID,
				VehicleNumber: vehicleNumber,
				DriverName:    driverName,
				GeofenceID:    g.ID,
				GeofenceName:  g.Name,
				Category:      g.Category,
				EventType:     eventType,
				Latitude:      in.Latitude,
				Longitude:     in.Longitude,
				OccurredAt:    in.Timestamp,
			}
		}
		for _, id := range exited {
			res.Events = append(res.Events, newEvent(id, domain.EventExit))
		}
		for _, id := range entered {
			res.Events = append(res.Events, newEvent(id, domain.EventEntry))
		}

		touched := append(append([]string{}, entered...), exited...)
		rules, err := matchingRuleCandidates(ctx, tx, in.VehicleID, touched)
		if err != nil {
			return err
		}

		batch := &pgx.Batch{}
		for _, ev := range res.Events {
			batch.Queue(`
				INSERT INTO geofence_events (id, vehicle_id, geofence_id, event_type, location, occurred_at)
				VALUES ($1, $2, $3, $4, ST_SetSRID(ST_MakePoint($5, $6), 4326), $7)`,
				ev.ID, ev.VehicleID, ev.GeofenceID, ev.EventType, ev.Longitude, ev.Latitude, ev.OccurredAt)

			ruleIDs, alert := domain.ShouldAlert(rules, ev, alwaysAlertRestricted)
			if !alert {
				continue
			}
			msg := domain.NewAlertMessage(domain.NewID("evt"), ev)
			payload, err := json.Marshal(msg)
			if err != nil {
				return err
			}
			if ruleIDs == nil {
				ruleIDs = []string{}
			}
			batch.Queue(`INSERT INTO alerts (id, event_id, rule_ids, payload) VALUES ($1, $2, $3, $4::jsonb)`,
				msg.EventID, ev.ID, ruleIDs, string(payload))
			res.Alerts = append(res.Alerts, msg)
		}
		if err := tx.SendBatch(ctx, batch).Close(); err != nil {
			return fmt.Errorf("record events and alerts: %w", err)
		}
		return nil
	})
	if err != nil {
		return LocationResult{}, err
	}
	return res, nil
}

// matchingRuleCandidates loads the active rules that could apply to this
// vehicle on the given geofences; domain.ShouldAlert makes the final call.
func matchingRuleCandidates(ctx context.Context, tx pgx.Tx, vehicleID string, geofenceIDs []string) ([]domain.AlertRule, error) {
	rows, err := tx.Query(ctx, `
		SELECT id, geofence_id, vehicle_id, event_type, status FROM alert_rules
		WHERE status = 'active' AND geofence_id = ANY($1) AND (vehicle_id IS NULL OR vehicle_id = $2)`,
		geofenceIDs, vehicleID)
	if err != nil {
		return nil, fmt.Errorf("load alert rules: %w", err)
	}
	rules, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.AlertRule, error) {
		var r domain.AlertRule
		err := row.Scan(&r.ID, &r.GeofenceID, &r.VehicleID, &r.EventType, &r.Status)
		return r, err
	})
	if err != nil {
		return nil, fmt.Errorf("scan alert rules: %w", err)
	}
	return rules, nil
}
