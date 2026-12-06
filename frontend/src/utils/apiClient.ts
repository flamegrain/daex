/**
 * Unified API client for daeX frontend.
 * - Handles 401 session expiry globally via `daex:auth-expired` event
 * - Deduplicates concurrent in-flight GET requests
 * - Provides short-lived in-memory SWR cache for instant tab switching
 */

interface CacheEntry<T = unknown> {
  data: T
  updatedAt: number
}

const responseCache = new Map<string, CacheEntry>()
const inFlightRequests = new Map<string, Promise<unknown>>()

let lastAuthExpiredEvent = 0

function notifyAuthExpired() {
  const now = Date.now()
  if (now - lastAuthExpiredEvent > 1500) {
    lastAuthExpiredEvent = now
    window.dispatchEvent(new CustomEvent('daex-session-expired'))
  }
}

export async function apiFetch(input: RequestInfo | URL, init?: RequestInit): Promise<Response> {
  const res = await fetch(input, init)
  const urlStr = typeof input === 'string' ? input : input.toString()
  if (res.status === 401 && !urlStr.includes('/api/auth/login') && !urlStr.includes('/api/auth/me')) {
    notifyAuthExpired()
  }
  return res
}

export interface ApiJsonResult<T> {
  ok: boolean
  status: number
  data: T | null
  error?: string
}

export async function apiJson<T>(input: RequestInfo | URL, init?: RequestInit): Promise<ApiJsonResult<T>> {
  const res = await apiFetch(input, init)
  let parsed: unknown = null
  try {
    parsed = await res.json()
  } catch {
    parsed = null
  }
  const errMsg =
    parsed && typeof parsed === 'object' && 'error' in parsed && typeof (parsed as Record<string, unknown>).error === 'string'
      ? ((parsed as Record<string, unknown>).error as string)
      : undefined
  return {
    ok: res.ok,
    status: res.status,
    data: parsed as T | null,
    error: errMsg
  }
}

export async function apiPostJson<T>(
  url: string,
  body: unknown,
  init?: Omit<RequestInit, 'method' | 'body'>
): Promise<ApiJsonResult<T>> {
  return apiJson<T>(url, {
    ...init,
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers || {})
    },
    body: JSON.stringify(body)
  })
}

export function getCachedJson<T>(url: string, maxAgeMs = 30_000): T | null {
  const entry = responseCache.get(url)
  if (!entry) return null
  if (Date.now() - entry.updatedAt > maxAgeMs) return null
  return entry.data as T
}

export function setCachedJson<T>(url: string, data: T): void {
  responseCache.set(url, { data, updatedAt: Date.now() })
}

export function invalidateApiCache(prefix?: string) {
  if (!prefix) {
    responseCache.clear()
    return
  }
  for (const key of responseCache.keys()) {
    if (key.startsWith(prefix)) {
      responseCache.delete(key)
    }
  }
}

export async function fetchJsonCached<T>(
  url: string,
  options?: { ttlMs?: number; force?: boolean; signal?: AbortSignal }
): Promise<T | null> {
  const ttlMs = options?.ttlMs ?? 3_000
  const force = options?.force ?? false

  if (!force) {
    const cached = getCachedJson<T>(url, ttlMs)
    if (cached !== null) return cached
  }

  if (!options?.signal && inFlightRequests.has(url)) {
    return (await inFlightRequests.get(url)) as T | null
  }

  const reqPromise = (async () => {
    try {
      const res = await apiFetch(url, { signal: options?.signal })
      if (!res.ok) return null
      const data = (await res.json()) as T
      responseCache.set(url, { data, updatedAt: Date.now() })
      return data
    } finally {
      inFlightRequests.delete(url)
    }
  })()

  if (!options?.signal) {
    inFlightRequests.set(url, reqPromise)
  }

  return await reqPromise
}
