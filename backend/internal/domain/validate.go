package domain

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"
)

// ValidationError is a client error that is safe to show to the caller.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	if e.Field == "" {
		return e.Message
	}
	return e.Field + ": " + e.Message
}

func invalid(field, format string, args ...any) *ValidationError {
	return &ValidationError{Field: field, Message: fmt.Sprintf(format, args...)}
}

// MaxPolygonVertices bounds the work done validating and indexing one polygon.
const MaxPolygonVertices = 5000

// MaxFutureSkew is how far in the future a reported timestamp may be, to
// tolerate small device clock drift while rejecting obviously bad data.
const MaxFutureSkew = 5 * time.Minute

// ValidLatitude reports whether lat is a finite value in [-90, 90].
func ValidLatitude(lat float64) bool {
	return !math.IsNaN(lat) && lat >= -90 && lat <= 90
}

// ValidLongitude reports whether lng is a finite value in [-180, 180].
func ValidLongitude(lng float64) bool {
	return !math.IsNaN(lng) && lng >= -180 && lng <= 180
}

// ValidatePolygon checks that coords is a closed, simple polygon of
// [latitude, longitude] pairs.
func ValidatePolygon(coords [][]float64) error {
	const field = "coordinates"
	if len(coords) < 4 {
		return invalid(field, "a polygon needs at least 4 points (3 unique points plus the closing point), got %d", len(coords))
	}
	if len(coords) > MaxPolygonVertices {
		return invalid(field, "a polygon may have at most %d points, got %d", MaxPolygonVertices, len(coords))
	}
	for i, p := range coords {
		if len(p) != 2 {
			return invalid(field, "point %d must be a [latitude, longitude] pair", i)
		}
		if !ValidLatitude(p[0]) {
			return invalid(field, "point %d has latitude %v; latitude must be between -90 and 90", i, p[0])
		}
		if !ValidLongitude(p[1]) {
			return invalid(field, "point %d has longitude %v; longitude must be between -180 and 180", i, p[1])
		}
	}
	first, last := coords[0], coords[len(coords)-1]
	if first[0] != last[0] || first[1] != last[1] {
		return invalid(field, "the first and last points must be identical to close the polygon")
	}

	ring := coords[:len(coords)-1]
	unique := make(map[[2]float64]struct{}, len(ring))
	for i, p := range ring {
		key := [2]float64{p[0], p[1]}
		if _, dup := unique[key]; dup {
			return invalid(field, "point %d repeats an earlier vertex; only the closing point may repeat", i)
		}
		unique[key] = struct{}{}
	}
	if len(unique) < 3 {
		return invalid(field, "a polygon needs at least 3 unique points")
	}
	if i, j, ok := firstSelfIntersection(coords); ok {
		return invalid(field, "the polygon edges %d and %d cross each other; edges may not intersect", i, j)
	}
	if math.Abs(signedArea(ring)) < 1e-12 {
		return invalid(field, "the points are collinear and do not enclose any area")
	}
	return nil
}

// signedArea returns the shoelace area of an open ring (in squared degrees).
func signedArea(ring [][]float64) float64 {
	var sum float64
	for i := range ring {
		a, b := ring[i], ring[(i+1)%len(ring)]
		sum += a[1]*b[0] - b[1]*a[0]
	}
	return sum / 2
}

// firstSelfIntersection looks for two non-adjacent edges of the closed ring
// that touch or cross. Edge k runs from coords[k] to coords[k+1].
func firstSelfIntersection(coords [][]float64) (int, int, bool) {
	n := len(coords) - 1 // number of edges
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			adjacent := j == i+1 || (i == 0 && j == n-1)
			if adjacent {
				continue
			}
			if segmentsIntersect(coords[i], coords[i+1], coords[j], coords[j+1]) {
				return i, j, true
			}
		}
	}
	return 0, 0, false
}

func segmentsIntersect(p1, p2, p3, p4 []float64) bool {
	d1 := orientation(p3, p4, p1)
	d2 := orientation(p3, p4, p2)
	d3 := orientation(p1, p2, p3)
	d4 := orientation(p1, p2, p4)
	if ((d1 > 0 && d2 < 0) || (d1 < 0 && d2 > 0)) && ((d3 > 0 && d4 < 0) || (d3 < 0 && d4 > 0)) {
		return true
	}
	return (d1 == 0 && onSegment(p3, p4, p1)) ||
		(d2 == 0 && onSegment(p3, p4, p2)) ||
		(d3 == 0 && onSegment(p1, p2, p3)) ||
		(d4 == 0 && onSegment(p1, p2, p4))
}

func orientation(a, b, c []float64) float64 {
	return (b[0]-a[0])*(c[1]-a[1]) - (b[1]-a[1])*(c[0]-a[0])
}

func onSegment(a, b, p []float64) bool {
	return math.Min(a[0], b[0]) <= p[0] && p[0] <= math.Max(a[0], b[0]) &&
		math.Min(a[1], b[1]) <= p[1] && p[1] <= math.Max(a[1], b[1])
}

// CreateGeofenceInput is the validated payload of POST /geofences.
type CreateGeofenceInput struct {
	Name        string
	Description string
	Coordinates [][]float64
	Category    string
}

