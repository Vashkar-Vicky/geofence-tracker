package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geofence-tracker/backend/internal/domain"
	"github.com/geofence-tracker/backend/internal/store"
)

// fakeStore is an in-memory Store for handler tests.
type fakeStore struct {
	mu        sync.Mutex
	vehicles  map[string]domain.Vehicle
	recordRes store.LocationResult
	lastPage  domain.Page
	lastEvent store.EventFilter
}

func newFakeStore() *fakeStore {
	return &fakeStore{vehicles: map[string]domain.Vehicle{
		"veh_1": {ID: "veh_1", VehicleNumber: "KA-01", DriverName: "John", Status: "active"},
	}}
}

func (f *fakeStore) Ping(context.Context) error { return nil }
func (f *fakeStore) CreateGeofence(_ context.Context, in domain.CreateGeofenceInput) (domain.Geofence, error) {
	return domain.Geofence{ID: "geo_1", Name: in.Name, Status: "active", Category: in.Category}, nil
}
func (f *fakeStore) ListGeofences(_ context.Context, _ string, p domain.Page) ([]domain.Geofence, int, error) {
	f.lastPage = p
	return nil, 0, nil
}
func (f *fakeStore) DeleteGeofence(context.Context, string) error { return domain.ErrNotFound }
func (f *fakeStore) CreateVehicle(_ context.Context, in domain.CreateVehicleInput) (domain.Vehicle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, v := range f.vehicles {
		if v.VehicleNumber == in.VehicleNumber {
			return domain.Vehicle{}, domain.ErrConflict
		}
	}
	v := domain.Vehicle{ID: "veh_new", VehicleNumber: in.VehicleNumber, Status: "active"}
	f.vehicles[v.ID] = v
	return v, nil
}
func (f *fakeStore) ListVehicles(context.Context, domain.Page) ([]domain.Vehicle, int, error) {
	return []domain.Vehicle{f.vehicles["veh_1"]}, 1, nil
}
func (f *fakeStore) GetVehicle(_ context.Context, id string) (domain.Vehicle, error) {
	v, ok := f.vehicles[id]
	if !ok {
		return v, domain.ErrNotFound
	}
	return v, nil
}
func (f *fakeStore) CurrentGeofences(context.Context, string) ([]domain.GeofenceRef, error) {
	return nil, nil
}
func (f *fakeStore) RecordLocation(_ context.Context, in domain.LocationUpdateInput, _ bool) (store.LocationResult, error) {
	if _, ok := f.vehicles[in.VehicleID]; !ok {
		return store.LocationResult{}, domain.ErrNotFound
	}
	return f.recordRes, nil
}
func (f *fakeStore) CreateAlertRule(context.Context, domain.CreateAlertRuleInput) (domain.AlertRule, error) {
	return domain.AlertRule{}, store.ErrUnknownGeofence
}
func (f *fakeStore) ListAlertRules(context.Context, string, string, domain.Page) ([]domain.AlertRule, int, error) {
	return nil, 0, nil
}
func (f *fakeStore) SetAlertRuleStatus(context.Context, string, string) (domain.AlertRule, error) {
	return domain.AlertRule{}, domain.ErrNotFound
}
func (f *fakeStore) DeleteAlertRule(context.Context, string) error { return nil }
func (f *fakeStore) RecentAlerts(context.Context, domain.Page) ([]domain.AlertMessage, int, error) {
	return nil, 0, nil
}
func (f *fakeStore) ListEvents(_ context.Context, ef store.EventFilter, p domain.Page) ([]domain.GeofenceEvent, int, error) {
	f.lastEvent, f.lastPage = ef, p
	return nil, 0, nil
}

type fakePublisher struct {
	mu   sync.Mutex
	sent []any
}

func (p *fakePublisher) Publish(v any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sent = append(p.sent, v)
}
func (p *fakePublisher) ClientCount() int { return 0 }

