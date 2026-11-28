import { useState, type FormEvent } from 'react'
import { toast } from 'sonner'
import type { ApiError } from '../api/client'
import { useAlertRules, useConfigureAlert, useDeleteAlertRule, useGeofences, useSetAlertRuleStatus, useVehicles } from '../api/hooks'
import type { AlertRule, RuleEventType } from '../api/types'
import { CATEGORY_LABEL, formatRelative } from '../lib/format'
import { Button, EmptyState, ErrorNotice, EventBadge, Field, Section, Spinner } from './ui'

const EVENT_TYPES: { value: RuleEventType; label: string }[] = [
  { value: 'entry', label: 'Entry' },
  { value: 'exit', label: 'Exit' },
  { value: 'both', label: 'Both' },
]

function ConfigureAlertForm() {
  const geofences = useGeofences()
  const vehicles = useVehicles()
  const configure = useConfigureAlert()
  const [geofenceId, setGeofenceId] = useState('')
  const [vehicleId, setVehicleId] = useState('')
  const [eventType, setEventType] = useState<RuleEventType>('entry')
  const [error, setError] = useState<string>()

  const onSubmit = async (e: FormEvent) => {
    e.preventDefault()
    if (!geofenceId) {
      setError('Choose a geofence to monitor.')
      return
    }
    setError(undefined)
    try {
      await configure.mutateAsync({ geofence_id: geofenceId, vehicle_id: vehicleId || undefined, event_type: eventType })
      toast.success('Alert rule created', { description: 'Matching entries/exits will now appear as live alerts.' })
    } catch (err) {
      setError((err as ApiError).message)
    }
  }

  const geofenceList = geofences.data?.geofences ?? []

  return (
    <form className="form" onSubmit={onSubmit} noValidate>
      <Field label="Geofence" htmlFor="ar-geo" error={error}>
        <select id="ar-geo" value={geofenceId} onChange={(e) => setGeofenceId(e.target.value)} disabled={geofences.isLoading}>
          <option value="">{geofences.isLoading ? 'Loading…' : geofenceList.length ? 'Select a geofence' : 'Create a geofence first'}</option>
          {geofenceList.map((g) => (
            <option key={g.id} value={g.id}>
              {g.name} ({CATEGORY_LABEL[g.category]})
            </option>
          ))}
        </select>
      </Field>
      <Field label="Vehicle" htmlFor="ar-veh" hint="Leave as “All vehicles” to watch every vehicle.">
        <select id="ar-veh" value={vehicleId} onChange={(e) => setVehicleId(e.target.value)}>
          <option value="">All vehicles</option>
          {vehicles.data?.vehicles.map((v) => (
            <option key={v.id} value={v.id}>
              {v.vehicle_number} · {v.driver_name}
            </option>
          ))}
        </select>
      </Field>
      <fieldset className="field">
        <legend>Alert on</legend>
        <div className="segmented" role="radiogroup">
          {EVENT_TYPES.map((t) => (
            <label key={t.value} className={eventType === t.value ? 'segmented-on' : ''}>
              <input type="radio" name="event_type" value={t.value} checked={eventType === t.value} onChange={() => setEventType(t.value)} />
              {t.label}
            </label>
          ))}
        </div>
      </fieldset>
      <p className="field-hint">Entering a restricted zone always raises an alert, even without a rule.</p>
      <div className="row row-end">
        <Button type="submit" variant="primary" loading={configure.isPending}>
          Create alert rule
        </Button>
      </div>
    </form>
  )
}

function RuleItem({ rule }: { rule: AlertRule }) {
  const setStatus = useSetAlertRuleStatus()
  const remove = useDeleteAlertRule()
  const active = rule.status === 'active'

  const toggle = async () => {
    try {
      await setStatus.mutateAsync({ id: rule.alert_id, status: active ? 'inactive' : 'active' })
    } catch (err) {
      toast.error('Could not update rule', { description: (err as Error).message })
    }
  }
  const onDelete = async () => {
    if (!window.confirm('Delete this alert rule?')) return
    try {
      await remove.mutateAsync(rule.alert_id)
      toast.success('Alert rule deleted')
    } catch (err) {
      toast.error('Could not delete rule', { description: (err as Error).message })
    }
  }

  return (
    <li className={`list-item ${active ? '' : 'list-item-muted'}`}>
      <div className="list-main">
        <span className="list-title">{rule.geofence_name}</span>
        <span className="list-meta">
          <EventBadge type={rule.event_type} />
          <span>{rule.vehicle_number ?? 'All vehicles'}</span>
          <span>{formatRelative(rule.created_at)}</span>
        </span>
        <span className="list-id">{rule.alert_id}</span>
      </div>
      <div className="list-actions">
        <label className="switch" title={active ? 'Active: click to pause' : 'Paused: click to activate'}>
          <input type="checkbox" checked={active} onChange={toggle} disabled={setStatus.isPending} />
          <span className="switch-track" aria-hidden="true" />
          <span className="sr-only">{active ? 'Active' : 'Paused'}</span>
        </label>
        <Button size="sm" variant="ghost" onClick={onDelete} loading={remove.isPending} aria-label="Delete rule">
          Delete
        </Button>
      </div>
    </li>
  )
}

function AlertRuleList() {
  const geofences = useGeofences()
  const vehicles = useVehicles()
  const [geofenceId, setGeofenceId] = useState('')
  const [vehicleId, setVehicleId] = useState('')
  const rules = useAlertRules(geofenceId, vehicleId)
  const list = rules.data?.alerts ?? []

  return (
    <Section
      title={`Alert rules${rules.data ? ` (${rules.data.total_count})` : ''}`}
      actions={rules.isFetching && !rules.isLoading ? <Spinner /> : null}
    >
      <div className="grid-2">
        <select aria-label="Filter by geofence" value={geofenceId} onChange={(e) => setGeofenceId(e.target.value)}>
          <option value="">All geofences</option>
          {geofences.data?.geofences.map((g) => (
            <option key={g.id} value={g.id}>
              {g.name}
            </option>
          ))}
        </select>
        <select aria-label="Filter by vehicle" value={vehicleId} onChange={(e) => setVehicleId(e.target.value)}>
          <option value="">All vehicles</option>
          {vehicles.data?.vehicles.map((v) => (
            <option key={v.id} value={v.id}>
              {v.vehicle_number}
            </option>
          ))}
        </select>
      </div>
      {rules.isLoading ? (
        <Spinner label="Loading rules…" />
      ) : rules.error ? (
        <ErrorNotice error={rules.error} onRetry={() => rules.refetch()} />
      ) : list.length === 0 ? (
        <EmptyState title="No alert rules">
          {geofenceId || vehicleId ? 'Nothing matches these filters.' : 'Add one above to get live notifications.'}
        </EmptyState>
      ) : (
        <ul className="list">
          {list.map((r) => (
            <RuleItem key={r.alert_id} rule={r} />
          ))}
        </ul>
      )}
    </Section>
  )
}

export function AlertRulesPanel() {
  return (
    <>
      <Section title="New alert rule">
        <ConfigureAlertForm />
      </Section>
      <AlertRuleList />
    </>
  )
}
