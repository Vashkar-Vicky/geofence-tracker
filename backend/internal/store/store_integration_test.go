package store

// Integration tests against a real PostGIS. They run only when
// TEST_DATABASE_URL is set, e.g.:
//
//	docker compose up -d db
//	TEST_DATABASE_URL=postgres://geofence:geofence@localhost:5432/geofence?sslmode=disable go test ./...

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/geofence-tracker/backend/internal/domain"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping PostGIS integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s, err := Open(ctx, url)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(s.Close)
	return s
}

// Tests use far-away coordinates (around lat 10, lng 10) plus random IDs so
// they never collide with demo data in the same database.
func mustGeofence(t *testing.T, s *Store, name, category string, minLat, minLng, maxLat, maxLng float64) domain.Geofence {
	t.Helper()
	g, err := s.CreateGeofence(context.Background(), domain.CreateGeofenceInput{
		Name: name, Category: category,
		Coordinates: [][]float64{{minLat, minLng}, {maxLat, minLng}, {maxLat, maxLng}, {minLat, maxLng}, {minLat, minLng}},
	})
	if err != nil {
		t.Fatalf("create geofence: %v", err)
	}
	t.Cleanup(func() { _ = s.DeleteGeofence(context.Background(), g.ID) })
	return g
}

func mustVehicle(t *testing.T, s *Store) domain.Vehicle {
	t.Helper()
	v, err := s.CreateVehicle(context.Background(), domain.CreateVehicleInput{
		VehicleNumber: domain.NewID("TEST"), DriverName: "Test Driver", VehicleType: "van", Phone: "+10000000000",
	})
	if err != nil {
		t.Fatalf("create vehicle: %v", err)
	}
	t.Cleanup(func() { _, _ = s.pool.Exec(context.Background(), `DELETE FROM vehicles WHERE id = $1`, v.ID) })
	return v
}

var base = time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC)

func move(t *testing.T, s *Store, vehicleID string, lat, lng float64, at time.Time) LocationResult {
	t.Helper()
	res, err := s.RecordLocation(context.Background(), domain.LocationUpdateInput{
		VehicleID: vehicleID, Latitude: lat, Longitude: lng, Timestamp: at,
	}, true)
	if err != nil {
		t.Fatalf("record location: %v", err)
	}
	return res
}

func TestRecordLocationEntryExitAndAlerts(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	delivery := mustGeofence(t, s, "it-delivery", domain.CategoryDelivery, 10, 10, 10.1, 10.1)
	restricted := mustGeofence(t, s, "it-restricted", domain.CategoryRestricted, 10.05, 10.05, 10.2, 10.2)
	v := mustVehicle(t, s)

	if _, err := s.CreateAlertRule(ctx, domain.CreateAlertRuleInput{GeofenceID: delivery.ID, EventType: domain.EventExit}); err != nil {
		t.Fatal(err)
	}

	// Outside everything.
	res := move(t, s, v.ID, 9, 9, base)
	if len(res.CurrentGeofences) != 0 || len(res.Events) != 0 {
		t.Fatalf("expected no geofences, got %+v", res)
	}

	// Into the delivery zone only: entry event, but the rule is exit-only so no alert.
	res = move(t, s, v.ID, 10.02, 10.02, base.Add(time.Minute))
	if len(res.Events) != 1 || res.Events[0].EventType != domain.EventEntry || len(res.Alerts) != 0 {
		t.Fatalf("expected one silent entry, got %+v", res)
	}

	// Into the overlap: entry into the restricted zone alerts without any rule.
	res = move(t, s, v.ID, 10.07, 10.07, base.Add(2*time.Minute))
	if len(res.CurrentGeofences) != 2 || len(res.Events) != 1 || len(res.Alerts) != 1 ||
		res.Alerts[0].Geofence.GeofenceID != restricted.ID {
		t.Fatalf("expected restricted-zone entry alert, got %+v", res)
	}

	// Out of the delivery zone but still restricted: exit alert from the rule.
	res = move(t, s, v.ID, 10.15, 10.15, base.Add(3*time.Minute))
	if len(res.Events) != 1 || res.Events[0].GeofenceID != delivery.ID || res.Events[0].EventType != domain.EventExit ||
		len(res.Alerts) != 1 {
		t.Fatalf("expected delivery exit alert, got %+v", res)
	}

	// Out-of-order report is stored but changes nothing.
	res = move(t, s, v.ID, 9, 9, base.Add(90*time.Second))
	if !res.Stale || len(res.Events) != 0 || len(res.CurrentGeofences) != 1 {
		t.Fatalf("expected stale update with unchanged state, got %+v", res)
	}

	events, total, err := s.ListEvents(ctx, EventFilter{VehicleID: v.ID}, domain.Page{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if total != 3 || len(events) != 3 || events[0].EventType != domain.EventExit {
		t.Fatalf("expected 3 events newest first, got total=%d %+v", total, events)
	}
	events, total, err = s.ListEvents(ctx, EventFilter{VehicleID: v.ID, GeofenceID: delivery.ID, EventType: domain.EventEntry}, domain.Page{Limit: 10})
	if err != nil || total != 1 || len(events) != 1 {
		t.Fatalf("filter by geofence+type: total=%d err=%v", total, err)
	}
}

func TestPointOnBoundaryCountsAsInside(t *testing.T) {
	s := openTestStore(t)
	g := mustGeofence(t, s, "it-boundary", domain.CategoryToll, 20, 20, 20.1, 20.1)
	v := mustVehicle(t, s)

	res := move(t, s, v.ID, 20, 20.05, base) // exactly on the southern edge
	if len(res.CurrentGeofences) != 1 || res.CurrentGeofences[0].ID != g.ID {
		t.Fatalf("boundary point should be inside, got %+v", res.CurrentGeofences)
	}
	res = move(t, s, v.ID, 20.1, 20.1, base.Add(time.Minute)) // exactly on a corner
	if len(res.CurrentGeofences) != 1 || len(res.Events) != 0 {
		t.Fatalf("corner point should be inside with no new event, got %+v", res)
	}
}

func TestConcurrentUpdatesFireEntryOnce(t *testing.T) {
	s := openTestStore(t)
	g := mustGeofence(t, s, "it-concurrent", domain.CategoryCustomer, 30, 30, 30.1, 30.1)
	v := mustVehicle(t, s)

	var wg sync.WaitGroup
	for i := range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			move(t, s, v.ID, 30.05, 30.05, base.Add(time.Duration(i)*time.Second))
		}()
	}
	wg.Wait()

	_, total, err := s.ListEvents(context.Background(), EventFilter{VehicleID: v.ID, GeofenceID: g.ID}, domain.Page{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 {
		t.Fatalf("10 concurrent updates inside one zone must record exactly 1 entry, got %d", total)
	}
}

func TestInvalidPolygonRejectedByPostGIS(t *testing.T) {
	s := openTestStore(t)
	// A "spike" polygon: passes the Go checks but ST_IsValid rejects it.
	_, err := s.CreateGeofence(context.Background(), domain.CreateGeofenceInput{
		Name: "spike", Category: domain.CategoryToll,
		Coordinates: [][]float64{{0, 0}, {0, 2}, {0, 1}, {1, 1}, {0, 0}},
	})
	if err == nil {
		t.Fatal("expected PostGIS to reject the polygon")
	}
	if _, ok := err.(*domain.ValidationError); !ok {
		t.Fatalf("expected a ValidationError, got %T: %v", err, err)
	}
}
