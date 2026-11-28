package httpapi

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/geofence-tracker/backend/internal/domain"
	"github.com/geofence-tracker/backend/internal/store"
)

type configureAlertRequest struct {
	GeofenceID string  `json:"geofence_id"`
	VehicleID  *string `json:"vehicle_id"`
	EventType  string  `json:"event_type"`
}

type alertRuleResponse struct {
	AlertID    string  `json:"alert_id"`
	GeofenceID string  `json:"geofence_id"`
	VehicleID  *string `json:"vehicle_id"`
	EventType  string  `json:"event_type"`
	Status     string  `json:"status"`
	Timed
}

// POST /alerts/configure
func (s *Server) configureAlert(r *http.Request) (int, Response) {
	var req configureAlertRequest
	if err := decodeJSON(r, &req); err != nil {
		return badRequest(err.Error())
	}
	in := domain.CreateAlertRuleInput{GeofenceID: req.GeofenceID, VehicleID: req.VehicleID, EventType: req.EventType}
	if err := in.Normalize(); err != nil {
		status, body, _ := validationError(err)
		return status, body
	}
	rule, err := s.store.CreateAlertRule(r.Context(), in)
	switch {
	case errors.Is(err, store.ErrUnknownGeofence):
		return http.StatusNotFound, &ErrorResponse{Error: "geofence " + in.GeofenceID + " not found", Field: "geofence_id"}
	case errors.Is(err, store.ErrUnknownVehicle):
		return http.StatusNotFound, &ErrorResponse{Error: "vehicle " + *in.VehicleID + " not found", Field: "vehicle_id"}
	case errors.Is(err, domain.ErrConflict):
		return http.StatusConflict, errorBody("an identical alert rule already exists for this geofence, vehicle and event type")
	case err != nil:
		s.log.Error("create alert rule", "err", err)
		return internalError()
	}
	return http.StatusCreated, &alertRuleResponse{
		AlertID: rule.ID, GeofenceID: rule.GeofenceID, VehicleID: rule.VehicleID, EventType: rule.EventType, Status: rule.Status,
	}
}

type alertRuleJSON struct {
	AlertID       string  `json:"alert_id"`
	GeofenceID    string  `json:"geofence_id"`
	GeofenceName  string  `json:"geofence_name"`
	VehicleID     *string `json:"vehicle_id"`
	VehicleNumber *string `json:"vehicle_number"`
	EventType     string  `json:"event_type"`
	Status        string  `json:"status"`
	CreatedAt     string  `json:"created_at"`
}

func toAlertRuleJSON(r domain.AlertRule) alertRuleJSON {
	return alertRuleJSON{
		AlertID: r.ID, GeofenceID: r.GeofenceID, GeofenceName: r.GeofenceName, VehicleID: r.VehicleID,
		VehicleNumber: r.VehicleNumber, EventType: r.EventType, Status: r.Status, CreatedAt: formatTime(r.CreatedAt),
	}
}

type listAlertRulesResponse struct {
	Alerts []alertRuleJSON `json:"alerts"`
	Pagination
	Timed
}

// GET /alerts?geofence_id=&vehicle_id=&limit=&offset=
func (s *Server) listAlertRules(r *http.Request) (int, Response) {
	q := r.URL.Query()
	page, err := parsePage(r, 100, 1000)
	if err != nil {
		return badRequest(err.Error())
	}
	rules, total, err := s.store.ListAlertRules(r.Context(),
		strings.TrimSpace(q.Get("geofence_id")), strings.TrimSpace(q.Get("vehicle_id")), page)
	if err != nil {
		s.log.Error("list alert rules", "err", err)
		return internalError()
	}
	resp := &listAlertRulesResponse{Alerts: make([]alertRuleJSON, 0, len(rules)), Pagination: newPagination(total, page)}
	for _, rule := range rules {
		resp.Alerts = append(resp.Alerts, toAlertRuleJSON(rule))
	}
	return http.StatusOK, resp
}

type updateAlertRuleRequest struct {
	Status string `json:"status"`
}

type alertRuleDetailResponse struct {
	alertRuleJSON
	Timed
}

// PATCH /alerts/{alert_id} — enable or disable a rule.
func (s *Server) updateAlertRule(r *http.Request) (int, Response) {
	id := r.PathValue("alert_id")
	var req updateAlertRuleRequest
	if err := decodeJSON(r, &req); err != nil {
		return badRequest(err.Error())
	}
	status := strings.ToLower(strings.TrimSpace(req.Status))
	if status != "active" && status != "inactive" {
		return http.StatusBadRequest, &ErrorResponse{Error: "status must be active or inactive", Field: "status"}
	}
	rule, err := s.store.SetAlertRuleStatus(r.Context(), id, status)
	if errors.Is(err, domain.ErrNotFound) {
		return notFound("alert rule " + id + " not found")
	}
	if err != nil {
		s.log.Error("update alert rule", "err", err)
		return internalError()
	}
	return http.StatusOK, &alertRuleDetailResponse{alertRuleJSON: toAlertRuleJSON(rule)}
}

