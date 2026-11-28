import type { Category } from '../api/types'

export const CATEGORY_LABEL: Record<Category, string> = {
  delivery_zone: 'Delivery zone',
  restricted_zone: 'Restricted zone',
  toll_zone: 'Toll zone',
  customer_area: 'Customer area',
}

/** Map colours per category, also used for badges via CSS classes. */
export const CATEGORY_COLOR: Record<Category, string> = {
  delivery_zone: '#2563eb',
  restricted_zone: '#dc2626',
  toll_zone: '#d97706',
  customer_area: '#059669',
}

const dateTime = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'medium' })

export function formatDateTime(iso: string): string {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? iso : dateTime.format(d)
}

const relative = new Intl.RelativeTimeFormat(undefined, { numeric: 'auto' })

export function formatRelative(iso: string, now = Date.now()): string {
  const diffSec = Math.round((new Date(iso).getTime() - now) / 1000)
  const abs = Math.abs(diffSec)
  if (abs < 45) return relative.format(diffSec, 'second')
  if (abs < 45 * 60) return relative.format(Math.round(diffSec / 60), 'minute')
  if (abs < 22 * 3600) return relative.format(Math.round(diffSec / 3600), 'hour')
  if (abs < 30 * 86400) return relative.format(Math.round(diffSec / 86400), 'day')
  return formatDateTime(iso)
}

export function formatCoord(lat: number, lng: number): string {
  return `${lat.toFixed(5)}, ${lng.toFixed(5)}`
}

/** Value for <input type="datetime-local"> in the user's local time zone. */
export function toLocalInputValue(date: Date): string {
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(
    date.getMinutes(),
  )}:${pad(date.getSeconds())}`
}

/** Converts a datetime-local value (local time) to an ISO 8601 UTC string. */
export function localInputToIso(value: string): string | undefined {
  if (!value) return undefined
  const d = new Date(value)
  return Number.isNaN(d.getTime()) ? undefined : d.toISOString().replace(/\.\d{3}Z$/, 'Z')
}