func newTestServer(t *testing.T, opts Options) (*Server, *fakeStore, *fakePublisher, http.Handler) {
	t.Helper()
	st, pub := newFakeStore(), &fakePublisher{}
	srv := New(st, pub, slog.New(slog.NewTextHandler(io.Discard, nil)), opts)
	srv.now = func() time.Time { return time.Date(2025, 1, 15, 12, 0, 0, 0, time.UTC) }
	ws := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	return srv, st, pub, srv.Handler(ws)
}

func do(t *testing.T, h http.Handler, method, path, body string, headers ...string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s %s: response is not JSON: %q", method, path, rec.Body.String())
		}
	}
	return rec, out
}

// Every JSON response, success or error, must carry time_ns as a numeric string.
func assertTimeNS(t *testing.T, body map[string]any) {
	t.Helper()
	s, ok := body["time_ns"].(string)
	if !ok {
		t.Fatalf("time_ns missing or not a string in %v", body)
	}
	if n, err := strconv.ParseInt(s, 10, 64); err != nil || n < 0 {
		t.Fatalf("time_ns %q is not a non-negative integer", s)
	}
}

const validGeofence = `{"name":"Downtown","coordinates":[[37.7749,-122.4194],[37.7849,-122.4194],[37.7849,-122.4094],[37.7749,-122.4094],[37.7749,-122.4194]],"category":"delivery_zone"}`

func TestEndpointsReturnTimeNSAndStatus(t *testing.T) {
	_, _, _, h := newTestServer(t, Options{})
	tests := []struct {
		method, path, body string
		want               int
	}{
		{"POST", "/geofences", validGeofence, 201},
		{"POST", "/geofences", `{"name":"x","coordinates":[[0,0],[1,1],[0,0]],"category":"delivery_zone"}`, 400},
		{"POST", "/geofences", `{"name":"x"`, 400},
		{"POST", "/geofences", ``, 400},
		{"GET", "/geofences", "", 200},
		{"GET", "/geofences?category=parking", "", 400},
		{"DELETE", "/geofences/geo_x", "", 404},
		{"POST", "/vehicles", `{"vehicle_number":"KA-02","driver_name":"A","vehicle_type":"car","phone":"+1234567890"}`, 201},
		{"POST", "/vehicles", `{"vehicle_number":"ka-01","driver_name":"A","vehicle_type":"car","phone":"+1234567890"}`, 409},
		{"POST", "/vehicles", `{"vehicle_number":"KA-03","driver_name":"A","vehicle_type":"car"}`, 400},
		{"GET", "/vehicles", "", 200},
		{"POST", "/vehicles/location", `{"vehicle_id":"veh_1","latitude":37.78,"longitude":-122.41,"timestamp":"2025-01-15T10:35:00Z"}`, 200},
		{"POST", "/vehicles/location", `{"vehicle_id":"veh_404","latitude":37.78,"longitude":-122.41,"timestamp":"2025-01-15T10:35:00Z"}`, 404},
		{"POST", "/vehicles/location", `{"vehicle_id":"veh_1","latitude":"north","longitude":-122.41,"timestamp":"2025-01-15T10:35:00Z"}`, 400},
		{"GET", "/vehicles/location/veh_1", "", 200},
		{"GET", "/vehicles/location/veh_404", "", 404},
		{"POST", "/alerts/configure", `{"geofence_id":"geo_x","event_type":"entry"}`, 404},
		{"POST", "/alerts/configure", `{"geofence_id":"geo_x","event_type":"sometimes"}`, 400},
		{"GET", "/alerts", "", 200},
		{"PATCH", "/alerts/alert_x", `{"status":"inactive"}`, 404},
		{"PATCH", "/alerts/alert_x", `{"status":"maybe"}`, 400},
		{"GET", "/alerts/history", "", 200},
		{"GET", "/violations/history", "", 200},
		{"GET", "/violations/history?limit=0", "", 400},
		{"GET", "/violations/history?start_date=yesterday", "", 400},
		{"GET", "/violations/history?start_date=2025-02-01T00:00:00Z&end_date=2025-01-01T00:00:00Z", "", 400},
		{"GET", "/does-not-exist", "", 404},
		{"GET", "/health", "", 200},
	}
	for _, tc := range tests {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			rec, body := do(t, h, tc.method, tc.path, tc.body)
			if rec.Code != tc.want {
				t.Fatalf("status %d, want %d; body %s", rec.Code, tc.want, rec.Body.String())
			}
			assertTimeNS(t, body)
			if rec.Code >= 400 && body["error"] == "" {
				t.Fatalf("error response without message: %v", body)
			}
		})
	}
}

