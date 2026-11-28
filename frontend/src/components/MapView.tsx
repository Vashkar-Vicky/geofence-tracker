import { useEffect, useMemo, useRef } from 'react'
import L from 'leaflet'
import { CircleMarker, MapContainer, Marker, Polygon, Polyline, Popup, TileLayer, Tooltip, useMap, useMapEvents } from 'react-leaflet'
import { useGeofences, useVehicles } from '../api/hooks'
import type { Geofence, Vehicle } from '../api/types'
import { CATEGORY_COLOR, CATEGORY_LABEL, formatCoord, formatRelative } from '../lib/format'
import { useWorkspace } from '../workspace'
import { Button, CategoryBadge } from './ui'

const DEFAULT_CENTER: [number, number] = [37.7799, -122.4144] // San Francisco, matching the API examples
const DEFAULT_ZOOM = 13

function escapeHtml(s: string) {
  return s.replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c]!)
}

function vehicleIcon(v: Vehicle, selected: boolean, flashing: boolean) {
  const classes = ['veh-pin', selected && 'veh-pin-selected', flashing && 'veh-pin-flash'].filter(Boolean).join(' ')
  return L.divIcon({
    className: 'veh-icon',
    html: `<div class="${classes}"><span class="veh-dot"></span><span class="veh-label">${escapeHtml(v.vehicle_number)}</span></div>`,
    iconSize: [0, 0],
    iconAnchor: [0, 0],
  })
}

function ClickHandler() {
  const { handleMapClick } = useWorkspace()
  useMapEvents({ click: (e) => handleMapClick(e.latlng.lat, e.latlng.lng) })
  return null
}

/** Moves the map when something asks for focus, and fits all geofences once on load. */
function FocusController({ geofences }: { geofences: Geofence[] }) {
  const map = useMap()
  const { focus } = useWorkspace()
  const fittedOnce = useRef(false)

  useEffect(() => {
    if (fittedOnce.current || geofences.length === 0) return
    fittedOnce.current = true
    const bounds = L.latLngBounds(geofences.flatMap((g) => g.coordinates))
    map.fitBounds(bounds, { padding: [40, 40], maxZoom: 15 })
  }, [geofences, map])

  useEffect(() => {
    if (!focus) return
    if (focus.kind === 'point') {
      map.flyTo([focus.lat, focus.lng], Math.max(map.getZoom(), 15), { duration: 0.8 })
    } else {
      const g = geofences.find((x) => x.id === focus.id)
      if (g) map.flyToBounds(L.latLngBounds(g.coordinates), { padding: [60, 60], maxZoom: 16, duration: 0.8 })
    }
    // Only react to new focus requests, not to geofence refetches.
  }, [focus?.nonce, map])

  return null
}

function ModeBanner() {
  const { mapMode, setMapMode, draftPoints, setDraftPoints, selectedVehicleId, sendOnMapClick } = useWorkspace()
  const vehicles = useVehicles()
  if (mapMode === 'idle') return null

  if (mapMode === 'draw') {
    const n = draftPoints.length
    return (
      <div className="map-banner" role="status">
        <span>
          <strong>Drawing geofence:</strong> click the map to add corners ({n} added
          {n < 3 ? `, ${3 - n} more needed` : ''}).
        </span>
        <div className="map-banner-actions">
          <Button size="sm" variant="ghost" disabled={n === 0} onClick={() => setDraftPoints((p) => p.slice(0, -1))}>
            Undo
          </Button>
          <Button size="sm" variant="primary" onClick={() => setMapMode('idle')}>
            Done
          </Button>
        </div>
      </div>
    )
  }

  const vehicle = vehicles.data?.vehicles.find((v) => v.id === selectedVehicleId)
  return (
    <div className="map-banner" role="status">
      <span>
        <strong>Placing {vehicle?.vehicle_number ?? 'vehicle'}:</strong> click the map to{' '}
        {sendOnMapClick ? 'move it there (sends an update)' : 'fill in the coordinates'}.
      </span>
      <Button size="sm" variant="primary" onClick={() => setMapMode('idle')}>
        Done
      </Button>
    </div>
  )
}

function Legend() {
  return (
    <div className="map-legend" aria-label="Map legend">
      {Object.entries(CATEGORY_COLOR).map(([cat, color]) => (
        <span key={cat}>
          <i style={{ background: color }} />
          {CATEGORY_LABEL[cat as keyof typeof CATEGORY_LABEL]}
        </span>
      ))}
    </div>
  )
}

