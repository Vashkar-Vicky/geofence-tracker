import { useState, type FormEvent } from 'react'
import { toast } from 'sonner'
import type { ApiError } from '../api/client'
import { useCreateVehicle, useVehicleLocation, useVehicles } from '../api/hooks'
import type { CreateVehicleRequest, Vehicle } from '../api/types'
import { formatCoord, formatDateTime, formatRelative, toLocalInputValue } from '../lib/format'
import { useWorkspace } from '../workspace'
import { Button, CategoryBadge, EmptyState, ErrorNotice, Field, Section, Spinner } from './ui'

const VEHICLE_TYPES = ['truck', 'van', 'car', 'motorcycle', 'bus']
const EMPTY_VEHICLE: CreateVehicleRequest = { vehicle_number: '', driver_name: '', vehicle_type: 'truck', phone: '' }

function RegisterVehicleForm() {
  const create = useCreateVehicle()
  const { selectVehicle } = useWorkspace()
  const [form, setForm] = useState(EMPTY_VEHICLE)
  const [errors, setErrors] = useState<Partial<Record<keyof CreateVehicleRequest | 'form', string>>>({})

  const set = (key: keyof CreateVehicleRequest) => (e: { target: { value: string } }) =>
    setForm((f) => ({ ...f, [key]: e.target.value }))

  const onSubmit = async (e: FormEvent) => {
    e.preventDefault()
    const next: typeof errors = {}
    if (!form.vehicle_number.trim()) next.vehicle_number = 'Enter the registration number.'
    if (!form.driver_name.trim()) next.driver_name = 'Enter the driver’s name.'
    if (!form.vehicle_type.trim()) next.vehicle_type = 'Choose a vehicle type.'
    if (!/^\+?[0-9][0-9 ()-]{5,19}$/.test(form.phone.trim())) next.phone = 'Enter a phone number such as +1234567890.'
    setErrors(next)
    if (Object.keys(next).length > 0) return
    try {
      const res = await create.mutateAsync(form)
      toast.success(`Vehicle ${res.vehicle_number} registered`, { description: 'Now set its location to start tracking.' })
      setForm(EMPTY_VEHICLE)
      selectVehicle(res.id)
    } catch (err) {
      const apiErr = err as ApiError
      const field = apiErr.field as keyof CreateVehicleRequest | undefined
      setErrors(field && field in EMPTY_VEHICLE ? { [field]: apiErr.message } : { form: apiErr.message })
    }
  }

  return (
    <form className="form" onSubmit={onSubmit} noValidate>
      <div className="grid-2">
        <Field label="Vehicle number" htmlFor="v-num" error={errors.vehicle_number}>
          <input id="v-num" value={form.vehicle_number} onChange={set('vehicle_number')} placeholder="KA-01-AB-1234" maxLength={32} />
        </Field>
        <Field label="Type" htmlFor="v-type" error={errors.vehicle_type}>
          <select id="v-type" value={form.vehicle_type} onChange={set('vehicle_type')}>
            {VEHICLE_TYPES.map((t) => (
              <option key={t} value={t}>
                {t[0].toUpperCase() + t.slice(1)}
              </option>
            ))}
          </select>
        </Field>
        <Field label="Driver name" htmlFor="v-driver" error={errors.driver_name}>
          <input id="v-driver" value={form.driver_name} onChange={set('driver_name')} placeholder="John Doe" maxLength={120} />
        </Field>
        <Field label="Driver phone" htmlFor="v-phone" error={errors.phone}>
          <input id="v-phone" type="tel" value={form.phone} onChange={set('phone')} placeholder="+1234567890" />
        </Field>
      </div>
      {errors.form && <ErrorNotice error={new Error(errors.form)} />}
      <div className="row row-end">
        <Button type="submit" variant="primary" loading={create.isPending}>
          Register vehicle
        </Button>
      </div>
    </form>
  )
}

function LocationForm({ vehicle }: { vehicle: Vehicle }) {
  const {
    mapMode,
    setMapMode,
    locationDraft,
    setLocationDraft,
    sendOnMapClick,
    setSendOnMapClick,
    sendLocation,
    sendingLocation,
  } = useWorkspace()
  const placing = mapMode === 'place'

  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    void sendLocation()
  }

  return (
    <form className="form" onSubmit={onSubmit} noValidate>
      <div className="row">
        <Button variant={placing ? 'primary' : 'secondary'} size="sm" onClick={() => setMapMode(placing ? 'idle' : 'place')}>
          {placing ? 'Stop picking' : 'Pick on map'}
        </Button>
        <label className="checkbox">
          <input type="checkbox" checked={sendOnMapClick} onChange={(e) => setSendOnMapClick(e.target.checked)} />
          Send immediately on map click
        </label>
      </div>
      <div className="grid-2">
        <Field label="Latitude" htmlFor="loc-lat">
          <input
            id="loc-lat"
            inputMode="decimal"
            value={locationDraft.latitude}
            onChange={(e) => setLocationDraft({ ...locationDraft, latitude: e.target.value })}
            placeholder="37.7849"
          />
        </Field>
        <Field label="Longitude" htmlFor="loc-lng">
          <input
            id="loc-lng"
            inputMode="decimal"
            value={locationDraft.longitude}
            onChange={(e) => setLocationDraft({ ...locationDraft, longitude: e.target.value })}
            placeholder="-122.4194"
          />
        </Field>
      </div>
      <Field label="Timestamp (your local time)" htmlFor="loc-ts">
        <div className="row">
          <input
            id="loc-ts"
            type="datetime-local"
            step={1}
            value={locationDraft.timestamp}
            onChange={(e) => setLocationDraft({ ...locationDraft, timestamp: e.target.value })}
          />
          <Button size="sm" variant="ghost" onClick={() => setLocationDraft({ ...locationDraft, timestamp: toLocalInputValue(new Date()) })}>
            Now
          </Button>
        </div>
      </Field>
      <div className="row row-end">
        <Button type="submit" variant="primary" loading={sendingLocation}>
          Send location for {vehicle.vehicle_number}
        </Button>
      </div>
    </form>
  )
}

