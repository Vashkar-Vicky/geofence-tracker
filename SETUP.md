# Setup Guide

## 1. Prerequisites

| Tool | Version | Needed for |
|---|---|---|
| Docker + Docker Compose | Docker 24+, Compose v2 | Running everything (recommended path) |
| Go | 1.26+ | Running/testing the backend without Docker |
| Node.js | 22+ (npm 10+) | Running/building the frontend |
| `curl`, `python3` | any | API examples and `scripts/demo.sh` |

The database is **PostgreSQL 16 + PostGIS 3.4** (`postgis/postgis:16-3.4-alpine`), started by Compose.

## 2. Quick start with Docker Compose

```bash
# Database + backend (API on http://localhost:8080)
docker compose up -d --build

# …or the whole stack including the frontend (UI on http://localhost:3000)
docker compose --profile full up -d --build

# Check it is up
curl http://localhost:8080/health
```

Migrations run automatically when the backend starts (embedded SQL, guarded by an advisory lock).

Stop with `docker compose down` (add `-v` to also delete the database volume).

### Seed demo data

With the frontend open, run the demo script to watch alerts arrive live:

```bash
./scripts/demo.sh                     # local backend
API=https://your-backend ./scripts/demo.sh
```

It creates three geofences, registers a vehicle, adds an alert rule and drives the vehicle through the zones (2 s between moves; `DELAY=0` to go fast).

## 3. Running without Docker (development)

### Backend

```bash
docker compose up -d db          # just PostGIS
cd backend
export DATABASE_URL='postgres://geofence:geofence@localhost:5432/geofence?sslmode=disable'
go run ./cmd/server
```

### Frontend

```bash
cd frontend
cp .env.example .env.local       # adjust VITE_API_URL if the backend is elsewhere
npm install
npm run dev                      # http://localhost:5173
```

### Configuration

Backend (environment variables):

| Variable | Default | Meaning |
|---|---|---|
| `DATABASE_URL` | — (required) | Postgres connection string |
| `PORT` | `8080` | HTTP port |
| `CORS_ALLOWED_ORIGINS` | `*` | Comma-separated browser origins allowed for REST + WebSocket, e.g. `https://geofence.vercel.app` |
| `API_KEY` | empty (auth off) | When set, every request needs `X-API-Key: <key>` (WebSocket: `?api_key=<key>`). `/health` stays public |
| `LOCATION_RATE_LIMIT_PER_SEC` | `20` | Token-bucket refill rate for `POST /vehicles/location`, per client IP |
| `LOCATION_RATE_LIMIT_BURST` | `40` | Bucket size (burst) |
| `TRUST_PROXY_HEADERS` | `false` | Use `X-Forwarded-For` as the client IP (enable only behind a proxy that sets it) |
| `ALWAYS_ALERT_RESTRICTED` | `true` | Restricted-zone entries/exits alert even with no rule configured |

Frontend (build-time, Vite):

| Variable | Default | Meaning |
|---|---|---|
| `VITE_API_URL` | `http://localhost:8080` | Backend base URL. The WebSocket URL is derived from it (`https` → `wss`) |
| `VITE_API_KEY` | empty | Sent as `X-API-Key` if the backend requires one |

## 4. Tests

```bash
cd backend
go test ./...                                   # unit tests (no database needed)

# Also run the PostGIS integration tests:
docker compose up -d db
TEST_DATABASE_URL='postgres://geofence:geofence@localhost:5432/geofence?sslmode=disable' go test -race ./...
```

| Package | What is covered |
|---|---|
| `internal/domain` | Polygon validation (closure, ranges, NaN, duplicates, collinear, self-intersecting "bow tie", vertex limit), location parsing (missing fields, `0` coordinates, future timestamps, time-zone normalisation), entry/exit diffing, alert-rule matching |
| `internal/httpapi` | Every endpoint returns `time_ns` (success *and* error), status codes, JSON error messages, pagination clamping, API-key auth, rate limiting (429 + `Retry-After`), CORS |
| `internal/realtime` | Broadcast to several clients, disconnect cleanup, origin check, `Publish` never blocks |
| `internal/store` (integration) | Real PostGIS: entry/exit + alerts end to end, boundary points count as inside, out-of-order updates, 10 concurrent updates record exactly one entry, `ST_IsValid` rejection |

Frontend: `cd frontend && npm run typecheck && npm run build`.

## 5. API testing guide

All responses are JSON and include `"time_ns"` (handler execution time in nanoseconds, as a string). Errors look like `{"error": "...", "field": "...", "time_ns": "..."}` with 400 (validation), 401 (API key), 404 (unknown id/route), 409 (duplicate), 429 (rate limit).

```bash
API=http://localhost:8080
# If API_KEY is set on the server, add: -H "X-API-Key: $API_KEY"
```

### Geofences

