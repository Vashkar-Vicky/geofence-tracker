#!/usr/bin/env bash
# Seeds demo data and drives one vehicle through the zones so entry/exit
# alerts fire. Open the frontend first to watch the alerts arrive live.
#
#   ./scripts/demo.sh                      # against http://localhost:8080
#   API=https://my-backend.example.com ./scripts/demo.sh
#   API_KEY=secret ./scripts/demo.sh       # if the backend requires a key
set -euo pipefail

API="${API:-http://localhost:8080}"
DELAY="${DELAY:-2}"
AUTH=()
[[ -n "${API_KEY:-}" ]] && AUTH=(-H "X-API-Key: ${API_KEY}")

post() { curl -sS -X POST "$API$1" -H 'Content-Type: application/json' ${AUTH[@]+"${AUTH[@]}"} -d "$2"; }
field() { python3 -c "import sys, json; print(json.load(sys.stdin)['$1'])"; }
now() { date -u +%Y-%m-%dT%H:%M:%SZ; }

echo "== Creating geofences"
DOWNTOWN=$(post /geofences '{
  "name": "Downtown Delivery Zone",
  "description": "Main delivery area for downtown customers",
  "coordinates": [[37.7749,-122.4194],[37.7849,-122.4194],[37.7849,-122.4094],[37.7749,-122.4094],[37.7749,-122.4194]],
  "category": "delivery_zone"}' | field id)
RESTRICTED=$(post /geofences '{
  "name": "Union Square No-Truck Zone",
  "description": "Heavy vehicles prohibited",
  "coordinates": [[37.7860,-122.4105],[37.7895,-122.4105],[37.7895,-122.4045],[37.7860,-122.4045],[37.7860,-122.4105]],
  "category": "restricted_zone"}' | field id)
post /geofences '{
  "name": "Bay Bridge Toll Plaza",
  "coordinates": [[37.7800,-122.3960],[37.7840,-122.3960],[37.7840,-122.3900],[37.7800,-122.3900],[37.7800,-122.3960]],
  "category": "toll_zone"}' >/dev/null
echo "   downtown=$DOWNTOWN restricted=$RESTRICTED"

echo "== Registering vehicle"
SUFFIX=$((RANDOM % 9000 + 1000))
VEHICLE=$(post /vehicles "{\"vehicle_number\":\"KA-01-AB-$SUFFIX\",\"driver_name\":\"John Doe\",\"vehicle_type\":\"truck\",\"phone\":\"+1234567890\"}" | field id)
echo "   vehicle=$VEHICLE (KA-01-AB-$SUFFIX)"

echo "== Alert rule: entry + exit on the delivery zone for this vehicle"
post /alerts/configure "{\"geofence_id\":\"$DOWNTOWN\",\"vehicle_id\":\"$VEHICLE\",\"event_type\":\"both\"}"; echo

move() {
  echo "-- $1"
  post /vehicles/location "{\"vehicle_id\":\"$VEHICLE\",\"latitude\":$2,\"longitude\":$3,\"timestamp\":\"$(now)\"}"
  echo
  sleep "$DELAY"
}

echo "== Driving the route (watch the frontend)"
move "outside every zone"            37.7700 -122.4300
move "enter the delivery zone"       37.7800 -122.4150
move "still inside (no new event)"   37.7820 -122.4120
move "leave the delivery zone"       37.7880 -122.4080   # exits downtown, enters restricted zone
move "leave the restricted zone"     37.7920 -122.4000

echo "== History for this vehicle"
curl -sS "$API/violations/history?vehicle_id=$VEHICLE" ${AUTH[@]+"${AUTH[@]}"}; echo
