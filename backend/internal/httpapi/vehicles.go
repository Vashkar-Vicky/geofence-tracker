package httpapi

import (
	"errors"
	"net/http"

	"github.com/geofence-tracker/backend/internal/domain"
)

type createVehicleRequest struct {
	VehicleNumber string `json:"vehicle_number"`
	DriverName    string `json:"driver_name"`
	VehicleType   string `json:"vehicle_type"`
	Phone         string `json:"phone"`
}

type createVehicleResponse struct {
	ID            string `json:"id"`
	VehicleNumber string `json:"vehicle_number"`
	Status        string `json:"status"`
	Timed
}

// POST /vehicles
func (s *Server) createVehicle(r *http.Request) (int, Response) {
	var req createVehicleRequest
	if err := decodeJSON(r, &req); err != nil {
		return badRequest(err.Error())
	}
	in := domain.CreateVehicleInput{
		VehicleNumber: req.VehicleNumber, DriverName: req.DriverName, VehicleType: req.VehicleType, Phone: req.Phone,
	}
	if err := in.Normalize(); err != nil {
		status, body, _ := validationError(err)
		return status, body
	}
	v, err := s.store.CreateVehicle(r.Context(), in)
	if errors.Is(err, domain.ErrConflict) {
		return http.StatusConflict, &ErrorResponse{
			Error: "a vehicle with number " + in.VehicleNumber + " is already registered", Field: "vehicle_number",
		}
	}
	if err != nil {
		s.log.Error("create vehicle", "err", err)
		return internalError()
	}
	return http.StatusCreated, &createVehicleResponse{ID: v.ID, VehicleNumber: v.VehicleNumber, Status: v.Status}
}

type locationJSON struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Timestamp string  `json:"timestamp"`
}

func toLocationJSON(l *domain.Location) *locationJSON {
	if l == nil {
		return nil
	}
	return &locationJSON{Latitude: l.Latitude, Longitude: l.Longitude, Timestamp: formatTime(l.Timestamp)}
}

type vehicleJSON struct {
	ID            string `json:"id"`
	VehicleNumber string `json:"vehicle_number"`
	DriverName    string `json:"driver_name"`
	VehicleType   string `json:"vehicle_type"`
	Phone         string `json:"phone"`
	Status        string `json:"status"`
	CreatedAt     string `json:"created_at"`
	// CurrentLocation is an addition to the spec so the map can place every
	// vehicle with one request; null until the first location update.
	CurrentLocation *locationJSON `json:"current_location"`
}

type listVehiclesResponse struct {
	Vehicles []vehicleJSON `json:"vehicles"`
	Pagination
	Timed
}

// GET /vehicles?limit=&offset=
func (s *Server) listVehicles(r *http.Request) (int, Response) {
	page, err := parsePage(r, 100, 1000)
	if err != nil {
		return badRequest(err.Error())
	}
	vehicles, total, err := s.store.ListVehicles(r.Context(), page)
	if err != nil {
		s.log.Error("list vehicles", "err", err)
		return internalError()
	}
	resp := &listVehiclesResponse{Vehicles: make([]vehicleJSON, 0, len(vehicles)), Pagination: newPagination(total, page)}
	for _, v := range vehicles {
		resp.Vehicles = append(resp.Vehicles, vehicleJSON{
			ID: v.ID, VehicleNumber: v.VehicleNumber, DriverName: v.DriverName, VehicleType: v.VehicleType,
			Phone: v.Phone, Status: v.Status, CreatedAt: formatTime(v.CreatedAt),
			CurrentLocation: toLocationJSON(v.LastLocation),
		})
	}
	return http.StatusOK, resp
}

type locationUpdateRequest struct {
	VehicleID string   `json:"vehicle_id"`
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
	Timestamp string   `json:"timestamp"`
}

type insideGeofenceJSON struct {
	GeofenceID   string `json:"geofence_id"`
	GeofenceName string `json:"geofence_name"`
	Category     string `json:"category"`
	Status       string `json:"status"`
}

type transitionJSON struct {
	GeofenceID   string `json:"geofence_id"`
	GeofenceName string `json:"geofence_name"`
	Category     string `json:"category"`
	EventType    string `json:"event_type"`
	Alerted      bool   `json:"alerted"`
}

