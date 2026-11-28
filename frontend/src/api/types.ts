// Types mirroring the backend's JSON contract.

export type LatLngPair = [number, number]

export const CATEGORIES = ['delivery_zone', 'restricted_zone', 'toll_zone', 'customer_area'] as const
export type Category = (typeof CATEGORIES)[number]

export type EventType = 'entry' | 'exit'
export type RuleEventType = EventType | 'both'

interface Timed {
  time_ns: string
}

interface Paginated {
  total_count: number
  limit: number
  offset: number
}

export interface Geofence {
  id: string
  name: string
  description: string
  coordinates: LatLngPair[]
  category: Category
  status: string
  created_at: string
}

export interface GeofenceList extends Timed, Paginated {
  geofences: Geofence[]
}

export interface CreateGeofenceRequest {
  name: string
  description?: string
  coordinates: LatLngPair[]
  category: Category
}

export interface CreateGeofenceResponse extends Timed {
  id: string
  name: string
  status: string
}

export interface VehicleLocation {
  latitude: number
  longitude: number
  timestamp: string
}

export interface Vehicle {
  id: string
  vehicle_number: string
  driver_name: string
  vehicle_type: string
  phone: string
  status: string
  created_at: string
  current_location: VehicleLocation | null
}

export interface VehicleList extends Timed, Paginated {
  vehicles: Vehicle[]
}

export interface CreateVehicleRequest {
  vehicle_number: string
  driver_name: string
  vehicle_type: string
  phone: string
}

export interface CreateVehicleResponse extends Timed {
  id: string
  vehicle_number: string
  status: string
}

export interface LocationUpdateRequest {
  vehicle_id: string
  latitude: number
  longitude: number
  timestamp: string
}

export interface LocationUpdateResponse extends Timed {
  vehicle_id: string
  location_updated: boolean
  current_geofences: { geofence_id: string; geofence_name: string; category: Category; status: 'inside' }[]
  events: { geofence_id: string; geofence_name: string; category: Category; event_type: EventType; alerted: boolean }[]
  stale?: boolean
}

export interface VehicleLocationStatus extends Timed {
  vehicle_id: string
  vehicle_number: string
  current_location: VehicleLocation | null
  current_geofences: { geofence_id: string; geofence_name: string; category: Category }[]
}

export interface AlertRule {
  alert_id: string
  geofence_id: string
  geofence_name: string
  vehicle_id: string | null
  vehicle_number: string | null
  event_type: RuleEventType
  status: 'active' | 'inactive'
  created_at: string
}

export interface AlertRuleList extends Timed, Paginated {
  alerts: AlertRule[]
}

export interface ConfigureAlertRequest {
  geofence_id: string
  vehicle_id?: string
  event_type: RuleEventType
}

export interface Violation {
  id: string
  vehicle_id: string
  vehicle_number: string
  geofence_id: string
  geofence_name: string
  category: Category
  event_type: EventType
  latitude: number
  longitude: number
  timestamp: string
}

export interface ViolationList extends Timed, Paginated {
  violations: Violation[]
}

export interface ViolationFilters {
  vehicle_id?: string
  geofence_id?: string
  event_type?: EventType | ''
  start_date?: string
  end_date?: string
  limit: number
  offset: number
}

/** The real-time alert pushed over /ws/alerts. */
export interface AlertMessage {
  event_id: string
  event_type: EventType
  timestamp: string
  vehicle: { vehicle_id: string; vehicle_number: string; driver_name: string }
  geofence: { geofence_id: string; geofence_name: string; category: Category }
  location: { latitude: number; longitude: number }
}

export interface AlertHistory extends Timed, Paginated {
  alerts: AlertMessage[]
}
