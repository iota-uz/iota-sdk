import { describe, expect, it, vi } from 'vitest'
import { ApiError, createApi, exactIntegers } from './api'

function fake(status: number, body: unknown) {
  return vi.fn(async (_url: string, _init?: RequestInit) => new Response(body === undefined ? '' : JSON.stringify(body), { status }))
}

describe('createApi', () => {
  it('lists with the session headers', async () => {
    const f = fake(200, { groups: [], items: [] })
    const api = createApi('/api/settings/runtime/', () => ({ 'x-csrf-token': 'tok' }), f as unknown as typeof fetch)
    await expect(api.list()).resolves.toEqual({ groups: [], items: [] })
    const [url, init] = f.mock.calls[0]!
    expect(url).toBe('/api/settings/runtime')
    expect(init?.method).toBe('GET')
    expect(init?.credentials).toBe('same-origin')
    expect((init?.headers as Record<string, string>)['x-csrf-token']).toBe('tok')
  })

  it('sends an update with the exact JSON literal, the reason and the revision', async () => {
    const f = fake(200, { key: 'a.b' })
    const api = createApi('/api/settings/runtime', undefined, f as unknown as typeof fetch)
    await api.update('a.b/c', { json: '9223372036854775807', value: 0 }, 'why', 4)
    const [url, init] = f.mock.calls[0]!
    expect(url).toBe('/api/settings/runtime/a.b%2Fc')
    expect(init?.method).toBe('PUT')
    expect(init?.body).toBe('{"value":9223372036854775807,"reason":"why","revision":4}')
    expect((init?.headers as Record<string, string>)['Content-Type']).toBe('application/json')
  })

  it('resets and pages the history', async () => {
    const f = fake(200, {})
    const api = createApi('/api/settings/runtime', undefined, f as unknown as typeof fetch)
    await api.reset('a.b', '', 2)
    expect(f.mock.calls[0]![0]).toBe('/api/settings/runtime/a.b/reset')
    expect(f.mock.calls[0]![1]?.body).toBe('{"reason":"","revision":2}')
    await api.history('a.b', 20, 20)
    expect(f.mock.calls[1]![0]).toBe('/api/settings/runtime/a.b/history?limit=20&offset=20')
  })

  it('turns a problem document into an ApiError', async () => {
    const problem = { status: 400, detail: 'bad', reason: 'validation_failed', fields: [{ field: 'value', message: 'bad' }] }
    const api = createApi('/x', undefined, fake(400, problem) as unknown as typeof fetch)
    const err = await api.get('k').catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect((err as ApiError).status).toBe(400)
    expect((err as ApiError).problem?.fields?.[0]?.message).toBe('bad')
  })

  it('reports an unreachable server as status 0', async () => {
    const api = createApi('/x', undefined, vi.fn(async () => { throw new TypeError('Failed to fetch') }) as unknown as typeof fetch)
    const err = await api.list().catch((e: unknown) => e)
    expect((err as ApiError).status).toBe(0)
  })

  it('keeps int64 values beyond 2^53 exact in list and history responses', async () => {
    const body = '{"groups":[],"items":[{"key":"a.b","type":"int64","value":9007199254740993,"default_value":5,"description":"\\"value\\":90071992547409930"}]}'
    const api = createApi('/x', undefined, vi.fn(async () => new Response(body)) as unknown as typeof fetch)
    const list = await api.list()
    expect(list.items[0]!.value).toBe('9007199254740993')
    expect(list.items[0]!.default_value).toBe(5)
    expect(list.items[0]!.description).toBe('"value":90071992547409930')
    expect(exactIntegers('{"old_value":-9223372036854775808,"new_value":12}')).toBe('{"old_value":"-9223372036854775808","new_value":12}')
  })

  it('gives a large float64 its number back and keeps int64 digits', async () => {
    const body = '{"groups":[],"items":[{"key":"a.f","type":"float64","value":10000000000000000,"default_value":2.5},{"key":"a.i","type":"int64","value":10000000000000001,"default_value":10000000000000000}]}'
    const api = createApi('/x', undefined, vi.fn(async () => new Response(body)) as unknown as typeof fetch)
    const [float, int] = (await api.list()).items
    expect(float!.value).toBe(1e16)
    expect(float!.default_value).toBe(2.5)
    expect(int!.value).toBe('10000000000000001')
    expect(int!.default_value).toBe('10000000000000000')
    const one = createApi('/x', undefined, vi.fn(async () => new Response('{"key":"a.f","type":"float64","value":10000000000000000}')) as unknown as typeof fetch)
    expect((await one.get('a.f')).value).toBe(1e16)
  })
})
