import { fireEvent, render, screen, waitFor } from '@solidjs/testing-library'
import { afterEach, describe, expect, it } from 'vitest'
import { cleanup } from '@solidjs/testing-library'
import type { Plan } from './api'
import { Activity } from './Activity'
import { Approvals } from './Approvals'
import { Connections } from './Connections'
import { CopyAgentRef } from './CopyAgentRef'
import { PlanReview } from './PlanReview'
import { Policies } from './Policies'
import { Problems } from './Problems'
import { fakeEvents, fakeServer, withProvider } from './test/harness'

afterEach(cleanup)

const plan = (over: Partial<Plan> = {}): Plan => ({
  id: 'p1',
  status: 'pending_approval',
  title: 'Import March invoices',
  client_name: 'Claude Code',
  created_at: new Date().toISOString(),
  expires_at: new Date(Date.now() + 10 * 60_000).toISOString(),
  plan_hash: 'hash-1',
  policy_reasons: ['More than 10 records'],
  policy_triggers: ['max_records'],
  items: [0, 1, 2].map((i) => ({
    index: i, op: 'create', entity: 'invoice', entity_label: 'Invoices',
    diff: [{ field: 'currency', label: 'Currency', after: 'UZS' }, { field: 'amount', label: 'Amount', after: (i + 1) * 100 }],
  })).concat([{ index: 3, op: 'update', entity: 'client', entity_label: 'Client', url: 'javascript:alert(1)', diff: [{ field: 'name', label: 'Name', before: 'Acme', after: 'Acme LLC' }] } as never]),
  ...over,
})

describe('PlanReview', () => {
  it('groups creates, hoists shared fields, and approves only the included rows', async () => {
    const server = fakeServer({
      'GET /plans/p1': { plan: plan() },
      'POST /plans/p1/approve': { status: 'applied', operation_id: 'op9', receipt: { operation_id: 'op9', applied: 3, links: [{ label: 'Invoices', href: '/finance/invoices' }] } },
      'POST /operations/op9/undo': { status: 'undone', undo_operation_id: 'op10' },
    })
    render(withProvider(server, () => <PlanReview planId="p1" />))
    expect(await screen.findByText('Import March invoices')).toBeTruthy()
    expect(screen.getByText('Same for all rows')).toBeTruthy()
    expect(screen.getByText('More than 10 records')).toBeTruthy()
    // The unsafe link renders as text, never as a javascript: href.
    expect(document.querySelector('a[href^="javascript"]')).toBeNull()

    fireEvent.click(screen.getByLabelText('Include change 2'))
    fireEvent.click(screen.getByLabelText(/Remember/))
    fireEvent.click(screen.getByRole('button', { name: 'Approve & apply 3 changes' }))

    await screen.findByText(/3 changes written/)
    const approve = server.calls.find((c) => c.url.endsWith('/approve'))
    expect(approve?.body).toEqual({ plan_hash: 'hash-1', excluded_indices: [1], remember_grant: { ttl_hours: 24, max_batch: 3 } })
    expect(screen.getByRole('link', { name: /Invoices/ }).getAttribute('href')).toBe('/finance/invoices')

    fireEvent.click(screen.getByRole('button', { name: /Undo/ }))
    await screen.findByText('Undone. The records are back as they were.')
    expect(server.calls.some((c) => c.method === 'POST' && c.url.endsWith('/operations/op9/undo'))).toBe(true)
  })

  it('reloads the plan when its hash went stale', async () => {
    let reads = 0
    const server = fakeServer({
      'GET /plans/p1': () => ({ plan: plan({ plan_hash: `hash-${++reads}` }) }),
      'POST /plans/p1/approve': () => new Response(JSON.stringify({ error: 'plan changed' }), { status: 409 }),
    })
    render(withProvider(server, () => <PlanReview planId="p1" />))
    fireEvent.click(await screen.findByRole('button', { name: 'Approve & apply 4 changes' }))
    await screen.findByText(/The plan changed while you were reviewing it/)
    await waitFor(() => expect(reads).toBe(2))
  })

  it('rejects with a note', async () => {
    const server = fakeServer({ 'GET /plans/p1': { plan: plan() }, 'POST /plans/p1/reject': { status: 'rejected' } })
    render(withProvider(server, () => <PlanReview planId="p1" />))
    fireEvent.click(await screen.findByRole('button', { name: 'Reject' }))
    fireEvent.input(screen.getByLabelText('Note for the agent (optional)'), { target: { value: 'Wrong month' } })
    fireEvent.submit(screen.getByLabelText('Note for the agent (optional)').closest('form')!)
    await screen.findByText('Plan rejected.')
    expect(server.calls.find((c) => c.url.endsWith('/reject'))?.body).toEqual({ note: 'Wrong month' })
  })
})

