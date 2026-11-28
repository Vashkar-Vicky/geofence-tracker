// Shared UI state: which tab is open, what the map is doing, the live alert
// feed, and the location form that both the panel and map clicks drive.
import { createContext, useCallback, useContext, useMemo, useRef, useState, type ReactNode } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { queryKeys, useAlertHistory, useUpdateLocation } from './api/hooks'
import type { AlertMessage, LatLngPair, LocationUpdateResponse } from './api/types'
import { useAlertStream, type StreamStatus } from './realtime/useAlertStream'
import { CATEGORY_LABEL, localInputToIso, toLocalInputValue } from './lib/format'

export type Tab = 'geofences' | 'vehicles' | 'rules' | 'history'
export type MapMode = 'idle' | 'draw' | 'place'

export type Focus =
  | { kind: 'geofence'; id: string; nonce: number }
  | { kind: 'point'; lat: number; lng: number; nonce: number }

export interface LocationDraft {
  latitude: string
  longitude: string
  timestamp: string // datetime-local value
}

interface Workspace {
  tab: Tab
  setTab: (tab: Tab) => void

  mapMode: MapMode
  setMapMode: (mode: MapMode) => void

  draftPoints: LatLngPair[]
  setDraftPoints: (points: LatLngPair[] | ((prev: LatLngPair[]) => LatLngPair[])) => void

  selectedVehicleId: string | null
  selectVehicle: (id: string | null) => void

  locationDraft: LocationDraft
  setLocationDraft: (draft: LocationDraft) => void
  sendOnMapClick: boolean
  setSendOnMapClick: (v: boolean) => void
  sendLocation: () => Promise<void>
  sendingLocation: boolean
  lastLocationResult: (LocationUpdateResponse & { vehicleId: string }) | null

  handleMapClick: (lat: number, lng: number) => void

  focus: Focus | null
  focusGeofence: (id: string) => void
  focusPoint: (lat: number, lng: number) => void

  liveAlerts: AlertMessage[]
  clearLiveAlerts: () => void
  unseenAlerts: number
  markAlertsSeen: () => void
  flashingVehicles: ReadonlySet<string>
  streamStatus: StreamStatus
}

const WorkspaceContext = createContext<Workspace | null>(null)

export function useWorkspace(): Workspace {
  const ctx = useContext(WorkspaceContext)
  if (!ctx) throw new Error('useWorkspace must be used inside <WorkspaceProvider>')
  return ctx
}

const FEED_LIMIT = 100
const FLASH_MS = 6000

function alertToast(alert: AlertMessage) {
  const verb = alert.event_type === 'entry' ? 'entered' : 'left'
  const title = `${alert.vehicle.vehicle_number} ${verb} ${alert.geofence.geofence_name}`
  const description = `${CATEGORY_LABEL[alert.geofence.category]} · driver ${alert.vehicle.driver_name}`
  if (alert.geofence.category === 'restricted_zone' && alert.event_type === 'entry') {
    toast.error(`Restricted zone breach: ${title}`, { description, duration: 10_000 })
  } else if (alert.event_type === 'entry') {
    toast.warning(title, { description })
  } else {
    toast.info(title, { description })
  }
}