```bash
# Create (201)
curl -s -X POST $API/geofences -H 'Content-Type: application/json' -d '{
  "name": "Downtown Delivery Zone",
  "description": "Main delivery area for downtown customers",
  "coordinates": [[37.7749,-122.4194],[37.7849,-122.4194],[37.7849,-122.4094],[37.7749,-122.4094],[37.7749,-122.4194]],
  "category": "delivery_zone"
}'
# → {"id":"geo_…","name":"Downtown Delivery Zone","status":"active","time_ns":"…"}

# List, optionally filtered (pagination: limit default 100 / max 1000, offset)
curl -s "$API/geofences"
curl -s "$API/geofences?category=restricted_zone&limit=20&offset=0"

# Delete (extra endpoint; cascades rules, state and history)
curl -s -X DELETE $API/geofences/geo_xxx

# Validation example: not closed → 400
curl -s -X POST $API/geofences -H 'Content-Type: application/json' \
  -d '{"name":"x","category":"toll_zone","coordinates":[[0,0],[1,0],[1,1],[0,1]]}'
```

### Vehicles

```bash
# Register (201; 409 if the number is taken, case-insensitive)
curl -s -X POST $API/vehicles -H 'Content-Type: application/json' -d '{
  "vehicle_number": "KA-01-AB-1234", "driver_name": "John Doe",
  "vehicle_type": "truck", "phone": "+1234567890"
}'

# List (each vehicle also carries current_location, null until the first update)
curl -s $API/vehicles
```

### Location updates

```bash
VEH=veh_xxx
curl -s -X POST $API/vehicles/location -H 'Content-Type: application/json' -d "{
  \"vehicle_id\": \"$VEH\", \"latitude\": 37.7800, \"longitude\": -122.4150,
  \"timestamp\": \"$(date -u +%Y-%m-%dT%H:%M:%SZ)\"
}"
# → {"vehicle_id":"veh_…","location_updated":true,
#    "current_geofences":[{"geofence_id":"geo_…","geofence_name":"Downtown Delivery Zone","category":"delivery_zone","status":"inside"}],
#    "events":[{"geofence_id":"geo_…","event_type":"entry","alerted":true,…}], "time_ns":"…"}

# Current position + geofences
curl -s $API/vehicles/location/$VEH
```

`events` (what this update caused) and `stale` are additions to the spec. A timestamp older than the vehicle's latest known position is stored in history but returns `"stale": true` and does not change geofence state.

### Alert rules

```bash
# Create (201). Omit vehicle_id to watch all vehicles. event_type: entry | exit | both
curl -s -X POST $API/alerts/configure -H 'Content-Type: application/json' \
  -d '{"geofence_id":"geo_xxx","vehicle_id":"veh_xxx","event_type":"entry"}'

# List, optional filters
curl -s "$API/alerts?geofence_id=geo_xxx"
curl -s "$API/alerts?vehicle_id=veh_xxx"

# Manage (extra endpoints)
curl -s -X PATCH $API/alerts/alert_xxx -H 'Content-Type: application/json' -d '{"status":"inactive"}'
curl -s -X DELETE $API/alerts/alert_xxx

# Alerts already delivered over the WebSocket, newest first (extra endpoint)
curl -s "$API/alerts/history?limit=20"
```

### Violation history

```bash
curl -s "$API/violations/history?vehicle_id=veh_xxx&limit=100"
curl -s "$API/violations/history?geofence_id=geo_xxx&start_date=2025-01-01T00:00:00Z&end_date=2026-12-31T23:59:59Z"
curl -s "$API/violations/history?event_type=entry&limit=50&offset=50"   # page 2
```

`limit` defaults to 50 and is clamped to 500; `total_count` is the number of matching rows before paging.

### Real-time alerts (WebSocket)

```bash
# Any WebSocket client works, e.g. websocat or wscat:
websocat ws://localhost:8080/ws/alerts
npx wscat -c ws://localhost:8080/ws/alerts
# With an API key: ws://localhost:8080/ws/alerts?api_key=<key>
```

Then send a location update that crosses a monitored boundary. Each alert is one text frame:

```json
{
  "event_id": "evt_3f9a1c2b7d4e",
  "event_type": "entry",
  "timestamp": "2025-01-15T10:35:00Z",
  "vehicle": {"vehicle_id": "veh_…", "vehicle_number": "KA-01-AB-1234", "driver_name": "John Doe"},
  "geofence": {"geofence_id": "geo_…", "geofence_name": "Downtown Delivery Zone", "category": "delivery_zone"},
  "location": {"latitude": 37.78, "longitude": -122.415}
}
```

The server pings every 54 s; clients that don't answer within 60 s are dropped.

## 6. Frontend usage guide

The layout is a sidebar with four tabs, the map in the middle, and the live alert feed on the right (on screens narrower than 1200 px the feed opens from the **Alerts** button in the top bar; on phones the map sits above the panels). The dot in the top bar shows the WebSocket state: **Live**, or **Reconnecting…** while it retries with backoff.

