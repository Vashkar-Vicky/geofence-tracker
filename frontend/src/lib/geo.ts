import type { LatLngPair } from '../api/types'

/** Returns a closed ring (first point repeated at the end). */
export function closeRing(points: LatLngPair[]): LatLngPair[] {
  if (points.length === 0) return []
  const [first] = points
  const last = points[points.length - 1]
  return first[0] === last[0] && first[1] === last[1] ? points : [...points, first]
}

/** Drops the closing point so the ring can be edited vertex by vertex. */
export function openRing(points: LatLngPair[]): LatLngPair[] {
  if (points.length > 1) {
    const first = points[0]
    const last = points[points.length - 1]
    if (first[0] === last[0] && first[1] === last[1]) return points.slice(0, -1)
  }
  return points
}

const round = (n: number) => Math.round(n * 1e6) / 1e6

export function formatCoordinates(points: LatLngPair[]): string {
  if (points.length === 0) return ''
  return '[\n' + points.map(([lat, lng]) => `  [${round(lat)}, ${round(lng)}]`).join(',\n') + '\n]'
}

export type ParseResult = { ok: true; points: LatLngPair[] } | { ok: false; error: string }

/**
 * Parses coordinates typed by the user, either as a JSON array of
 * [lat, lng] pairs or as one "lat, lng" pair per line.
 */
export function parseCoordinates(text: string): ParseResult {
  const trimmed = text.trim()
  if (!trimmed) return { ok: true, points: [] }

  let raw: unknown
  if (trimmed.startsWith('[')) {
    try {
      raw = JSON.parse(trimmed)
    } catch {
      return { ok: false, error: 'Not valid JSON. Use [[lat, lng], …] or one "lat, lng" per line.' }
    }
  } else {
    raw = trimmed
      .split(/\n+/)
      .map((line) => line.trim())
      .filter(Boolean)
      .map((line) => line.split(/[,\s]+/).filter(Boolean).map(Number))
  }

  if (!Array.isArray(raw)) return { ok: false, error: 'Coordinates must be a list of [lat, lng] pairs.' }
  const points: LatLngPair[] = []
  for (const [i, p] of raw.entries()) {
    if (!Array.isArray(p) || p.length !== 2 || !p.every((n) => typeof n === 'number' && Number.isFinite(n))) {
      return { ok: false, error: `Point ${i + 1} is not a [lat, lng] pair of numbers.` }
    }
    const [lat, lng] = p as [number, number]
    if (lat < -90 || lat > 90) return { ok: false, error: `Point ${i + 1}: latitude must be between -90 and 90.` }
    if (lng < -180 || lng > 180) return { ok: false, error: `Point ${i + 1}: longitude must be between -180 and 180.` }
    points.push([lat, lng])
  }
  return { ok: true, points }
}

/** Number of distinct vertices in an open or closed ring. */
export function uniqueVertexCount(points: LatLngPair[]): number {
  return new Set(openRing(points).map(([a, b]) => `${a},${b}`)).size
}