type locationUpdateResponse struct {
	VehicleID        string               `json:"vehicle_id"`
	LocationUpdated  bool                 `json:"location_updated"`
	CurrentGeofences []insideGeofenceJSON `json:"current_geofences"`
	// Events lists the entries/exits caused by this update (an addition to
	// the spec that lets the UI explain what happened).
	Events []transitionJSON `json:"events"`
	// Stale is true when the timestamp is older than the latest known
	// position: it was stored as history but did not move the vehicle.
	Stale bool `json:"stale,omitempty"`
	Timed
}

// POST /vehicles/location
func (s *Server) updateLocation(r *http.Request) (int, Response) {
	var req locationUpdateRequest
	if err := decodeJSON(r, &req); err != nil {
		return badRequest(err.Error())
	}
	in, err := domain.ParseLocationUpdate(req.VehicleID, req.Latitude, req.Longitude, req.Timestamp, s.now())
	if err != nil {
		status, body, _ := validationError(err)
		return status, body
	}

	res, err := s.store.RecordLocation(r.Context(), in, s.opts.AlwaysAlertRestricted)
	if errors.Is(err, domain.ErrNotFound) {
		return notFound("vehicle " + in.VehicleID + " not found; register it with POST /vehicles first")
	}
	if err != nil {
		s.log.Error("record location", "err", err, "vehicle_id", in.VehicleID)
		return internalError()
	}

	// The transaction has committed; hand alerts to the hub, which queues
	// them and returns immediately, so delivery never delays this response.
	alerted := make(map[string]bool, len(res.Alerts))
	for _, a := range res.Alerts {
		s.alerts.Publish(a)
		alerted[a.Geofence.GeofenceID+"/"+a.EventType] = true
	}

	resp := &locationUpdateResponse{
		VehicleID:        in.VehicleID,
		LocationUpdated:  true,
		CurrentGeofences: make([]insideGeofenceJSON, 0, len(res.CurrentGeofences)),
		Events:           make([]transitionJSON, 0, len(res.Events)),
		Stale:            res.Stale,
	}
	for _, g := range res.CurrentGeofences {
		resp.CurrentGeofences = append(resp.CurrentGeofences, insideGeofenceJSON{
			GeofenceID: g.ID, GeofenceName: g.Name, Category: g.Category, Status: "inside",
		})
	}
	for _, e := range res.Events {
		resp.Events = append(resp.Events, transitionJSON{
			GeofenceID: e.GeofenceID, GeofenceName: e.GeofenceName, Category: e.Category, EventType: e.EventType,
			Alerted: alerted[e.GeofenceID+"/"+e.EventType],
		})
	}
	return http.StatusOK, resp
}

type geofenceRefJSON struct {
	GeofenceID   string `json:"geofence_id"`
	GeofenceName string `json:"geofence_name"`
	Category     string `json:"category"`
}

type vehicleLocationResponse struct {
	VehicleID        string            `json:"vehicle_id"`
	VehicleNumber    string            `json:"vehicle_number"`
	CurrentLocation  *locationJSON     `json:"current_location"`
	CurrentGeofences []geofenceRefJSON `json:"current_geofences"`
	Timed
}

// GET /vehicles/location/{vehicle_id}
func (s *Server) getVehicleLocation(r *http.Request) (int, Response) {
	id := r.PathValue("vehicle_id")
	v, err := s.store.GetVehicle(r.Context(), id)
	if errors.Is(err, domain.ErrNotFound) {
		return notFound("vehicle " + id + " not found")
	}
	if err != nil {
		s.log.Error("get vehicle", "err", err)
		return internalError()
	}
	inside, err := s.store.CurrentGeofences(r.Context(), id)
	if err != nil {
		s.log.Error("current geofences", "err", err)
		return internalError()
	}
	resp := &vehicleLocationResponse{
		VehicleID:        v.ID,
		VehicleNumber:    v.VehicleNumber,
		CurrentLocation:  toLocationJSON(v.LastLocation),
		CurrentGeofences: make([]geofenceRefJSON, 0, len(inside)),
	}
	for _, g := range inside {
		resp.CurrentGeofences = append(resp.CurrentGeofences, geofenceRefJSON{
			GeofenceID: g.ID, GeofenceName: g.Name, Category: g.Category,
		})
	}
	return http.StatusOK, resp
}
