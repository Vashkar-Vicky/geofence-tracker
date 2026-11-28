import { useEffect, useState } from 'react'
import { useWorkspace } from '../workspace'
import { formatCoord, formatDateTime, formatRelative } from '../lib/format'
import { Button, CategoryBadge, EmptyState } from './ui'
import type { StreamStatus } from '../realtime/useAlertStream'

const STATUS_LABEL: Record<StreamStatus, string> = {
  live: 'Live',
  connecting: 'Connecting…',
  reconnecting: 'Reconnecting…',
}

export function StreamBadge({ status }: { status: StreamStatus }) {
  return (
    <span className={`stream stream-${status}`} title="Real-time alert connection (WebSocket)">
      <span className="stream-dot" aria-hidden="true" />
      {STATUS_LABEL[status]}
    </span>
  )
}

/** Re-renders periodically so relative times ("2 minutes ago") stay correct. */
function useTicker(ms: number) {
  const [, setTick] = useState(0)
  useEffect(() => {
    const id = window.setInterval(() => setTick((t) => t + 1), ms)
    return () => window.clearInterval(id)
  }, [ms])
}

export function LiveAlerts({ onClose }: { onClose?: () => void }) {
  const { liveAlerts, clearLiveAlerts, focusPoint, streamStatus } = useWorkspace()
  useTicker(30_000)

  return (
    <div className="feed-inner">
      <header className="feed-head">
        <h2>Live alerts</h2>
        <StreamBadge status={streamStatus} />
        <div className="feed-actions">
          {liveAlerts.length > 0 && (
            <Button size="sm" variant="ghost" onClick={clearLiveAlerts}>
              Clear
            </Button>
          )}
          {onClose && (
            <Button size="sm" variant="ghost" className="feed-close" onClick={onClose} aria-label="Close alerts">
              ✕
            </Button>
          )}
        </div>
      </header>
      {liveAlerts.length === 0 ? (
        <EmptyState title="No alerts yet">
          Alerts appear here the moment a vehicle enters or leaves a monitored geofence.
        </EmptyState>
      ) : (
        <ol className="feed-list" aria-live="polite">
          {liveAlerts.map((a) => {
            const breach = a.geofence.category === 'restricted_zone' && a.event_type === 'entry'
            return (
              <li key={a.event_id}>
                <button
                  type="button"
                  className={`alert-card alert-${a.event_type} ${breach ? 'alert-breach' : ''}`}
                  onClick={() => focusPoint(a.location.latitude, a.location.longitude)}
                  title="Show on map"
                >
                  <span className="alert-line">
                    <span className={`event-dot event-${a.event_type}`} aria-hidden="true" />
                    <strong>{a.vehicle.vehicle_number}</strong>
                    {a.event_type === 'entry' ? ' entered ' : ' left '}
                    <strong>{a.geofence.geofence_name}</strong>
                  </span>
                  <span className="alert-meta">
                    <CategoryBadge category={a.geofence.category} />
                    <span>{a.vehicle.driver_name}</span>
                  </span>
                  <span className="alert-meta muted">
                    <time dateTime={a.timestamp} title={formatDateTime(a.timestamp)}>
                      {formatRelative(a.timestamp)}
                    </time>
                    <span className="mono">{formatCoord(a.location.latitude, a.location.longitude)}</span>
                  </span>
                </button>
              </li>
            )
          })}
        </ol>
      )}
    </div>
  )
}
