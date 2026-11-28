-- Initial schema for the geofencing & vehicle tracking service.
-- All geometries are stored in WGS84 (SRID 4326). Note that PostGIS points are
-- (x, y) = (longitude, latitude) while the public API speaks [latitude, longitude].

CREATE EXTENSION IF NOT EXISTS postgis;

CREATE TABLE IF NOT EXISTS geofences (
    id          TEXT PRIMARY KEY,
    name        TEXT        NOT NULL,
    description TEXT        NOT NULL DEFAULT '',
    category    TEXT        NOT NULL CHECK (category IN ('delivery_zone', 'restricted_zone', 'toll_zone', 'customer_area')),
    status      TEXT        NOT NULL DEFAULT 'active',
    -- Original [lat, lng] pairs exactly as submitted, so GET returns what was POSTed.
    coordinates JSONB       NOT NULL,
    boundary    geometry(Polygon, 4326) NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Spatial index: makes "which geofences contain this point?" an index lookup
-- on bounding boxes followed by an exact test on the few candidates.
CREATE INDEX IF NOT EXISTS idx_geofences_boundary ON geofences USING GIST (boundary);
CREATE INDEX IF NOT EXISTS idx_geofences_category ON geofences (category, created_at DESC);

CREATE TABLE IF NOT EXISTS vehicles (
    id               TEXT PRIMARY KEY,
    vehicle_number   TEXT        NOT NULL,
    driver_name      TEXT        NOT NULL,
    vehicle_type     TEXT        NOT NULL,
    phone            TEXT        NOT NULL,
    status           TEXT        NOT NULL DEFAULT 'active',
    -- Denormalised latest position, so reads never scan the location history.
    last_location    geometry(Point, 4326),
    last_location_at TIMESTAMPTZ,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Vehicle numbers are unique regardless of case/spacing variations like "ka-01 ab 1234".
CREATE UNIQUE INDEX IF NOT EXISTS uq_vehicles_number ON vehicles (upper(vehicle_number));
CREATE INDEX IF NOT EXISTS idx_vehicles_created ON vehicles (created_at DESC);

-- Append-only history of every location report.
CREATE TABLE IF NOT EXISTS vehicle_locations (
    id          BIGSERIAL PRIMARY KEY,
    vehicle_id  TEXT        NOT NULL REFERENCES vehicles (id) ON DELETE CASCADE,
    location    geometry(Point, 4326) NOT NULL,
    recorded_at TIMESTAMPTZ NOT NULL,
    received_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_vehicle_locations_vehicle_time ON vehicle_locations (vehicle_id, recorded_at DESC);

-- Current membership: which geofences each vehicle is inside right now.
-- Comparing against this table (instead of re-deriving from the previous point)
-- makes entry/exit detection correct even if a geofence is created between updates.
CREATE TABLE IF NOT EXISTS vehicle_geofence_state (
    vehicle_id  TEXT        NOT NULL REFERENCES vehicles (id) ON DELETE CASCADE,
    geofence_id TEXT        NOT NULL REFERENCES geofences (id) ON DELETE CASCADE,
    entered_at  TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (vehicle_id, geofence_id)
);

CREATE TABLE IF NOT EXISTS alert_rules (
    id          TEXT PRIMARY KEY,
    geofence_id TEXT        NOT NULL REFERENCES geofences (id) ON DELETE CASCADE,
    vehicle_id  TEXT        REFERENCES vehicles (id) ON DELETE CASCADE, -- NULL = all vehicles
    event_type  TEXT        NOT NULL CHECK (event_type IN ('entry', 'exit', 'both')),
    status      TEXT        NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'inactive')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_alert_rules_geofence ON alert_rules (geofence_id, status);
CREATE INDEX IF NOT EXISTS idx_alert_rules_vehicle ON alert_rules (vehicle_id);
-- At most one rule per (geofence, vehicle-or-all, event type).
CREATE UNIQUE INDEX IF NOT EXISTS uq_alert_rules_scope
    ON alert_rules (geofence_id, COALESCE(vehicle_id, '*'), event_type);

-- Every entry/exit event ever detected (the "violations history").
CREATE TABLE IF NOT EXISTS geofence_events (
    id          TEXT PRIMARY KEY,
    vehicle_id  TEXT        NOT NULL REFERENCES vehicles (id) ON DELETE CASCADE,
    geofence_id TEXT        NOT NULL REFERENCES geofences (id) ON DELETE CASCADE,
    event_type  TEXT        NOT NULL CHECK (event_type IN ('entry', 'exit')),
    location    geometry(Point, 4326) NOT NULL,
    occurred_at TIMESTAMPTZ NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_geofence_events_time ON geofence_events (occurred_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_geofence_events_vehicle_time ON geofence_events (vehicle_id, occurred_at DESC);
CREATE INDEX IF NOT EXISTS idx_geofence_events_geofence_time ON geofence_events (geofence_id, occurred_at DESC);

-- Every alert that was delivered (or attempted) to real-time clients.
CREATE TABLE IF NOT EXISTS alerts (
    id             TEXT PRIMARY KEY,               -- evt_… (the WebSocket event_id)
    event_id       TEXT        NOT NULL REFERENCES geofence_events (id) ON DELETE CASCADE,
    rule_ids       TEXT[]      NOT NULL DEFAULT '{}',  -- rules that matched; empty = implicit restricted-zone alert
    payload        JSONB       NOT NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_alerts_created ON alerts (created_at DESC);