export function WorkspaceProvider({ children }: { children: ReactNode }) {
  const qc = useQueryClient()
  const [tab, setTab] = useState<Tab>('geofences')
  const [mapMode, setMapMode] = useState<MapMode>('idle')
  const [draftPoints, setDraftPoints] = useState<LatLngPair[]>([])
  const [selectedVehicleId, setSelectedVehicleId] = useState<string | null>(null)
  const [locationDraft, setLocationDraft] = useState<LocationDraft>({
    latitude: '',
    longitude: '',
    timestamp: toLocalInputValue(new Date()),
  })
  const [sendOnMapClick, setSendOnMapClick] = useState(true)
  const [lastLocationResult, setLastLocationResult] = useState<Workspace['lastLocationResult']>(null)
  const [focus, setFocus] = useState<Focus | null>(null)
  const [streamAlerts, setStreamAlerts] = useState<AlertMessage[]>([])
  const [clearedBefore, setClearedBefore] = useState<Set<string>>(new Set())
  const [unseenAlerts, setUnseenAlerts] = useState(0)
  const [flashingVehicles, setFlashingVehicles] = useState<ReadonlySet<string>>(new Set())
  const nonce = useRef(0)

  const updateLocation = useUpdateLocation()
  const history = useAlertHistory()

  // Feed = live alerts first, then the backfilled history, de-duplicated.
  const liveAlerts = useMemo(() => {
    const seen = new Set<string>()
    const out: AlertMessage[] = []
    for (const a of [...streamAlerts, ...(history.data?.alerts ?? [])]) {
      if (seen.has(a.event_id) || clearedBefore.has(a.event_id)) continue
      seen.add(a.event_id)
      out.push(a)
    }
    return out.slice(0, FEED_LIMIT)
  }, [streamAlerts, history.data, clearedBefore])

  const onAlert = useCallback(
    (alert: AlertMessage) => {
      setStreamAlerts((prev) => [alert, ...prev.filter((a) => a.event_id !== alert.event_id)].slice(0, FEED_LIMIT))
      setUnseenAlerts((n) => n + 1)
      alertToast(alert)

      const id = alert.vehicle.vehicle_id
      setFlashingVehicles((prev) => new Set(prev).add(id))
      window.setTimeout(() => {
        setFlashingVehicles((prev) => {
          const next = new Set(prev)
          next.delete(id)
          return next
        })
      }, FLASH_MS)

      // Another client may have moved this vehicle: refresh what depends on it.
      qc.invalidateQueries({ queryKey: queryKeys.vehicles })
      qc.invalidateQueries({ queryKey: queryKeys.vehicleLocation(id) })
      qc.invalidateQueries({ queryKey: ['violations'] })
    },
    [qc],
  )

  const onReconnect = useCallback(() => {
    qc.invalidateQueries({ queryKey: queryKeys.alertHistory })
  }, [qc])

  const streamStatus = useAlertStream(onAlert, onReconnect)

  const selectVehicle = useCallback((id: string | null) => {
    setSelectedVehicleId(id)
    setLastLocationResult(null)
    setMapMode((m) => (m === 'place' ? 'idle' : m))
  }, [])

  const submitLocation = useCallback(
    async (vehicleId: string, draft: LocationDraft) => {
      const latitude = Number(draft.latitude)
      const longitude = Number(draft.longitude)
      const timestamp = localInputToIso(draft.timestamp)
      if (draft.latitude.trim() === '' || !Number.isFinite(latitude) || latitude < -90 || latitude > 90) {
        toast.error('Latitude must be a number between -90 and 90')
        return
      }
      if (draft.longitude.trim() === '' || !Number.isFinite(longitude) || longitude < -180 || longitude > 180) {
        toast.error('Longitude must be a number between -180 and 180')
        return
      }
      if (!timestamp) {
        toast.error('Pick a valid timestamp')
        return
      }
      try {
        const res = await updateLocation.mutateAsync({ vehicle_id: vehicleId, latitude, longitude, timestamp })
        setLastLocationResult({ ...res, vehicleId })
        if (res.stale) {
          toast.message('Stored as history only', {
            description: 'This timestamp is older than the latest known position, so it did not move the vehicle.',
          })
        } else if (res.events.length === 0) {
          toast.success('Location updated', {
            description:
              res.current_geofences.length === 0
                ? 'Not inside any geofence.'
                : `Inside ${res.current_geofences.map((g) => g.geofence_name).join(', ')}.`,
          })
        }
        // Entry/exit events with alerts are announced by the WebSocket toast;
        // events without an alert rule still deserve feedback here.
        for (const ev of res.events.filter((e) => !e.alerted)) {
          toast.message(`${ev.event_type === 'entry' ? 'Entered' : 'Left'} ${ev.geofence_name}`, {
            description: 'Recorded in history (no alert rule matches).',
          })
        }
      } catch (err) {
        toast.error('Location update failed', { description: (err as Error).message })
      }
    },
    [updateLocation],
  )

  const sendLocation = useCallback(async () => {
    if (!selectedVehicleId) {
      toast.error('Select a vehicle first')
      return
    }
    await submitLocation(selectedVehicleId, locationDraft)
  }, [selectedVehicleId, locationDraft, submitLocation])

  const handleMapClick = useCallback(
    (lat: number, lng: number) => {
      if (mapMode === 'draw') {
        setDraftPoints((prev) => [...prev, [lat, lng]])
      } else if (mapMode === 'place' && selectedVehicleId) {
        const draft = {
          latitude: lat.toFixed(6),
          longitude: lng.toFixed(6),
          timestamp: toLocalInputValue(new Date()),
        }
        setLocationDraft(draft)
        if (sendOnMapClick) void submitLocation(selectedVehicleId, draft)
      }
    },
    [mapMode, selectedVehicleId, sendOnMapClick, submitLocation],
  )

  const value: Workspace = {
    tab,
    setTab,
    mapMode,
    setMapMode,
    draftPoints,
    setDraftPoints,
    selectedVehicleId,
    selectVehicle,
    locationDraft,
    setLocationDraft,
    sendOnMapClick,
    setSendOnMapClick,
    sendLocation,
    sendingLocation: updateLocation.isPending,
    lastLocationResult,
    handleMapClick,
    focus,
    focusGeofence: (id) => setFocus({ kind: 'geofence', id, nonce: ++nonce.current }),
    focusPoint: (lat, lng) => setFocus({ kind: 'point', lat, lng, nonce: ++nonce.current }),
    liveAlerts,
    clearLiveAlerts: () => {
      setClearedBefore((prev) => new Set([...prev, ...liveAlerts.map((a) => a.event_id)]))
      setUnseenAlerts(0)
    },
    unseenAlerts,
    markAlertsSeen: () => setUnseenAlerts(0),
    flashingVehicles,
    streamStatus,
  }

  return <WorkspaceContext.Provider value={value}>{children}</WorkspaceContext.Provider>
}
