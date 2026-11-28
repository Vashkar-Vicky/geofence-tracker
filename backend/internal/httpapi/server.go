// Package httpapi implements the REST API and wires the WebSocket endpoint.
package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/geofence-tracker/backend/internal/domain"
	"github.com/geofence-tracker/backend/internal/store"
)

// Store is the persistence the handlers need (implemented by *store.Store).
type Store interface {
	Ping(ctx context.Context) error

	CreateGeofence(ctx context.Context, in domain.CreateGeofenceInput) (domain.Geofence, error)
	ListGeofences(ctx context.Context, category string, page domain.Page) ([]domain.Geofence, int, error)
	DeleteGeofence(ctx context.Context, id string) error

	CreateVehicle(ctx context.Context, in domain.CreateVehicleInput) (domain.Vehicle, error)
	ListVehicles(ctx context.Context, page domain.Page) ([]domain.Vehicle, int, error)
	GetVehicle(ctx context.Context, id string) (domain.Vehicle, error)
	CurrentGeofences(ctx context.Context, vehicleID string) ([]domain.GeofenceRef, error)
	RecordLocation(ctx context.Context, in domain.LocationUpdateInput, alwaysAlertRestricted bool) (store.LocationResult, error)

	CreateAlertRule(ctx context.Context, in domain.CreateAlertRuleInput) (domain.AlertRule, error)
	ListAlertRules(ctx context.Context, geofenceID, vehicleID string, page domain.Page) ([]domain.AlertRule, int, error)
	SetAlertRuleStatus(ctx context.Context, id, status string) (domain.AlertRule, error)
	DeleteAlertRule(ctx context.Context, id string) error
	RecentAlerts(ctx context.Context, page domain.Page) ([]domain.AlertMessage, int, error)

	ListEvents(ctx context.Context, f store.EventFilter, page domain.Page) ([]domain.GeofenceEvent, int, error)
}

// Publisher delivers alerts to real-time clients without blocking.
type Publisher interface {
	Publish(v any)
	ClientCount() int
}

// Options configure the API server.
type Options struct {
	AllowedOrigins        []string
	APIKey                string
	LocationRatePerSec    float64
	LocationBurst         int
	TrustProxyHeaders     bool
	AlwaysAlertRestricted bool
}

// Server holds the dependencies of the HTTP handlers.
type Server struct {
	store   Store
	alerts  Publisher
	log     *slog.Logger
	opts    Options
	limiter *rateLimiter
	now     func() time.Time
}

// New builds the API server.
func New(st Store, alerts Publisher, log *slog.Logger, opts Options) *Server {
	return &Server{
		store:   st,
		alerts:  alerts,
		log:     log,
		opts:    opts,
		limiter: newRateLimiter(opts.LocationRatePerSec, opts.LocationBurst),
		now:     time.Now,
	}
}

// Handler returns the full HTTP handler, including middleware. wsHandler
// serves /ws/alerts.
func (s *Server) Handler(wsHandler http.Handler) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", handle(s.health))

	mux.HandleFunc("POST /geofences", handle(s.createGeofence))
	mux.HandleFunc("GET /geofences", handle(s.listGeofences))
	mux.HandleFunc("DELETE /geofences/{geofence_id}", handle(s.deleteGeofence))

	mux.HandleFunc("POST /vehicles", handle(s.createVehicle))
	mux.HandleFunc("GET /vehicles", handle(s.listVehicles))
	mux.Handle("POST /vehicles/location", s.rateLimit(handle(s.updateLocation)))
	mux.HandleFunc("GET /vehicles/location/{vehicle_id}", handle(s.getVehicleLocation))

	mux.HandleFunc("POST /alerts/configure", handle(s.configureAlert))
	mux.HandleFunc("GET /alerts", handle(s.listAlertRules))
	mux.HandleFunc("GET /alerts/history", handle(s.alertHistory))
	mux.HandleFunc("PATCH /alerts/{alert_id}", handle(s.updateAlertRule))
	mux.HandleFunc("DELETE /alerts/{alert_id}", handle(s.deleteAlertRule))

	mux.HandleFunc("GET /violations/history", handle(s.violationHistory))

	mux.Handle("GET /ws/alerts", wsHandler)

	// Anything else gets a JSON 404 instead of the default plain-text one.
	mux.HandleFunc("/", handle(func(r *http.Request) (int, Response) {
		return notFound("no endpoint " + r.Method + " " + r.URL.Path)
	}))

	return s.recoverPanics(s.logRequests(s.cors(s.authenticate(mux))))
}

type healthResponse struct {
	Status           string `json:"status"`
	Database         string `json:"database"`
	WebsocketClients int    `json:"websocket_clients"`
	Timed
}

func (s *Server) health(r *http.Request) (int, Response) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	resp := &healthResponse{Status: "ok", Database: "ok", WebsocketClients: s.alerts.ClientCount()}
	if err := s.store.Ping(ctx); err != nil {
		resp.Status, resp.Database = "degraded", "unreachable"
		return http.StatusServiceUnavailable, resp
	}
	return http.StatusOK, resp
}
