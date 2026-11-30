import { describe, expect, it, vi } from 'vitest'
import { APIError, createMCPClient } from './api'
import { fakeEvents, fakeServer } from './test/harness'

describe('createMCPClient', () => {
  it('sends the contract paths and bodies', async () => {
    const server = fakeServer({
      'POST /plans/p1/approve': { status: 'applied', operation_id: 'op1' },
      'PATCH /connections/c%2F1': {},
      'GET /problems?resolved=false': { problems: [] },
    })
    const client = createMCPClient({ fetch: server.fetch })
    await client.approvePlan('p1', { plan_hash: 'h', excluded_indices: [2] })
    await client.setClientMode('c/1', 'draft')
    await client.problems()
    expect(server.calls).toEqual([
      { method: 'POST', url: '/mcp-ui/api/plans/p1/approve', body: { plan_hash: 'h', excluded_indices: [2] } },
      { method: 'PATCH', url: '/mcp-ui/api/connections/c%2F1', body: { autonomy_mode: 'draft' } },
      { method: 'GET', url: '/mcp-ui/api/problems?resolved=false', body: undefined },
    ])
  })

  it('throws the server error text with the status', async () => {
    const client = createMCPClient({ basePath: '/x/', fetch: async () => new Response(JSON.stringify({ error: 'hash mismatch' }), { status: 409 }) })
    await expect(client.plan('p')).rejects.toEqual(new APIError(409, 'hash mismatch'))
  })

  it('dispatches named SSE events and reports the stream state', () => {
    const events = fakeEvents()
    const client = createMCPClient({ eventSource: events.factory })
    const onEvent = vi.fn()
    const onStatus = vi.fn()
    client.subscribe(onEvent, onStatus)
    events.emit('operation_undone', { operation_id: 'o1' })
    events.emit('unknown', {})
    expect(onEvent).toHaveBeenCalledWith({ type: 'operation_undone', data: { operation_id: 'o1' } })
    expect(onEvent).toHaveBeenCalledTimes(1)
    expect(onStatus).toHaveBeenCalledWith(true)
  })
})
