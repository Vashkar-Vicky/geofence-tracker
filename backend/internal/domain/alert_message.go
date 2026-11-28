package domain

import "time"

// AlertMessage is the real-time alert pushed over /ws/alerts and stored in
// the alerts table. Its JSON shape is part of the public contract.
type AlertMessage struct {
	EventID   string          `json:"event_id"`
	EventType string          `json:"event_type"`
	Timestamp string          `json:"timestamp"`
	Vehicle   AlertVehicle    `json:"vehicle"`
	Geofence  AlertGeofence   `json:"geofence"`
	Location  AlertCoordinate `json:"location"`
}

// AlertVehicle identifies the vehicle in an alert.
type AlertVehicle struct {
	VehicleID     string `json:"vehicle_id"`
	VehicleNumber string `json:"vehicle_number"`
	DriverName    string `json:"driver_name"`
}

// AlertGeofence identifies the geofence in an alert.
type AlertGeofence struct {
	GeofenceID   string `json:"geofence_id"`
	GeofenceName string `json:"geofence_name"`
	Category     string `json:"category"`
}

// AlertCoordinate is where the event happened.
type AlertCoordinate struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

// NewAlertMessage builds the alert for a geofence event.
func NewAlertMessage(eventID string, ev GeofenceEvent) AlertMessage {
	return AlertMessage{
		EventID:   eventID,
		EventType: ev.EventType,
		Timestamp: ev.OccurredAt.UTC().Format(time.RFC3339),
		Vehicle: AlertVehicle{
			VehicleID:     ev.VehicleID,
			VehicleNumber: ev.VehicleNumber,
			DriverName:    ev.DriverName,
		},
		Geofence: AlertGeofence{
			GeofenceID:   ev.GeofenceID,
			GeofenceName: ev.GeofenceName,
			Category:     ev.Category,
		},
		Location: AlertCoordinate{Latitude: ev.Latitude, Longitude: ev.Longitude},
	}
}