describe('Approvals', () => {
  it('lists pending plans and merges live updates', async () => {
    const events = fakeEvents()
    const server = fakeServer({ 'GET /plans?status=pending_approval': { plans: [plan()] } })
    render(withProvider(server, () => <Approvals />, events))
    expect(await screen.findByText('Import March invoices')).toBeTruthy()
    expect(screen.getByText('⚑ max_records')).toBeTruthy()
    events.emit('plan_updated', { plan: plan({ id: 'p2', title: 'Pay salaries' }) })
    expect(await screen.findByText('Pay salaries')).toBeTruthy()
    events.emit('plan_updated', { plan: plan({ status: 'applied' }) })
    await waitFor(() => expect(screen.queryByText('Import March invoices')).toBeNull())
  })
})

describe('Connections', () => {
  const connections = {
    resource_url: 'https://erp.example.com/mcp',
    oauth_dcr_enabled: true,
    clients: [{ client_id: 'c1', name: 'Claude Code', scopes: ['erp:read'], autonomy_mode: 'auto_guarded', last_used_at: null }],
    tokens: [],
    available_scopes: ['erp:read', { name: 'erp:write', description: 'Prepare changes' }],
  }

  it('mints a token and shows it once', async () => {
    const server = fakeServer({
      'GET /connections': connections,
      'POST /tokens': { token: 'iota_secret123', record: { id: 't1', name: 'CI', scopes: ['erp:read'], autonomy_mode: 'draft', created_at: new Date().toISOString(), expires_at: null } },
    })
    render(withProvider(server, () => <Connections />))
    expect(await screen.findByText('https://erp.example.com/mcp')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: /New token/ }))
    fireEvent.input(screen.getByLabelText('Name'), { target: { value: 'CI' } })
    fireEvent.click(screen.getByRole('checkbox', { name: 'erp:read' }))
    fireEvent.click(screen.getByRole('button', { name: 'Create token' }))
    expect((await screen.findByTestId('minted-token')).textContent).toBe('iota_secret123')
    expect(server.calls.find((c) => c.url.endsWith('/tokens'))?.body).toEqual({ name: 'CI', scopes: ['erp:read'], autonomy_mode: 'auto_guarded', expires_in_days: 90 })
  })

  it('changes a client autonomy mode', async () => {
    const server = fakeServer({ 'GET /connections': connections, 'PATCH /connections/c1': {} })
    render(withProvider(server, () => <Connections />))
    const select = await screen.findByLabelText('Autonomy: Claude Code')
    fireEvent.change(select, { target: { value: 'approve' } })
    await screen.findByText('Claude Code now runs as Approve all.')
    expect(server.calls.find((c) => c.method === 'PATCH')?.body).toEqual({ autonomy_mode: 'approve' })
  })
})

describe('Activity', () => {
  it('prepends live operations and undoes one', async () => {
    const events = fakeEvents()
    const op = { id: 'o1', summary: 'Created 3 invoices', summary_i18n: { ru: 'Создано 3 счёта' }, status: 'applied', by_agent: true, client_name: 'Codex', created_at: new Date().toISOString() }
    const server = fakeServer({
      'GET /activity?limit=50': { operations: [op], sessions: [{ id: 's1', client_name: 'Codex', live_calls: 1, created_at: new Date().toISOString() }] },
      'POST /operations/o2/undo': { status: 'undone', undo_operation_id: 'o3' },
    })
    render(withProvider(server, () => <Activity />, events, 'ru'))
    expect(await screen.findByText('Создано 3 счёта')).toBeTruthy()
    expect(screen.getByText('Выполняет вызов')).toBeTruthy()
    events.emit('operation_applied', { operation: { ...op, id: 'o2', summary: 'Paid salary', summary_i18n: undefined } })
    expect(await screen.findByText('Paid salary')).toBeTruthy()
    fireEvent.click(screen.getAllByRole('button', { name: /Отменить/ })[0]!)
    fireEvent.click(await screen.findByRole('button', { name: 'Отменить', hidden: true }))
    await waitFor(() => expect(server.calls.some((c) => c.url.endsWith('/operations/o2/undo'))).toBe(true))
  })
})