function VehicleDetail({ vehicle }: { vehicle: Vehicle }) {
  const status = useVehicleLocation(vehicle.id)
  const { lastLocationResult, focusPoint, focusGeofence, selectVehicle } = useWorkspace()
  const loc = status.data?.current_location
  const result = lastLocationResult?.vehicleId === vehicle.id ? lastLocationResult : null

  return (
    <Section
      title={`${vehicle.vehicle_number}`}
      actions={
        <Button size="sm" variant="ghost" onClick={() => selectVehicle(null)}>
          Close
        </Button>
      }
    >
      <dl className="facts">
        <dt>Driver</dt>
        <dd>
          {vehicle.driver_name} · <a href={`tel:${vehicle.phone}`}>{vehicle.phone}</a>
        </dd>
        <dt>Type</dt>
        <dd className="capitalize">{vehicle.vehicle_type}</dd>
        <dt>Position</dt>
        <dd>
          {status.isLoading ? (
            <Spinner />
          ) : loc ? (
            <button type="button" className="link" onClick={() => focusPoint(loc.latitude, loc.longitude)}>
              {formatCoord(loc.latitude, loc.longitude)}
            </button>
          ) : (
            <span className="muted">No location yet</span>
          )}
          {loc && <span className="muted"> · {formatDateTime(loc.timestamp)}</span>}
        </dd>
        <dt>Inside</dt>
        <dd>
          {status.error ? (
            <span className="text-error">{status.error.message}</span>
          ) : status.data && status.data.current_geofences.length === 0 ? (
            <span className="muted">No geofences</span>
          ) : (
            <span className="tag-list">
              {status.data?.current_geofences.map((g) => (
                <button key={g.geofence_id} type="button" className="tag" onClick={() => focusGeofence(g.geofence_id)}>
                  {g.geofence_name} <CategoryBadge category={g.category} />
                </button>
              ))}
            </span>
          )}
        </dd>
      </dl>

      <h3 className="subhead">Update location</h3>
      <LocationForm vehicle={vehicle} />

      {result && (
        <div className={`result ${result.stale ? 'result-muted' : ''}`} aria-live="polite">
          <p className="result-title">
            Last update {result.stale ? 'was older than the current position (kept as history)' : 'applied'} ·{' '}
            <span className="muted">{Number(result.time_ns) / 1e6} ms server time</span>
          </p>
          {result.events.length > 0 && (
            <ul className="result-events">
              {result.events.map((ev) => (
                <li key={ev.geofence_id + ev.event_type}>
                  <span className={`event-dot event-${ev.event_type}`} />
                  {ev.event_type === 'entry' ? 'Entered' : 'Left'} <strong>{ev.geofence_name}</strong>{' '}
                  <CategoryBadge category={ev.category} /> {ev.alerted ? '· alert sent' : '· no alert rule'}
                </li>
              ))}
            </ul>
          )}
          <p className="muted">
            {result.current_geofences.length === 0
              ? 'Currently outside all geofences.'
              : `Currently inside: ${result.current_geofences.map((g) => g.geofence_name).join(', ')}`}
          </p>
        </div>
      )}
    </Section>
  )
}

function VehicleList() {
  const vehicles = useVehicles()
  const { selectedVehicleId, selectVehicle, focusPoint } = useWorkspace()
  const list = vehicles.data?.vehicles ?? []

  return (
    <Section title={`Vehicles${vehicles.data ? ` (${vehicles.data.total_count})` : ''}`}>
      {vehicles.isLoading ? (
        <Spinner label="Loading vehicles…" />
      ) : vehicles.error ? (
        <ErrorNotice error={vehicles.error} onRetry={() => vehicles.refetch()} />
      ) : list.length === 0 ? (
        <EmptyState title="No vehicles yet">Register one above to start tracking.</EmptyState>
      ) : (
        <ul className="list">
          {list.map((v) => (
            <li key={v.id} className={`list-item ${v.id === selectedVehicleId ? 'list-item-on' : ''}`}>
              <button
                type="button"
                className="list-main"
                onClick={() => {
                  selectVehicle(v.id)
                  if (v.current_location) focusPoint(v.current_location.latitude, v.current_location.longitude)
                }}
              >
                <span className="list-title">
                  {v.vehicle_number} <span className="muted capitalize">· {v.vehicle_type}</span>
                </span>
                <span className="list-meta">
                  <span>{v.driver_name}</span>
                  <span>{v.phone}</span>
                </span>
                <span className="list-meta">
                  {v.current_location ? (
                    <span>
                      📍 {formatCoord(v.current_location.latitude, v.current_location.longitude)} ·{' '}
                      {formatRelative(v.current_location.timestamp)}
                    </span>
                  ) : (
                    <span className="muted">No location reported yet</span>
                  )}
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </Section>
  )
}

export function VehiclePanel() {
  const { selectedVehicleId } = useWorkspace()
  const vehicles = useVehicles()
  const selected = vehicles.data?.vehicles.find((v) => v.id === selectedVehicleId)

  return (
    <>
      {selected && <VehicleDetail key={selected.id} vehicle={selected} />}
      <Section title="Register vehicle">
        <RegisterVehicleForm />
      </Section>
      <VehicleList />
    </>
  )
}
