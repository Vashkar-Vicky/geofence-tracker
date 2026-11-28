import { useState } from 'react'
import { useGeofences, useVehicles, useViolations } from '../api/hooks'
import type { ViolationFilters } from '../api/types'
import { formatCoord, formatDateTime, localInputToIso } from '../lib/format'
import { useWorkspace } from '../workspace'
import { Button, CategoryBadge, EmptyState, ErrorNotice, EventBadge, Field, Section, Spinner } from './ui'

const PAGE_SIZES = [25, 50, 100, 250, 500]

interface FormState {
  vehicle_id: string
  geofence_id: string
  event_type: '' | 'entry' | 'exit'
  start: string // datetime-local
  end: string
}

const EMPTY: FormState = { vehicle_id: '', geofence_id: '', event_type: '', start: '', end: '' }

export function HistoryPanel() {
  const vehicles = useVehicles()
  const geofences = useGeofences()
  const { focusPoint } = useWorkspace()
  const [form, setForm] = useState<FormState>(EMPTY)
  const [pageSize, setPageSize] = useState(50)
  const [page, setPage] = useState(0)

  const startIso = localInputToIso(form.start)
  const endIso = localInputToIso(form.end)
  const rangeError = startIso && endIso && startIso > endIso ? 'The start must be before the end.' : undefined

  const filters: ViolationFilters = {
    vehicle_id: form.vehicle_id,
    geofence_id: form.geofence_id,
    event_type: form.event_type,
    start_date: rangeError ? undefined : startIso,
    end_date: rangeError ? undefined : endIso,
    limit: pageSize,
    offset: page * pageSize,
  }
  const history = useViolations(filters)

  const update = (patch: Partial<FormState>) => {
    setForm((f) => ({ ...f, ...patch }))
    setPage(0) // new filters start from the first page
  }

  const total = history.data?.total_count ?? 0
  const rows = history.data?.violations ?? []
  const pageCount = Math.max(1, Math.ceil(total / pageSize))
  const from = total === 0 ? 0 : page * pageSize + 1
  const to = Math.min(total, (page + 1) * pageSize)
  const hasFilters = JSON.stringify(form) !== JSON.stringify(EMPTY)

  return (
    <Section title="Geofence event history" actions={history.isFetching && !history.isLoading ? <Spinner /> : null}>
      <div className="form">
        <div className="grid-2">
          <Field label="Vehicle" htmlFor="h-veh">
            <select id="h-veh" value={form.vehicle_id} onChange={(e) => update({ vehicle_id: e.target.value })}>
              <option value="">All vehicles</option>
              {vehicles.data?.vehicles.map((v) => (
                <option key={v.id} value={v.id}>
                  {v.vehicle_number}
                </option>
              ))}
            </select>
          </Field>
          <Field label="Geofence" htmlFor="h-geo">
            <select id="h-geo" value={form.geofence_id} onChange={(e) => update({ geofence_id: e.target.value })}>
              <option value="">All geofences</option>
              {geofences.data?.geofences.map((g) => (
                <option key={g.id} value={g.id}>
                  {g.name}
                </option>
              ))}
            </select>
          </Field>
          <Field label="From" htmlFor="h-start" error={rangeError}>
            <input id="h-start" type="datetime-local" value={form.start} onChange={(e) => update({ start: e.target.value })} />
          </Field>
          <Field label="To" htmlFor="h-end">
            <input id="h-end" type="datetime-local" value={form.end} onChange={(e) => update({ end: e.target.value })} />
          </Field>
          <Field label="Event" htmlFor="h-type">
            <select id="h-type" value={form.event_type} onChange={(e) => update({ event_type: e.target.value as FormState['event_type'] })}>
              <option value="">Entries and exits</option>
              <option value="entry">Entries only</option>
              <option value="exit">Exits only</option>
            </select>
          </Field>
          <Field label="Rows per page" htmlFor="h-size">
            <select
              id="h-size"
              value={pageSize}
              onChange={(e) => {
                setPageSize(Number(e.target.value))
                setPage(0)
              }}
            >
              {PAGE_SIZES.map((n) => (
                <option key={n} value={n}>
                  {n}
                </option>
              ))}
            </select>
          </Field>
        </div>
        {hasFilters && (
          <div className="row row-end">
            <Button size="sm" variant="ghost" onClick={() => update(EMPTY)}>
              Clear filters
            </Button>
          </div>
        )}
      </div>

      {history.isLoading ? (
        <Spinner label="Loading history…" />
      ) : history.error ? (
        <ErrorNotice error={history.error} onRetry={() => history.refetch()} />
      ) : rows.length === 0 ? (
        <EmptyState title="No events found">
          {hasFilters ? 'Try widening the filters.' : 'Entries and exits appear here once vehicles move through geofences.'}
        </EmptyState>
      ) : (
        <>
          <div className={`table-wrap ${history.isPlaceholderData ? 'is-stale' : ''}`}>
            <table className="table">
              <thead>
                <tr>
                  <th>When</th>
                  <th>Vehicle</th>
                  <th>Event</th>
                  <th>Geofence</th>
                  <th>Location</th>
                </tr>
              </thead>
              <tbody>
                {rows.map((v) => (
                  <tr key={v.id}>
                    <td className="nowrap">{formatDateTime(v.timestamp)}</td>
                    <td className="nowrap">{v.vehicle_number}</td>
                    <td>
                      <EventBadge type={v.event_type} />
                    </td>
                    <td>
                      {v.geofence_name}
                      <br />
                      <CategoryBadge category={v.category} />
                    </td>
                    <td>
                      <button type="button" className="link mono" onClick={() => focusPoint(v.latitude, v.longitude)}>
                        {formatCoord(v.latitude, v.longitude)}
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <nav className="pager" aria-label="Pagination">
            <span>
              {from}–{to} of {total.toLocaleString()}
            </span>
            <div className="row">
              <Button size="sm" onClick={() => setPage(0)} disabled={page === 0}>
                « First
              </Button>
              <Button size="sm" onClick={() => setPage((p) => p - 1)} disabled={page === 0}>
                ‹ Prev
              </Button>
              <span className="muted">
                Page {page + 1} / {pageCount}
              </span>
              <Button size="sm" onClick={() => setPage((p) => p + 1)} disabled={page + 1 >= pageCount}>
                Next ›
              </Button>
            </div>
          </nav>
        </>
      )}
    </Section>
  )
}