describe('Problems', () => {
  it('shows origin, timing and resolves', async () => {
    const server = fakeServer({
      'GET /problems?resolved=false': { problems: [{ id: 'x1', origin: 'agent', summary: 'Lookup times out', method: 'lookup', error_code: 'TIMEOUT', occurrences: 4, max_ms: 3200, total_ms: 3200, details: { query: 'invoices' }, recent_calls: [{ at: new Date().toISOString(), tool: 'lookup', ok: false, duration_ms: 3200, code: 'TIMEOUT' }] }] },
      'POST /problems/x1/resolve': {},
    })
    render(withProvider(server, () => <Problems />))
    expect(await screen.findByText('Lookup times out')).toBeTruthy()
    expect(screen.getByText('Agent report')).toBeTruthy()
    expect(screen.getByText('max 3.20 s · avg 800 ms')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: /Show details/ }))
    expect(screen.getByText('Last calls of the session')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: /Mark resolved/ }))
    await waitFor(() => expect(screen.queryByText('Lookup times out')).toBeNull())
  })
})

describe('CopyAgentRef', () => {
  it('copies a stale-free prompt', async () => {
    let copied = ''
    Object.assign(navigator, { clipboard: { writeText: async (t: string) => { copied = t } } })
    render(() => <CopyAgentRef entity="invoice" id="42" mode="prompt" lang="en" />)
    fireEvent.click(screen.getByRole('button'))
    await waitFor(() => expect(copied).toBe('Read app://invoice/42 through the IOTA MCP server (fresh, not from memory) before acting on it.'))
  })
})

describe('load failures', () => {
  const fail = (status: number) => () => new Response(JSON.stringify({ error: 'boom' }), { status })

  it.each([
    ['PlanReview', () => <PlanReview planId="p1" />, { 'GET /plans/p1': fail(404) }, 'This plan does not exist or is no longer yours to decide.'],
    ['Approvals', () => <Approvals />, { 'GET /plans?status=pending_approval': fail(500) }, 'boom'],
    ['Policies', () => <Policies />, { 'GET /policies': fail(500) }, 'boom'],
    ['Activity', () => <Activity />, { 'GET /activity?limit=50': fail(500) }, 'boom'],
  ])('%s shows the failure with Retry', async (_name, view, routes, detail) => {
    const server = fakeServer(routes)
    render(withProvider(server, view))
    expect(await screen.findByText(detail)).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Retry' })).toBeTruthy()
  })
})

describe('Policies', () => {
  it('saves the auto_guarded thresholds in minor units', async () => {
    const server = fakeServer({
      'GET /policies': { rules: [{ id: 'r1', description: 'Big invoices', expression: 'amount_minor > 100', mode: 'approve' }], grants: [{ id: 'g1', entity: 'invoice', op: 'create', max_batch: 5, created_at: new Date().toISOString() }], defaults: { mode: 'auto' } },
      'POST /policies': {},
      'DELETE /grants/g1': {},
    })
    render(withProvider(server, () => <Policies />))
    expect(await screen.findByText('Big invoices')).toBeTruthy()
    fireEvent.click(screen.getByRole('radio', { name: /Auto-guarded/ }))
    const usd = screen.getAllByLabelText('Ask when a plan moves more than')[1]!
    fireEvent.input(usd, { target: { value: '250' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    await screen.findByText('Policy saved.')
    expect(server.calls.find((c) => c.method === 'POST')?.body).toEqual({
      defaults: { mode: 'auto_guarded', max_batch_size: 100, max_amount_minor_by_currency: { UZS: 1_000_000_000, USD: 25_000 }, approval_ops: ['delete'] },
    })
    fireEvent.click(screen.getAllByRole('button', { name: 'Revoke' })[0]!)
    await waitFor(() => expect(document.querySelector('dialog[open] [data-test-id="dialog-confirm-btn"]')).toBeTruthy())
    fireEvent.click(document.querySelector('dialog[open] [data-test-id="dialog-confirm-btn"]')!)
    await waitFor(() => expect(server.calls.some((c) => c.method === 'DELETE' && c.url.endsWith('/grants/g1'))).toBe(true))
  })
})
