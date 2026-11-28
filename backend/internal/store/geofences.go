package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/geofence-tracker/backend/internal/domain"
	"github.com/jackc/pgx/v5"
)

// polygonGeoJSON converts [lat, lng] pairs to a GeoJSON polygon, which uses
// [lng, lat] order.
func polygonGeoJSON(coords [][]float64) ([]byte, error) {
	ring := make([][2]float64, len(coords))
	for i, p := range coords {
		ring[i] = [2]float64{p[1], p[0]}
	}
	return json.Marshal(map[string]any{"type": "Polygon", "coordinates": [][][2]float64{ring}})
}

// CreateGeofence stores a validated geofence. PostGIS re-checks the polygon
// with ST_IsValid as a second line of defence (e.g. against spikes).
func (s *Store) CreateGeofence(ctx context.Context, in domain.CreateGeofenceInput) (domain.Geofence, error) {
	geojson, err := polygonGeoJSON(in.Coordinates)
	if err != nil {
		return domain.Geofence{}, err
	}
	coordsJSON, err := json.Marshal(in.Coordinates)
	if err != nil {
		return domain.Geofence{}, err
	}

	var valid bool
	var reason string
	if err := s.pool.QueryRow(ctx,
		`SELECT ST_IsValid(g), ST_IsValidReason(g) FROM (SELECT ST_SetSRID(ST_GeomFromGeoJSON($1), 4326) AS g) t`,
		string(geojson)).Scan(&valid, &reason); err != nil {
		return domain.Geofence{}, fmt.Errorf("validate polygon: %w", err)
	}
	if !valid {
		return domain.Geofence{}, &domain.ValidationError{Field: "coordinates", Message: "invalid polygon: " + reason}
	}

	g := domain.Geofence{
		ID:          domain.NewID("geo"),
		Name:        in.Name,
		Description: in.Description,
		Category:    in.Category,
		Status:      domain.StatusActive,
		Coordinates: in.Coordinates,
	}
	err = s.pool.QueryRow(ctx, `
		INSERT INTO geofences (id, name, description, category, status, coordinates, boundary)
		VALUES ($1, $2, $3, $4, $5, $6::jsonb, ST_SetSRID(ST_GeomFromGeoJSON($7), 4326))
		RETURNING created_at`,
		g.ID, g.Name, g.Description, g.Category, g.Status, string(coordsJSON), string(geojson),
	).Scan(&g.CreatedAt)
	if err != nil {
		return domain.Geofence{}, fmt.Errorf("insert geofence: %w", err)
	}
	return g, nil
}

// ListGeofences returns one page of geofences, newest first, optionally
// filtered by category, plus the total number of matches.
func (s *Store) ListGeofences(ctx context.Context, category string, page domain.Page) ([]domain.Geofence, int, error) {
	var total int
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM geofences WHERE ($1 = '' OR category = $1)`, category).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count geofences: %w", err)
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, description, category, status, coordinates, created_at
		FROM geofences
		WHERE ($1 = '' OR category = $1)
		ORDER BY created_at DESC, id
		LIMIT $2 OFFSET $3`, category, page.Limit, page.Offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list geofences: %w", err)
	}
	geofences, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Geofence, error) {
		var g domain.Geofence
		var coords []byte
		if err := row.Scan(&g.ID, &g.Name, &g.Description, &g.Category, &g.Status, &coords, &g.CreatedAt); err != nil {
			return g, err
		}
		return g, json.Unmarshal(coords, &g.Coordinates)
	})
	if err != nil {
		return nil, 0, fmt.Errorf("scan geofences: %w", err)
	}
	return geofences, total, nil
}

// GeofenceExists reports whether a geofence with the given ID exists.
func (s *Store) GeofenceExists(ctx context.Context, id string) (bool, error) {
	var exists bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM geofences WHERE id = $1)`, id).Scan(&exists)
	return exists, err
}

// DeleteGeofence removes a geofence together with its rules, membership state
// and event history (via ON DELETE CASCADE).
func (s *Store) DeleteGeofence(ctx context.Context, id string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM geofences WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete geofence: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}