1. **Geofences**: enter a name and category, then click **Draw on map** and click the corners on the map (Undo/Done in the banner). You can also paste coordinates (`[[lat, lng], …]` or one `lat, lng` per line); the text box and the map stay in sync, and the ring is closed automatically. The list filters by category; click an item to zoom to it.
2. **Vehicles**: register a vehicle, then select it (from the list or by clicking its marker). The detail card shows its position and the geofences it is inside. To move it, click **Pick on map** and click anywhere: with *Send immediately* ticked, each click is a location update. You can also type latitude, longitude and timestamp and press **Send**. The result box shows entries and exits and whether each raised an alert.
3. **Alert rules**: pick a geofence, a vehicle (or *All vehicles*) and Entry / Exit / Both. Rules can be paused with the switch or deleted. Restricted-zone entries always alert.
4. **History**: filter by vehicle, geofence, entry/exit and date range. Pages use limit/offset. Click a location to fly the map there.
5. **Live alerts**: alerts arrive as toasts (restricted-zone breaches in red) and in the feed. On load and after a reconnect the feed is backfilled from `/alerts/history`. The affected vehicle's marker pulses red for a few seconds.

## 7. Deployment

### Backend image (Docker Hub)

```bash
docker login
docker build -t <dockerhub-user>/geofence-backend:latest ./backend
docker push <dockerhub-user>/geofence-backend:latest
```

For Apple Silicon → amd64 hosts: `docker buildx build --platform linux/amd64 -t <user>/geofence-backend:latest --push ./backend`.

### Backend hosting

Any Docker host works (Render, Railway, Fly.io, a VM). You need:

- a PostGIS database. Managed options: Neon, Supabase, Railway (all support `CREATE EXTENSION postgis`). Set `DATABASE_URL` (add `sslmode=require` for managed DBs)
- `CORS_ALLOWED_ORIGINS=https://<your-frontend-domain>`
- `TRUST_PROXY_HEADERS=true` when behind the platform's load balancer, so rate limiting is per real client
- WebSocket support. Render, Railway and Fly support it out of the box; the frontend uses `wss://` automatically for `https://` APIs

### Frontend (Vercel / Netlify / Cloudflare Pages)

Root directory `frontend`, build `npm run build`, output `dist`, and set `VITE_API_URL=https://<your-backend>` in the project's environment variables. `vercel.json` and `public/_redirects` (Netlify) are included.

```bash
cd frontend && npx vercel --prod     # or connect the repo in the dashboard
```

## 8. Architecture overview

```
 React (Vite) ──REST──▶ Go net/http API ──pgx──▶ PostgreSQL + PostGIS
      ▲                     │  (handlers → store, one tx per location update)
      └──── WebSocket ◀── realtime.Hub (non-blocking fan-out)
```

```
backend/
  cmd/server/            main: config, DB, hub, HTTP server, graceful shutdown
  internal/config/       env parsing
  internal/domain/       pure rules: validation, entry/exit diff, alert matching, alert message
  internal/store/        PostGIS queries + embedded SQL migrations
  internal/httpapi/      routes, handlers, middleware (time_ns, CORS, API key, rate limit, recover, logging)
  internal/realtime/     WebSocket hub (gorilla/websocket)
frontend/src/
  api/                   fetch client, types, React Query hooks
  realtime/              useAlertStream (reconnecting WebSocket)
  workspace.tsx          shared UI state (tab, map mode, selection, live feed)
  components/            MapView, panels, LiveAlerts, UI primitives
```

**How a location update works.** One transaction runs the steps below; locking the vehicle row with `FOR UPDATE` makes concurrent updates for one vehicle run one at a time:

1. Insert into `vehicle_locations` (history).
2. If the timestamp is older than `last_location_at`, stop here: it is a stale report.
3. Point-in-polygon: `ST_Covers(boundary, point)` over a GiST index. The index narrows the candidates by bounding box, then the exact test runs. `ST_Covers` counts points on the boundary as inside.
4. Diff against `vehicle_geofence_state` (current membership) to get entries and exits.
5. Write events to `geofence_events`, load the matching active rules, and write the alerts that fire to `alerts`.
6. Commit, then `hub.Publish()` each alert. Publish only enqueues to a buffered channel, so the HTTP response is never blocked by slow sockets.

**Data model**

| Table | Purpose |
|---|---|
| `geofences` | `boundary geometry(Polygon,4326)` + GiST index; original `[lat,lng]` JSON kept for round-tripping |
| `vehicles` | Includes denormalised `last_location`/`last_location_at` for O(1) reads; case-insensitive unique `vehicle_number` |
| `vehicle_locations` | Append-only history, indexed `(vehicle_id, recorded_at DESC)` |
| `vehicle_geofence_state` | Which zones each vehicle is in right now |
| `alert_rules` | Unique per (geofence, vehicle-or-all, event type) |
| `geofence_events` | The violations history, indexed by time, vehicle+time, geofence+time |
| `alerts` | Every alert pushed, with its JSON payload and matched rule ids |
