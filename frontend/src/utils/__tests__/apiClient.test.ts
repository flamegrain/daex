import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { apiFetch, apiJson, apiPostJson, fetchJsonCached, getCachedJson, invalidateApiCache } from '../apiClient'

describe('apiClient', () => {
  const dispatchEventMock = vi.fn()
  const fetchMock = vi.fn()

  beforeEach(() => {
    invalidateApiCache()
    dispatchEventMock.mockReset()
    fetchMock.mockReset()
    vi.stubGlobal('fetch', fetchMock)
    vi.stubGlobal('window', { dispatchEvent: dispatchEventMock })
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-12-05T12:00:00Z'))
  })

  afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  it('dispatches daex-session-expired on 401 for protected endpoints, but skips /api/auth/*', async () => {
    fetchMock.mockResolvedValue(new Response(null, { status: 401 }))

    await apiFetch('/api/auth/login')
    await apiFetch('/api/auth/me')
    expect(dispatchEventMock).not.toHaveBeenCalled()

    await apiFetch('/api/dashboard')
    expect(dispatchEventMock).toHaveBeenCalledTimes(1)
    const ev = dispatchEventMock.mock.calls[0][0] as CustomEvent
    expect(ev.type).toBe('daex-session-expired')

    // Throttled within 1500ms window
    await apiFetch('/api/configs')
    expect(dispatchEventMock).toHaveBeenCalledTimes(1)

    // Fires again after cooldown elapses
    vi.advanceTimersByTime(1600)
    await apiFetch('/api/configs')
    expect(dispatchEventMock).toHaveBeenCalledTimes(2)
  })

  it('caches GET JSON responses within ttlMs and respects invalidateApiCache', async () => {
    let counter = 0
    fetchMock.mockImplementation(async () => {
      counter++
      return new Response(JSON.stringify({ ok: true, seq: counter }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      })
    })

    const first = await fetchJsonCached<{ ok: boolean; seq: number }>('/api/dashboard', { ttlMs: 5000 })
    const second = await fetchJsonCached<{ ok: boolean; seq: number }>('/api/dashboard', { ttlMs: 5000 })
    expect(first).toEqual({ ok: true, seq: 1 })
    expect(second).toEqual({ ok: true, seq: 1 })
    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(getCachedJson('/api/dashboard', 5000)).toEqual({ ok: true, seq: 1 })

    // After TTL expires, fetches fresh data
    vi.advanceTimersByTime(6000)
    expect(getCachedJson('/api/dashboard', 5000)).toBeNull()
    const third = await fetchJsonCached<{ ok: boolean; seq: number }>('/api/dashboard', { ttlMs: 5000 })
    expect(third).toEqual({ ok: true, seq: 2 })

    // Prefix invalidation removes matching entries only
    await fetchJsonCached('/api/configs', { ttlMs: 5000 })
    invalidateApiCache('/api/dash')
    expect(getCachedJson('/api/dashboard', 5000)).toBeNull()
    expect(getCachedJson('/api/configs', 5000)).not.toBeNull()
  })

  it('deduplicates concurrent in-flight requests to the same URL', async () => {
    let resolveFetch!: (r: Response) => void
    fetchMock.mockReturnValue(
      new Promise<Response>((resolve) => {
        resolveFetch = resolve
      })
    )

    const p1 = fetchJsonCached<{ val: string }>('/api/nodes/overview')
    const p2 = fetchJsonCached<{ val: string }>('/api/nodes/overview')
    expect(fetchMock).toHaveBeenCalledTimes(1)

    resolveFetch(new Response(JSON.stringify({ val: 'shared' }), { status: 200 }))
    const [r1, r2] = await Promise.all([p1, p2])
    expect(r1).toEqual({ val: 'shared' })
    expect(r2).toEqual({ val: 'shared' })
  })

  it('returns null without caching when response is not ok', async () => {
    fetchMock.mockResolvedValue(new Response('server error', { status: 500 }))
    const res = await fetchJsonCached('/api/broken')
    expect(res).toBeNull()
    expect(getCachedJson('/api/broken', 30000)).toBeNull()
  })

  it('apiJson and apiPostJson parse typed JSON and surface backend error messages', async () => {
    fetchMock.mockResolvedValueOnce(
      new Response(JSON.stringify({ ok: true, mode: 'global' }), { status: 200 })
    )
    const okRes = await apiPostJson<{ ok: boolean; mode: string }>('/api/routing/mode', { mode: 'global' })
    expect(okRes.ok).toBe(true)
    expect(okRes.data?.mode).toBe('global')
    expect(okRes.error).toBeUndefined()

    fetchMock.mockResolvedValueOnce(
      new Response(JSON.stringify({ error: 'csrf blocked' }), { status: 403 })
    )
    const errRes = await apiJson('/api/routing/mode', { method: 'POST' })
    expect(errRes.ok).toBe(false)
    expect(errRes.status).toBe(403)
    expect(errRes.error).toBe('csrf blocked')
  })
})