// DELETE /alerts/{alert_id}
func (s *Server) deleteAlertRule(r *http.Request) (int, Response) {
	id := r.PathValue("alert_id")
	err := s.store.DeleteAlertRule(r.Context(), id)
	if errors.Is(err, domain.ErrNotFound) {
		return notFound("alert rule " + id + " not found")
	}
	if err != nil {
		s.log.Error("delete alert rule", "err", err)
		return internalError()
	}
	return http.StatusOK, &deletedResponse{ID: id, Deleted: true}
}

type alertHistoryResponse struct {
	Alerts []domain.AlertMessage `json:"alerts"`
	Pagination
	Timed
}

// GET /alerts/history — alerts already delivered over the WebSocket, newest
// first, so a client can backfill after (re)connecting.
func (s *Server) alertHistory(r *http.Request) (int, Response) {
	page, err := parsePage(r, 50, 500)
	if err != nil {
		return badRequest(err.Error())
	}
	alerts, total, err := s.store.RecentAlerts(r.Context(), page)
	if err != nil {
		s.log.Error("alert history", "err", err)
		return internalError()
	}
	if alerts == nil {
		alerts = []domain.AlertMessage{}
	}
	return http.StatusOK, &alertHistoryResponse{Alerts: alerts, Pagination: newPagination(total, page)}
}

type violationJSON struct {
	ID            string  `json:"id"`
	VehicleID     string  `json:"vehicle_id"`
	VehicleNumber string  `json:"vehicle_number"`
	GeofenceID    string  `json:"geofence_id"`
	GeofenceName  string  `json:"geofence_name"`
	Category      string  `json:"category"`
	EventType     string  `json:"event_type"`
	Latitude      float64 `json:"latitude"`
	Longitude     float64 `json:"longitude"`
	Timestamp     string  `json:"timestamp"`
}

type violationHistoryResponse struct {
	Violations []violationJSON `json:"violations"`
	TotalCount int             `json:"total_count"`
	Limit      int             `json:"limit"`
	Offset     int             `json:"offset"`
	Timed
}

// GET /violations/history?vehicle_id=&geofence_id=&event_type=&start_date=&end_date=&limit=&offset=
func (s *Server) violationHistory(r *http.Request) (int, Response) {
	q := r.URL.Query()
	page, err := parsePage(r, 50, 500)
	if err != nil {
		return badRequest(err.Error())
	}
	f := store.EventFilter{
		VehicleID:  strings.TrimSpace(q.Get("vehicle_id")),
		GeofenceID: strings.TrimSpace(q.Get("geofence_id")),
		EventType:  strings.ToLower(strings.TrimSpace(q.Get("event_type"))),
	}
	if f.EventType != "" && f.EventType != domain.EventEntry && f.EventType != domain.EventExit {
		return badRequest("event_type must be entry or exit")
	}
	parseDate := func(name string) (*time.Time, error) {
		v := strings.TrimSpace(q.Get(name))
		if v == "" {
			return nil, nil
		}
		t, err := domain.ParseTimestamp(v)
		if err != nil {
			return nil, errors.New(name + " must be ISO 8601, e.g. 2025-01-01T00:00:00Z")
		}
		return &t, nil
	}
	if f.Start, err = parseDate("start_date"); err != nil {
		return badRequest(err.Error())
	}
	if f.End, err = parseDate("end_date"); err != nil {
		return badRequest(err.Error())
	}
	if f.Start != nil && f.End != nil && f.Start.After(*f.End) {
		return badRequest("start_date must be before end_date")
	}

	events, total, err := s.store.ListEvents(r.Context(), f, page)
	if err != nil {
		s.log.Error("violation history", "err", err)
		return internalError()
	}
	resp := &violationHistoryResponse{
		Violations: make([]violationJSON, 0, len(events)), TotalCount: total, Limit: page.Limit, Offset: page.Offset,
	}
	for _, e := range events {
		resp.Violations = append(resp.Violations, violationJSON{
			ID: e.ID, VehicleID: e.VehicleID, VehicleNumber: e.VehicleNumber, GeofenceID: e.GeofenceID,
			GeofenceName: e.GeofenceName, Category: e.Category, EventType: e.EventType,
			Latitude: e.Latitude, Longitude: e.Longitude, Timestamp: formatTime(e.OccurredAt),
		})
	}
	return http.StatusOK, resp
}
