// Package domain holds the core types and pure business rules of the service:
// validation, ID generation and entry/exit detection. It has no I/O so it is
// cheap to unit test.
package domain

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"
)

// Geofence categories accepted by the API.
const (
	CategoryDelivery   = "delivery_zone"
	CategoryRestricted = "restricted_zone"
	CategoryToll       = "toll_zone"
	CategoryCustomer   = "customer_area"
)

// ValidCategory reports whether c is one of the supported geofence categories.
func ValidCategory(c string) bool {
	switch c {
	case CategoryDelivery, CategoryRestricted, CategoryToll, CategoryCustomer:
		return true
	}
	return false
}

// Geofence entry/exit event types. Alert rules may also use EventBoth.
const (
	EventEntry = "entry"
	EventExit  = "exit"
	EventBoth  = "both"
)

// StatusActive is the status reported for newly created resources.
const StatusActive = "active"

// ErrNotFound is returned by the store when a resource does not exist.
var ErrNotFound = errors.New("not found")

// ErrConflict is returned by the store when a uniqueness constraint is violated.
var ErrConflict = errors.New("conflict")

// NewID returns a random, URL-safe identifier such as "geo_3f9a1c2b7d4e".
func NewID(prefix string) string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand never fails on supported platforms; panic rather than
		// silently issuing colliding IDs.
		panic("domain: crypto/rand failed: " + err.Error())
	}
	return prefix + "_" + hex.EncodeToString(b)
}

// Geofence is a named polygon. Coordinates are [latitude, longitude] pairs,
// closed (first == last).
type Geofence struct {
	ID          string
	Name        string
	Description string
	Category    string
	Status      string
	Coordinates [][]float64
	CreatedAt   time.Time
}

// Vehicle is a tracked vehicle together with its last known position (if any).
type Vehicle struct {
	ID            string
	VehicleNumber string
	DriverName    string
	VehicleType   string
	Phone         string
	Status        string
	CreatedAt     time.Time
	LastLocation  *Location
}

// Location is a point in time and space.
type Location struct {
	Latitude  float64
	Longitude float64
	Timestamp time.Time
}

// GeofenceRef identifies a geofence a vehicle is inside.
type GeofenceRef struct {
	ID       string
	Name     string
	Category string
}

// AlertRule decides which geofence events are pushed to real-time clients.
type AlertRule struct {
	ID            string
	GeofenceID    string
	GeofenceName  string
	VehicleID     *string // nil = applies to every vehicle
	VehicleNumber *string
	EventType     string
	Status        string
	CreatedAt     time.Time
}

// Matches reports whether the rule fires for the given vehicle and event.
func (r AlertRule) Matches(geofenceID, vehicleID, eventType string) bool {
	if r.Status != StatusActive || r.GeofenceID != geofenceID {
		return false
	}
	if r.VehicleID != nil && *r.VehicleID != vehicleID {
		return false
	}
	return r.EventType == EventBoth || r.EventType == eventType
}

// GeofenceEvent is a detected entry into or exit from a geofence.
type GeofenceEvent struct {
	ID            string
	VehicleID     string
	VehicleNumber string
	DriverName    string
	GeofenceID    string
	GeofenceName  string
	Category      string
	EventType     string
	Latitude      float64
	Longitude     float64
	OccurredAt    time.Time
}

// Page is a limit/offset window over a list.
type Page struct {
	Limit  int
	Offset int
}
