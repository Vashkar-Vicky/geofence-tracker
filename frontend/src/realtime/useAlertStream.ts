import { useEffect, useRef, useState } from 'react'
import { alertsSocketUrl } from '../api/client'
import type { AlertMessage } from '../api/types'

export type StreamStatus = 'connecting' | 'live' | 'reconnecting'

const MIN_BACKOFF_MS = 1_000
const MAX_BACKOFF_MS = 30_000

function isAlertMessage(v: unknown): v is AlertMessage {
  const m = v as AlertMessage
  return !!m && typeof m.event_id === 'string' && !!m.vehicle && !!m.geofence && !!m.location
}

/**
 * Subscribes to /ws/alerts and calls onAlert for every alert. Reconnects with
 * exponential backoff + jitter; onReconnect lets the caller backfill alerts
 * that may have been missed while disconnected.
 */
export function useAlertStream(onAlert: (alert: AlertMessage) => void, onReconnect?: () => void): StreamStatus {
  const [status, setStatus] = useState<StreamStatus>('connecting')

  // Keep the latest callbacks without reconnecting when they change.
  const onAlertRef = useRef(onAlert)
  const onReconnectRef = useRef(onReconnect)
  useEffect(() => {
    onAlertRef.current = onAlert
    onReconnectRef.current = onReconnect
  })

  useEffect(() => {
    let socket: WebSocket | null = null
    let retryTimer: number | undefined
    let attempt = 0
    let hadConnection = false
    let disposed = false

    const connect = () => {
      setStatus(hadConnection || attempt > 0 ? 'reconnecting' : 'connecting')
      socket = new WebSocket(alertsSocketUrl())

      socket.onopen = () => {
        if (hadConnection) onReconnectRef.current?.()
        hadConnection = true
        attempt = 0
        setStatus('live')
      }

      socket.onmessage = (event) => {
        try {
          const data: unknown = JSON.parse(event.data as string)
          if (isAlertMessage(data)) onAlertRef.current(data)
        } catch {
          // Ignore malformed frames rather than crashing the feed.
        }
      }

      socket.onclose = () => {
        if (disposed) return
        setStatus('reconnecting')
        const backoff = Math.min(MAX_BACKOFF_MS, MIN_BACKOFF_MS * 2 ** attempt)
        attempt += 1
        retryTimer = window.setTimeout(connect, backoff / 2 + Math.random() * (backoff / 2))
      }

      // onclose always follows onerror, so retrying is handled there.
      socket.onerror = () => socket?.close()
    }

    connect()
    return () => {
      disposed = true
      window.clearTimeout(retryTimer)
      socket?.close()
    }
  }, [])

  return status
}
