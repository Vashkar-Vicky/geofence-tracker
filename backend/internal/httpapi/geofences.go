package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/geofence-tracker/backend/internal/domain"
)

type createGeofenceRequest struct {
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Coordinates [][]float64 `json:"coordinates"`
	Category    string      `json:"category"`
}

type createGeofenceResponse struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Timed
}

// POST /geofences
func (s *Server) createGeofence(r *http.Request) (int, Response) {
	var req createGeofenceRequest
	if err := decodeJSON(r, &req); err != nil {
		return badRequest(err.Error())
	}
	in := domain.CreateGeofenceInput{
		Name: req.Name, Description: req.Description, Coordinates: req.Coordinates, Category: req.Category,
	}
	if err := in.Normalize(); err != nil {
		status, body, _ := validationError(err)
		return status, body
	}
	g, err := s.store.CreateGeofence(r.Context(), in)
	if status, body, ok := validationError(err); ok {
		return status, body
	}
	if err != nil {
		s.log.Error("create geofence", "err", err)
		return internalError()
	}
	return http.StatusCreated, &createGeofenceResponse{ID: g.ID, Name: g.Name, Status: g.Status}
}

type geofenceJSON struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Coordinates [][]float64 `json:"coordinates"`
	Category    string      `json:"category"`
	Status      string      `json:"status"`
	CreatedAt   string      `json:"created_at"`
}

type listGeofencesResponse struct {
	Geofences []geofenceJSON `json:"geofences"`
	Pagination
	Timed
}

// GET /geofences?category=&limit=&offset=
func (s *Server) listGeofences(r *http.Request) (int, Response) {
	category := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("category")))
	if category != "" && !domain.ValidCategory(category) {
		return badRequest("category must be one of delivery_zone, restricted_zone, toll_zone, customer_area")
	}
	page, err := parsePage(r, 100, 1000)
	if err != nil {
		return badRequest(err.Error())
	}
	geofences, total, err := s.store.ListGeofences(r.Context(), category, page)
	if err != nil {
		s.log.Error("list geofences", "err", err)
		return internalError()
	}
	resp := &listGeofencesResponse{Geofences: make([]geofenceJSON, 0, len(geofences)), Pagination: newPagination(total, page)}
	for _, g := range geofences {
		resp.Geofences = append(resp.Geofences, geofenceJSON{
			ID: g.ID, Name: g.Name, Description: g.Description, Coordinates: g.Coordinates,
			Category: g.Category, Status: g.Status, CreatedAt: formatTime(g.CreatedAt),
		})
	}
	return http.StatusOK, resp
}

type deletedResponse struct {
	ID      string `json:"id"`
	Deleted bool   `json:"deleted"`
	Timed
}

// DELETE /geofences/{geofence_id}
func (s *Server) deleteGeofence(r *http.Request) (int, Response) {
	id := r.PathValue("geofence_id")
	err := s.store.DeleteGeofence(r.Context(), id)
	if errors.Is(err, domain.ErrNotFound) {
		return notFound("geofence " + id + " not found")
	}
	if err != nil {
		s.log.Error("delete geofence", "err", err)
		return internalError()
	}
	return http.StatusOK, &deletedResponse{ID: id, Deleted: true}
}
