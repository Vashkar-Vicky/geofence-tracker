package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/geofence-tracker/backend/internal/domain"
	"github.com/jackc/pgx/v5"
)

const vehicleColumns = `id, vehicle_number, driver_name, vehicle_type, phone, status, created_at,
	ST_Y(last_location), ST_X(last_location), last_location_at`

func scanVehicle(row pgx.Row) (domain.Vehicle, error) {
	var v domain.Vehicle
	var lat, lng *float64
	var at *time.Time
	if err := row.Scan(&v.ID, &v.VehicleNumber, &v.DriverName, &v.VehicleType, &v.Phone, &v.Status, &v.CreatedAt,
		&lat, &lng, &at); err != nil {
		return v, err
	}
	if lat != nil && lng != nil && at != nil {
		v.LastLocation = &domain.Location{Latitude: *lat, Longitude: *lng, Timestamp: *at}
	}
	return v, nil
}

// CreateVehicle registers a vehicle. It returns domain.ErrConflict when the
// vehicle number is already taken.
func (s *Store) CreateVehicle(ctx context.Context, in domain.CreateVehicleInput) (domain.Vehicle, error) {
	v := domain.Vehicle{
		ID:            domain.NewID("veh"),
		VehicleNumber: in.VehicleNumber,
		DriverName:    in.DriverName,
		VehicleType:   in.VehicleType,
		Phone:         in.Phone,
		Status:        domain.StatusActive,
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO vehicles (id, vehicle_number, driver_name, vehicle_type, phone, status)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING created_at`,
		v.ID, v.VehicleNumber, v.DriverName, v.VehicleType, v.Phone, v.Status,
	).Scan(&v.CreatedAt)
	if isUniqueViolation(err) {
		return domain.Vehicle{}, domain.ErrConflict
	}
	if err != nil {
		return domain.Vehicle{}, fmt.Errorf("insert vehicle: %w", err)
	}
	return v, nil
}

// ListVehicles returns one page of vehicles, newest first, and the total count.
func (s *Store) ListVehicles(ctx context.Context, page domain.Page) ([]domain.Vehicle, int, error) {
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM vehicles`).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count vehicles: %w", err)
	}
	rows, err := s.pool.Query(ctx, `SELECT `+vehicleColumns+` FROM vehicles
		ORDER BY created_at DESC, id LIMIT $1 OFFSET $2`, page.Limit, page.Offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list vehicles: %w", err)
	}
	vehicles, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Vehicle, error) {
		return scanVehicle(row)
	})
	if err != nil {
		return nil, 0, fmt.Errorf("scan vehicles: %w", err)
	}
	return vehicles, total, nil
}

// GetVehicle returns one vehicle or domain.ErrNotFound.
func (s *Store) GetVehicle(ctx context.Context, id string) (domain.Vehicle, error) {
	v, err := scanVehicle(s.pool.QueryRow(ctx, `SELECT `+vehicleColumns+` FROM vehicles WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Vehicle{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Vehicle{}, fmt.Errorf("get vehicle: %w", err)
	}
	return v, nil
}

// VehicleExists reports whether a vehicle with the given ID exists.
func (s *Store) VehicleExists(ctx context.Context, id string) (bool, error) {
	var exists bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM vehicles WHERE id = $1)`, id).Scan(&exists)
	return exists, err
}

// CurrentGeofences returns the geofences a vehicle is currently inside.
func (s *Store) CurrentGeofences(ctx context.Context, vehicleID string) ([]domain.GeofenceRef, error) {
	return currentGeofences(ctx, s.pool, vehicleID)
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func currentGeofences(ctx context.Context, q querier, vehicleID string) ([]domain.GeofenceRef, error) {
	rows, err := q.Query(ctx, `
		SELECT g.id, g.name, g.category
		FROM vehicle_geofence_state s
		JOIN geofences g ON g.id = s.geofence_id
		WHERE s.vehicle_id = $1
		ORDER BY g.name, g.id`, vehicleID)
	if err != nil {
		return nil, fmt.Errorf("query current geofences: %w", err)
	}
	return pgx.CollectRows(rows, scanGeofenceRef)
}

func scanGeofenceRef(row pgx.CollectableRow) (domain.GeofenceRef, error) {
	var g domain.GeofenceRef
	err := row.Scan(&g.ID, &g.Name, &g.Category)
	return g, err
}
