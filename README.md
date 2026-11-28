# Geofence Tracker

Geofencing and vehicle tracking with real-time alerts. Draw zones on a map, register vehicles, stream their positions, and get notified the moment a vehicle enters or leaves a monitored zone, especially restricted ones.

| | |
|---|---|
| **Frontend** | https://geofence-tracker-one.vercel.app |
| **Backend API** | https://geofence-backend-dz00.onrender.com ([`/health`](https://geofence-backend-dz00.onrender.com/health)) |
| **WebSocket** | `wss://geofence-backend-dz00.onrender.com/ws/alerts` |
| **Docker Hub** | [`mandalvashkar/geofence-backend`](https://hub.docker.com/r/mandalvashkar/geofence-backend) (`docker pull mandalvashkar/geofence-backend:latest`) |
| **Video walkthrough** | [Live demo (5 min, Google Drive)](https://drive.google.com/file/d/14wSHnmTHU82iFfTu6cqgZVeXlsrIO8Sw/view?usp=sharing) |

> The backend runs on Render's free plan, which sleeps after 15 minutes of inactivity. The first request after that can take ~50 s while it wakes up; the frontend shows "Reconnecting…" until then.

Setup, configuration, curl examples and the architecture are in **[SETUP.md](SETUP.md)**.

```bash
docker compose --profile full up -d --build   # UI http://localhost:3000, API http://localhost:8080
./scripts/demo.sh                             # seed data and drive a vehicle through the zones
```

## Stack

- **Backend:** Go 1.26 on the standard library `net/http` router (method + path patterns), pgx v5, gorilla/websocket, `x/time/rate`
- **Database:** PostgreSQL 16 + PostGIS 3.4 (GiST-indexed polygons, `ST_Covers` point-in-polygon)
- **Real-time:** WebSocket at `/ws/alerts`
- **Frontend:** React 19 + Vite + TypeScript, React Query, Leaflet (react-leaflet) with OpenStreetMap tiles, Sonner toasts
- **Infra:** multi-stage Dockerfile (distroless, non-root), Docker Compose

## What's implemented

- All 9 required endpoints with the exact paths and shapes. Every response, including errors, 401 and 429, carries `time_ns`.
- Validation: closed polygon, at least 3 unique points, lat/lng ranges, no self-intersections (checked in Go, then `ST_IsValid` in PostGIS), duplicate vehicle numbers, ISO 8601 timestamps, timestamps too far in the future.
- Entry/exit detection against stored membership state. It is transactional and serialized per vehicle, so concurrent updates can't double-fire. Out-of-order (stale) updates are kept as history and ignored for state.
- Alert rules for a specific vehicle or all vehicles, on entry, exit or both. Restricted-zone breaches always alert (configurable). Every event and every alert is persisted.
- Asynchronous WebSocket fan-out: non-blocking publish, a bounded queue per client, ping/pong keep-alive, slow clients dropped, origin checks.
- Frontend:
  - draw geofences on the map or type coordinates, kept in sync both ways
  - click-to-move vehicles
  - live toasts and an alert feed, backfilled after a reconnect
  - violation history with filters and pagination
  - loading, empty and error states throughout; responsive down to phone width
- **Bonus:**
  - rate limiting on `POST /vehicles/location` (per-IP token bucket)
  - optional API-key auth
  - limit/offset pagination with `total_count` on every list
  - unit tests plus PostGIS integration tests

Additions beyond the spec (all backwards-compatible):

- endpoints: `DELETE /geofences/{id}`, `PATCH`/`DELETE /alerts/{id}`, `GET /alerts/history`, `GET /health`
- response fields: `current_location` on vehicles, `events`/`stale` on location updates, pagination fields on lists

## Known gaps and roadmap

| Area | Today | Next step |
|---|---|---|
| Horizontal scaling of WebSockets | The hub is in-process, so alerts only reach clients connected to the same replica | Fan out through Postgres `LISTEN/NOTIFY` or Redis pub/sub. Each replica subscribes and pushes to its own clients (~0.5 day) |
| Delivery guarantees | At-most-once over the socket. Missed alerts are recovered from `/alerts/history` on reconnect | Resume with `?since=<event_id>` so the server replays the gap (~0.5 day) |
| Throughput | One transaction per location update (~2–5 ms locally) | Batch ingestion endpoint, then a queue (Kafka/NATS) that partitions by vehicle so per-vehicle ordering holds while workers scale out |
| Many geofences | GiST index; the exact test is O(vertices) per candidate | `ST_Subdivide` large polygons into an auxiliary table, and cache active geofences in memory with an R-tree for a DB-free hot path |
| Geometry | Planar `geometry` in SRID 4326 | Polygons crossing the antimeridian aren't supported. Use `geography` or split polygons if global coverage matters |
| Location history growth | Unbounded `vehicle_locations` table | Time-partition it (or use TimescaleDB) with a retention policy |
| Auth | One shared API key. In the browser build it is visible to anyone who opens the app | User auth (JWT/OIDC) with per-tenant data scoping. The WebSocket gets a short-lived token |
| Geofence edits | Create/delete only. Deleting a zone silently drops vehicles' membership (no exit event) | `PUT /geofences/{id}` that recomputes membership and emits synthetic exit events |
| Observability | Structured JSON logs | Prometheus metrics (update latency, alerts/s, WS clients) and OpenTelemetry traces |
| Frontend tests | Type-checked only | Vitest for `lib/geo` parsing and the stream hook. Playwright for the draw → move → alert flow |
