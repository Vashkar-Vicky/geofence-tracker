package domain

import (
	"errors"
	"math"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

func square() [][]float64 {
	return [][]float64{
		{37.7749, -122.4194}, {37.7849, -122.4194}, {37.7849, -122.4094}, {37.7749, -122.4094}, {37.7749, -122.4194},
	}
}

func TestValidatePolygon(t *testing.T) {
	tests := []struct {
		name    string
		coords  [][]float64
		wantErr string // substring; empty means valid
	}{
		{"valid square", square(), ""},
		{"valid triangle", [][]float64{{0, 0}, {1, 0}, {0, 1}, {0, 0}}, ""},
		{"too few points", [][]float64{{0, 0}, {1, 0}, {0, 0}}, "at least 4 points"},
		{"not closed", [][]float64{{0, 0}, {1, 0}, {1, 1}, {0, 1}}, "first and last points must be identical"},
		{"latitude out of range", [][]float64{{91, 0}, {1, 0}, {1, 1}, {91, 0}}, "latitude must be between -90 and 90"},
		{"longitude out of range", [][]float64{{0, 0}, {1, 181}, {1, 1}, {0, 0}}, "longitude must be between -180 and 180"},
		{"NaN latitude", [][]float64{{0, 0}, {math.NaN(), 0}, {1, 1}, {0, 0}}, "latitude"},
		{"not a pair", [][]float64{{0, 0}, {1}, {1, 1}, {0, 0}}, "[latitude, longitude] pair"},
		{"repeated vertex", [][]float64{{0, 0}, {1, 0}, {1, 0}, {0, 1}, {0, 0}}, "repeats an earlier vertex"},
		{"collinear", [][]float64{{0, 0}, {1, 1}, {2, 2}, {0, 0}}, "collinear"},
		{"bow tie", [][]float64{{0, 0}, {1, 1}, {0, 1}, {1, 0}, {0, 0}}, "cross each other"},
		{"boundary values", [][]float64{{-90, -180}, {90, -180}, {90, 180}, {-90, -180}}, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidatePolygon(tc.coords)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("expected valid polygon, got %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tc.wantErr, err)
			}
			var ve *ValidationError
			if !errors.As(err, &ve) || ve.Field != "coordinates" {
				t.Fatalf("expected a ValidationError on coordinates, got %#v", err)
			}
		})
	}
}

func TestValidatePolygonTooManyPoints(t *testing.T) {
	coords := make([][]float64, MaxPolygonVertices+1)
	for i := range coords {
		coords[i] = []float64{0, 0}
	}
	if err := ValidatePolygon(coords); err == nil || !strings.Contains(err.Error(), "at most") {
		t.Fatalf("expected vertex limit error, got %v", err)
	}
}

func TestCreateGeofenceInputNormalize(t *testing.T) {
	in := CreateGeofenceInput{Name: "  Zone ", Category: " Restricted_Zone ", Coordinates: square()}
	if err := in.Normalize(); err != nil {
		t.Fatal(err)
	}
	if in.Name != "Zone" || in.Category != CategoryRestricted {
		t.Fatalf("not normalized: %+v", in)
	}

	for _, bad := range []CreateGeofenceInput{
		{Category: CategoryToll, Coordinates: square()},
		{Name: "x", Coordinates: square()},
		{Name: "x", Category: "parking", Coordinates: square()},
		{Name: "x", Category: CategoryToll},
	} {
		if err := bad.Normalize(); err == nil {
			t.Errorf("expected error for %+v", bad)
		}
	}
}

func TestCreateVehicleInputNormalize(t *testing.T) {
	in := CreateVehicleInput{VehicleNumber: " ka-01-ab-1234 ", DriverName: "John", VehicleType: "Truck", Phone: "+1 (234) 567-890"}
	if err := in.Normalize(); err != nil {
		t.Fatal(err)
	}
	if in.VehicleNumber != "KA-01-AB-1234" || in.VehicleType != "truck" {
		t.Fatalf("not normalized: %+v", in)
	}
	bad := in
	bad.Phone = "call me"
	if err := bad.Normalize(); err == nil || !strings.Contains(err.Error(), "phone") {
		t.Fatalf("expected phone error, got %v", err)
	}
	bad = in
	bad.DriverName = "   "
	if err := bad.Normalize(); err == nil || !strings.Contains(err.Error(), "driver_name") {
		t.Fatalf("expected driver_name error, got %v", err)
	}
}

func ptr[T any](v T) *T { return &v }