export function MapView() {
  const geofences = useGeofences()
  const vehicles = useVehicles()
  const {
    mapMode,
    draftPoints,
    selectedVehicleId,
    selectVehicle,
    setTab,
    focusGeofence,
    flashingVehicles,
    locationDraft,
  } = useWorkspace()

  const geofenceList = useMemo(() => geofences.data?.geofences ?? [], [geofences.data])
  const vehicleList = vehicles.data?.vehicles ?? []
  const interactive = mapMode === 'idle'

  const pickedLat = Number(locationDraft.latitude)
  const pickedLng = Number(locationDraft.longitude)
  const showPicked =
    mapMode === 'place' && locationDraft.latitude !== '' && Number.isFinite(pickedLat) && Number.isFinite(pickedLng)

  return (
    <div className={`map-wrap ${mapMode !== 'idle' ? 'map-picking' : ''}`}>
      <MapContainer center={DEFAULT_CENTER} zoom={DEFAULT_ZOOM} className="map" worldCopyJump>
        <TileLayer
          attribution='&copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a> contributors'
          url="https://tile.openstreetmap.org/{z}/{x}/{y}.png"
          maxZoom={19}
        />
        <ClickHandler />
        <FocusController geofences={geofenceList} />

        {geofenceList.map((g) => (
          <Polygon
            key={`${g.id}-${interactive}`}
            positions={g.coordinates}
            interactive={interactive}
            pathOptions={{
              color: CATEGORY_COLOR[g.category],
              weight: 2,
              fillOpacity: g.category === 'restricted_zone' ? 0.2 : 0.12,
              dashArray: g.category === 'restricted_zone' ? '6 4' : undefined,
            }}
          >
            <Tooltip sticky>{g.name}</Tooltip>
            <Popup>
              <div className="popup">
                <strong>{g.name}</strong>
                <CategoryBadge category={g.category} />
                {g.description && <p>{g.description}</p>}
                <button type="button" className="link" onClick={() => focusGeofence(g.id)}>
                  Zoom to geofence
                </button>
              </div>
            </Popup>
          </Polygon>
        ))}

        {draftPoints.length > 0 && (
          <>
            <Polyline positions={draftPoints} pathOptions={{ color: '#7c3aed', weight: 2 }} interactive={false} />
            {draftPoints.length >= 3 && (
              <Polyline
                positions={[draftPoints[draftPoints.length - 1], draftPoints[0]]}
                pathOptions={{ color: '#7c3aed', weight: 2, dashArray: '4 6' }}
                interactive={false}
              />
            )}
            {draftPoints.map((p, i) => (
              <CircleMarker
                key={`${i}-${p[0]}-${p[1]}`}
                center={p}
                radius={i === 0 ? 6 : 4}
                interactive={false}
                pathOptions={{ color: '#7c3aed', fillColor: '#fff', fillOpacity: 1, weight: 2 }}
              />
            ))}
          </>
        )}

        {vehicleList
          .filter((v) => v.current_location)
          .map((v) => (
            <Marker
              key={`${v.id}-${interactive}`}
              position={[v.current_location!.latitude, v.current_location!.longitude]}
              icon={vehicleIcon(v, v.id === selectedVehicleId, flashingVehicles.has(v.id))}
              interactive={interactive}
              zIndexOffset={v.id === selectedVehicleId ? 1000 : 0}
              eventHandlers={{
                click: () => {
                  selectVehicle(v.id)
                  setTab('vehicles')
                },
              }}
            >
              <Tooltip direction="top" offset={[0, -14]}>
                {v.vehicle_number} · {v.driver_name}
                <br />
                {formatCoord(v.current_location!.latitude, v.current_location!.longitude)} ·{' '}
                {formatRelative(v.current_location!.timestamp)}
              </Tooltip>
            </Marker>
          ))}

        {showPicked && (
          <CircleMarker
            center={[pickedLat, pickedLng]}
            radius={8}
            interactive={false}
            pathOptions={{ color: '#7c3aed', fillColor: '#7c3aed', fillOpacity: 0.35 }}
          />
        )}
      </MapContainer>
      <ModeBanner />
      <Legend />
      {(geofences.isLoading || vehicles.isLoading) && (
        <div className="map-loading">
          <span className="spinner" aria-hidden="true" /> Loading map data…
        </div>
      )}
    </div>
  )
}