func TestLocationUpdatePublishesAlertsAndReportsGeofences(t *testing.T) {
	_, st, pub, h := newTestServer(t, Options{})
	alert := domain.AlertMessage{EventID: "evt_1", EventType: "entry", Geofence: domain.AlertGeofence{GeofenceID: "geo_1"}}
	st.recordRes = store.LocationResult{
		CurrentGeofences: []domain.GeofenceRef{{ID: "geo_1", Name: "Downtown", Category: "delivery_zone"}},
		Events:           []domain.GeofenceEvent{{GeofenceID: "geo_1", GeofenceName: "Downtown", EventType: "entry"}},
		Alerts:           []domain.AlertMessage{alert},
	}
	rec, body := do(t, h, "POST", "/vehicles/location",
		`{"vehicle_id":"veh_1","latitude":37.78,"longitude":-122.41,"timestamp":"2025-01-15T10:35:00Z"}`)
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if body["location_updated"] != true || body["vehicle_id"] != "veh_1" {
		t.Fatalf("unexpected body %v", body)
	}
	current := body["current_geofences"].([]any)
	if len(current) != 1 || current[0].(map[string]any)["status"] != "inside" {
		t.Fatalf("unexpected current_geofences %v", current)
	}
	events := body["events"].([]any)
	if len(events) != 1 || events[0].(map[string]any)["alerted"] != true {
		t.Fatalf("unexpected events %v", events)
	}
	if len(pub.sent) != 1 || pub.sent[0].(domain.AlertMessage).EventID != "evt_1" {
		t.Fatalf("alert not published: %v", pub.sent)
	}
}

func TestEmptyListsEncodeAsArrays(t *testing.T) {
	_, _, _, h := newTestServer(t, Options{})
	for path, key := range map[string]string{
		"/geofences": "geofences", "/alerts": "alerts", "/violations/history": "violations", "/alerts/history": "alerts",
	} {
		_, body := do(t, h, "GET", path, "")
		if _, ok := body[key].([]any); !ok {
			t.Errorf("%s: %q should be [] not %v", path, key, body[key])
		}
	}
}

func TestViolationHistoryPaginationAndFilters(t *testing.T) {
	_, st, _, h := newTestServer(t, Options{})
	rec, _ := do(t, h, "GET", "/violations/history?vehicle_id=veh_1&geofence_id=geo_1&limit=9999&offset=20&start_date=2025-01-01T00:00:00Z", "")
	if rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
	if st.lastPage.Limit != 500 || st.lastPage.Offset != 20 {
		t.Fatalf("limit should clamp to 500 with offset 20, got %+v", st.lastPage)
	}
	if st.lastEvent.VehicleID != "veh_1" || st.lastEvent.GeofenceID != "geo_1" || st.lastEvent.Start == nil || st.lastEvent.End != nil {
		t.Fatalf("filters not passed through: %+v", st.lastEvent)
	}

	do(t, h, "GET", "/violations/history", "")
	if st.lastPage.Limit != 50 || st.lastPage.Offset != 0 {
		t.Fatalf("default page should be limit 50, got %+v", st.lastPage)
	}
}