func TestParseLocationUpdate(t *testing.T) {
	now := time.Date(2025, 1, 15, 12, 0, 0, 0, time.UTC)

	got, err := ParseLocationUpdate(" veh_1 ", ptr(0.0), ptr(0.0), "2025-01-15T10:35:00+05:30", now)
	if err != nil {
		t.Fatal(err)
	}
	if got.VehicleID != "veh_1" || got.Latitude != 0 || got.Longitude != 0 {
		t.Fatalf("unexpected result %+v", got)
	}
	if want := time.Date(2025, 1, 15, 5, 5, 0, 0, time.UTC); !got.Timestamp.Equal(want) || got.Timestamp.Location() != time.UTC {
		t.Fatalf("timestamp should be normalized to UTC, got %v", got.Timestamp)
	}

	cases := []struct {
		name     string
		id       string
		lat, lng *float64
		ts       string
		field    string
	}{
		{"missing vehicle", "", ptr(1.0), ptr(1.0), "2025-01-15T10:35:00Z", "vehicle_id"},
		{"missing latitude", "v", nil, ptr(1.0), "2025-01-15T10:35:00Z", "latitude"},
		{"missing longitude", "v", ptr(1.0), nil, "2025-01-15T10:35:00Z", "longitude"},
		{"bad latitude", "v", ptr(-90.1), ptr(1.0), "2025-01-15T10:35:00Z", "latitude"},
		{"bad longitude", "v", ptr(1.0), ptr(180.5), "2025-01-15T10:35:00Z", "longitude"},
		{"missing timestamp", "v", ptr(1.0), ptr(1.0), "", "timestamp"},
		{"bad timestamp", "v", ptr(1.0), ptr(1.0), "15/01/2025", "timestamp"},
		{"future timestamp", "v", ptr(1.0), ptr(1.0), "2025-01-15T12:10:00Z", "timestamp"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseLocationUpdate(tc.id, tc.lat, tc.lng, tc.ts, now)
			var ve *ValidationError
			if !errors.As(err, &ve) || ve.Field != tc.field {
				t.Fatalf("expected validation error on %s, got %v", tc.field, err)
			}
		})
	}
}

func TestTransitions(t *testing.T) {
	tests := []struct {
		name                  string
		previous, current     []string
		wantEntered, wantExit []string
	}{
		{"no change", []string{"a"}, []string{"a"}, nil, nil},
		{"first entry", nil, []string{"b", "a"}, []string{"a", "b"}, nil},
		{"full exit", []string{"a", "b"}, nil, nil, []string{"a", "b"}},
		{"move between zones", []string{"a", "b"}, []string{"b", "c"}, []string{"c"}, []string{"a"}},
		{"nothing at all", nil, nil, nil, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			entered, exited := Transitions(tc.previous, tc.current)
			if !reflect.DeepEqual(entered, tc.wantEntered) || !reflect.DeepEqual(exited, tc.wantExit) {
				t.Fatalf("got entered=%v exited=%v, want entered=%v exited=%v", entered, exited, tc.wantEntered, tc.wantExit)
			}
		})
	}
}

func TestShouldAlert(t *testing.T) {
	rules := []AlertRule{
		{ID: "r_entry_all", GeofenceID: "g1", EventType: EventEntry, Status: StatusActive},
		{ID: "r_both_v1", GeofenceID: "g1", VehicleID: ptr("v1"), EventType: EventBoth, Status: StatusActive},
		{ID: "r_exit_v2", GeofenceID: "g1", VehicleID: ptr("v2"), EventType: EventExit, Status: StatusActive},
		{ID: "r_inactive", GeofenceID: "g2", EventType: EventBoth, Status: "inactive"},
	}
	tests := []struct {
		name       string
		ev         GeofenceEvent
		restricted bool
		wantIDs    []string
		wantAlert  bool
	}{
		{"entry matches all-vehicle and vehicle rule", GeofenceEvent{GeofenceID: "g1", VehicleID: "v1", EventType: EventEntry},
			false, []string{"r_entry_all", "r_both_v1"}, true},
		{"exit for v1 matches both-rule only", GeofenceEvent{GeofenceID: "g1", VehicleID: "v1", EventType: EventExit},
			false, []string{"r_both_v1"}, true},
		{"exit for v3 matches nothing", GeofenceEvent{GeofenceID: "g1", VehicleID: "v3", EventType: EventExit},
			false, nil, false},
		{"inactive rule ignored", GeofenceEvent{GeofenceID: "g2", VehicleID: "v1", EventType: EventEntry},
			false, nil, false},
		{"restricted zone alerts without a rule", GeofenceEvent{GeofenceID: "g9", VehicleID: "v1", EventType: EventEntry, Category: CategoryRestricted},
			true, nil, true},
		{"restricted auto-alert can be disabled", GeofenceEvent{GeofenceID: "g9", VehicleID: "v1", EventType: EventEntry, Category: CategoryRestricted},
			false, nil, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ids, alert := ShouldAlert(rules, tc.ev, tc.restricted)
			if alert != tc.wantAlert || !reflect.DeepEqual(ids, tc.wantIDs) {
				t.Fatalf("got (%v, %v), want (%v, %v)", ids, alert, tc.wantIDs, tc.wantAlert)
			}
		})
	}
}

func TestCreateAlertRuleInputNormalize(t *testing.T) {
	in := CreateAlertRuleInput{GeofenceID: "g", VehicleID: ptr("  "), EventType: "BOTH"}
	if err := in.Normalize(); err != nil {
		t.Fatal(err)
	}
	if in.VehicleID != nil || in.EventType != EventBoth {
		t.Fatalf("blank vehicle_id should mean all vehicles: %+v", in)
	}
	in = CreateAlertRuleInput{GeofenceID: "g", EventType: "enter"}
	if err := in.Normalize(); err == nil {
		t.Fatal("expected invalid event_type")
	}
}

func TestNewID(t *testing.T) {
	re := regexp.MustCompile(`^geo_[0-9a-f]{12}$`)
	seen := map[string]bool{}
	for range 1000 {
		id := NewID("geo")
		if !re.MatchString(id) {
			t.Fatalf("bad id %q", id)
		}
		if seen[id] {
			t.Fatalf("duplicate id %q", id)
		}
		seen[id] = true
	}
}
