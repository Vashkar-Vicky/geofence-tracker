// Thin fetch wrapper: base URL, optional API key, JSON in/out, readable errors.

const API_URL = (import.meta.env.VITE_API_URL as string | undefined)?.replace(/\/+$/, '') || 'http://localhost:8080'
const API_KEY = (import.meta.env.VITE_API_KEY as string | undefined) || ''

export class ApiError extends Error {
  readonly status: number
  readonly field?: string

  constructor(message: string, status: number, field?: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.field = field
  }
}

type Query = Record<string, string | number | undefined | null>

function buildUrl(path: string, query?: Query): string {
  const url = new URL(API_URL + path)
  for (const [key, value] of Object.entries(query ?? {})) {
    if (value !== undefined && value !== null && value !== '') url.searchParams.set(key, String(value))
  }
  return url.toString()
}

export async function request<T>(method: string, path: string, opts: { body?: unknown; query?: Query } = {}): Promise<T> {
  const headers: Record<string, string> = { Accept: 'application/json' }
  if (opts.body !== undefined) headers['Content-Type'] = 'application/json'
  if (API_KEY) headers['X-API-Key'] = API_KEY

  let response: Response
  try {
    response = await fetch(buildUrl(path, opts.query), {
      method,
      headers,
      body: opts.body === undefined ? undefined : JSON.stringify(opts.body),
    })
  } catch {
    throw new ApiError(`Cannot reach the server at ${API_URL}. Is the backend running?`, 0)
  }

  let data: unknown = null
  const text = await response.text()
  if (text) {
    try {
      data = JSON.parse(text)
    } catch {
      throw new ApiError(`Unexpected response from server (HTTP ${response.status})`, response.status)
    }
  }

  if (!response.ok) {
    const body = (data ?? {}) as { error?: string; field?: string }
    const fallback =
      response.status === 429
        ? 'Too many requests. Please wait a moment.'
        : response.status === 401
          ? 'Not authorised: check the API key.'
          : `Request failed (HTTP ${response.status})`
    throw new ApiError(body.error || fallback, response.status, body.field)
  }
  return data as T
}

/** WebSocket URL for live alerts, derived from the API base URL. */
export function alertsSocketUrl(): string {
  const url = new URL(API_URL + '/ws/alerts')
  url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:'
  if (API_KEY) url.searchParams.set('api_key', API_KEY)
  return url.toString()
}

export const apiBaseUrl = API_URL