func TestAPIKey(t *testing.T) {
	_, _, _, h := newTestServer(t, Options{APIKey: "secret"})

	rec, body := do(t, h, "GET", "/vehicles", "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("want 401 without key, got %d", rec.Code)
	}
	assertTimeNS(t, body)

	if rec, _ := do(t, h, "GET", "/vehicles", "", "X-API-Key", "wrong"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("want 401 with wrong key, got %d", rec.Code)
	}
	if rec, _ := do(t, h, "GET", "/vehicles", "", "X-API-Key", "secret"); rec.Code != http.StatusOK {
		t.Fatalf("want 200 with key, got %d", rec.Code)
	}
	if rec, _ := do(t, h, "GET", "/health", ""); rec.Code != http.StatusOK {
		t.Fatalf("health must not require a key, got %d", rec.Code)
	}

	// Browsers cannot set headers on WebSocket handshakes, so the key may be a query param there.
	req := httptest.NewRequest("GET", "/ws/alerts?api_key=secret", nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusTeapot {
		t.Fatalf("ws with query key should reach the ws handler, got %d", rr.Code)
	}
}

func TestLocationRateLimit(t *testing.T) {
	_, _, _, h := newTestServer(t, Options{LocationRatePerSec: 1, LocationBurst: 3})
	body := `{"vehicle_id":"veh_1","latitude":1,"longitude":1,"timestamp":"2025-01-15T10:35:00Z"}`
	for i := range 3 {
		if rec, _ := do(t, h, "POST", "/vehicles/location", body); rec.Code != 200 {
			t.Fatalf("request %d within burst got %d", i, rec.Code)
		}
	}
	rec, resp := do(t, h, "POST", "/vehicles/location", body)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("want 429 with Retry-After, got %d", rec.Code)
	}
	assertTimeNS(t, resp)

	// Other endpoints are not rate limited.
	for range 10 {
		if rec, _ := do(t, h, "GET", "/vehicles", ""); rec.Code != 200 {
			t.Fatalf("GET /vehicles should not be limited, got %d", rec.Code)
		}
	}
}

func TestRateLimiterIsPerClientAndRefills(t *testing.T) {
	l := newRateLimiter(1, 1)
	now := time.Now()
	if !l.allow("a", now) || l.allow("a", now) {
		t.Fatal("client a: first request allowed, second denied")
	}
	if !l.allow("b", now) {
		t.Fatal("client b has its own bucket")
	}
	if !l.allow("a", now.Add(1100*time.Millisecond)) {
		t.Fatal("bucket should refill after a second")
	}
}

func TestCORS(t *testing.T) {
	_, _, _, h := newTestServer(t, Options{AllowedOrigins: []string{"https://app.example.com"}})

	req := httptest.NewRequest("OPTIONS", "/geofences", nil)
	req.Header.Set("Origin", "https://app.example.com")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent || rec.Header().Get("Access-Control-Allow-Origin") != "https://app.example.com" {
		t.Fatalf("preflight failed: %d %v", rec.Code, rec.Header())
	}

	req = httptest.NewRequest("GET", "/geofences", nil)
	req.Header.Set("Origin", "https://evil.example.com")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("unlisted origin must not be allowed")
	}
}

func TestParsePage(t *testing.T) {
	tests := []struct {
		query   string
		want    domain.Page
		wantErr bool
	}{
		{"", domain.Page{Limit: 50}, false},
		{"limit=10&offset=5", domain.Page{Limit: 10, Offset: 5}, false},
		{"limit=100000", domain.Page{Limit: 500}, false},
		{"limit=-1", domain.Page{}, true},
		{"limit=abc", domain.Page{}, true},
		{"offset=-3", domain.Page{}, true},
	}
	for _, tc := range tests {
		r := httptest.NewRequest("GET", "/x?"+tc.query, nil)
		got, err := parsePage(r, 50, 500)
		if (err != nil) != tc.wantErr || (!tc.wantErr && got != tc.want) {
			t.Errorf("parsePage(%q) = %+v, %v; want %+v, err=%v", tc.query, got, err, tc.want, tc.wantErr)
		}
	}
}