// Normalize trims whitespace and validates every field.
func (in *CreateGeofenceInput) Normalize() error {
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	in.Category = strings.ToLower(strings.TrimSpace(in.Category))
	switch {
	case in.Name == "":
		return invalid("name", "is required")
	case len(in.Name) > 200:
		return invalid("name", "must be at most 200 characters")
	case len(in.Description) > 2000:
		return invalid("description", "must be at most 2000 characters")
	case in.Category == "":
		return invalid("category", "is required")
	case !ValidCategory(in.Category):
		return invalid("category", "must be one of delivery_zone, restricted_zone, toll_zone, customer_area")
	case in.Coordinates == nil:
		return invalid("coordinates", "is required")
	}
	return ValidatePolygon(in.Coordinates)
}

var phonePattern = regexp.MustCompile(`^\+?[0-9][0-9 ()\-]{5,19}$`)

// CreateVehicleInput is the validated payload of POST /vehicles.
type CreateVehicleInput struct {
	VehicleNumber string
	DriverName    string
	VehicleType   string
	Phone         string
}

// Normalize trims whitespace and validates every field.
func (in *CreateVehicleInput) Normalize() error {
	in.VehicleNumber = strings.ToUpper(strings.TrimSpace(in.VehicleNumber))
	in.DriverName = strings.TrimSpace(in.DriverName)
	in.VehicleType = strings.ToLower(strings.TrimSpace(in.VehicleType))
	in.Phone = strings.TrimSpace(in.Phone)
	switch {
	case in.VehicleNumber == "":
		return invalid("vehicle_number", "is required")
	case len(in.VehicleNumber) > 32:
		return invalid("vehicle_number", "must be at most 32 characters")
	case in.DriverName == "":
		return invalid("driver_name", "is required")
	case len(in.DriverName) > 120:
		return invalid("driver_name", "must be at most 120 characters")
	case in.VehicleType == "":
		return invalid("vehicle_type", "is required (e.g. truck, car, van, motorcycle)")
	case len(in.VehicleType) > 32:
		return invalid("vehicle_type", "must be at most 32 characters")
	case in.Phone == "":
		return invalid("phone", "is required")
	case !phonePattern.MatchString(in.Phone):
		return invalid("phone", "must be a phone number such as +1234567890")
	}
	return nil
}

// LocationUpdateInput is the validated payload of POST /vehicles/location.
type LocationUpdateInput struct {
	VehicleID string
	Latitude  float64
	Longitude float64
	Timestamp time.Time
}

// ParseLocationUpdate validates the raw fields of a location update. Pointers
// distinguish "missing" from a legitimate 0 latitude/longitude.
func ParseLocationUpdate(vehicleID string, lat, lng *float64, timestamp string, now time.Time) (LocationUpdateInput, error) {
	vehicleID = strings.TrimSpace(vehicleID)
	timestamp = strings.TrimSpace(timestamp)
	switch {
	case vehicleID == "":
		return LocationUpdateInput{}, invalid("vehicle_id", "is required")
	case lat == nil:
		return LocationUpdateInput{}, invalid("latitude", "is required")
	case lng == nil:
		return LocationUpdateInput{}, invalid("longitude", "is required")
	case !ValidLatitude(*lat):
		return LocationUpdateInput{}, invalid("latitude", "must be between -90 and 90")
	case !ValidLongitude(*lng):
		return LocationUpdateInput{}, invalid("longitude", "must be between -180 and 180")
	case timestamp == "":
		return LocationUpdateInput{}, invalid("timestamp", "is required (ISO 8601, e.g. 2025-01-15T10:35:00Z)")
	}
	ts, err := ParseTimestamp(timestamp)
	if err != nil {
		return LocationUpdateInput{}, invalid("timestamp", "must be ISO 8601 / RFC 3339, e.g. 2025-01-15T10:35:00Z")
	}
	if ts.After(now.Add(MaxFutureSkew)) {
		return LocationUpdateInput{}, invalid("timestamp", "is more than %s in the future", MaxFutureSkew)
	}
	return LocationUpdateInput{VehicleID: vehicleID, Latitude: *lat, Longitude: *lng, Timestamp: ts.UTC()}, nil
}

// ParseTimestamp accepts RFC 3339 timestamps with or without fractional seconds.
func ParseTimestamp(s string) (time.Time, error) {
	return time.Parse(time.RFC3339Nano, s)
}

// CreateAlertRuleInput is the validated payload of POST /alerts/configure.
type CreateAlertRuleInput struct {
	GeofenceID string
	VehicleID  *string
	EventType  string
}

// Normalize trims whitespace and validates every field.
func (in *CreateAlertRuleInput) Normalize() error {
	in.GeofenceID = strings.TrimSpace(in.GeofenceID)
	in.EventType = strings.ToLower(strings.TrimSpace(in.EventType))
	if in.VehicleID != nil {
		v := strings.TrimSpace(*in.VehicleID)
		if v == "" {
			in.VehicleID = nil // empty string means "all vehicles"
		} else {
			in.VehicleID = &v
		}
	}
	switch {
	case in.GeofenceID == "":
		return invalid("geofence_id", "is required")
	case in.EventType == "":
		return invalid("event_type", "is required")
	case in.EventType != EventEntry && in.EventType != EventExit && in.EventType != EventBoth:
		return invalid("event_type", "must be one of entry, exit, both")
	}
	return nil
}
