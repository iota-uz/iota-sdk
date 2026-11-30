import { describe, expect, it } from 'vitest'
import type { PlanChange } from './api'
import { createTranslator } from './i18n'
import { routeFromPath } from './MCPApp'
import { agentRef, connectSnippets, countdown, formatValue, groupPlan, safeHref } from './model'

const create = (index: number, fields: Record<string, unknown>, entity = 'invoice'): PlanChange => ({
  index, op: 'create', entity, entity_label: 'Invoices', diff: Object.entries(fields).map(([field, after]) => ({ field, after })),
})

describe('safeHref', () => {
  it.each([
    ['/finance/invoices/1', '/finance/invoices/1'],
    ['https://erp.example.com/x', 'https://erp.example.com/x'],
    ['javascript:alert(1)', undefined],
    ['data:text/html,x', undefined],
    ['//evil.example.com', undefined],
    ['', undefined],
  ])('%s → %s', (input, out) => expect(safeHref(input)).toBe(out))
})

describe('groupPlan', () => {
  it('groups three creates of one entity and hoists the fields they share', () => {
    const changes = [
      create(0, { currency: 'UZS', amount: 10, status: 'draft' }),
      { index: 1, op: 'update', entity: 'client', diff: [{ field: 'name', before: 'A', after: 'B' }] },
      create(2, { currency: 'UZS', amount: 20, status: 'draft' }),
      create(3, { currency: 'UZS', amount: 30, status: 'draft' }),
    ] satisfies PlanChange[]
    const sections = groupPlan(changes)
    expect(sections.map((s) => s.kind)).toEqual(['table', 'single'])
    const table = sections[0]!
    if (table.kind !== 'table') throw new Error('expected a table')
    expect(table.shared.map((f) => f.field)).toEqual(['currency', 'status'])
    expect(table.columns.map((c) => c.field)).toEqual(['amount'])
    expect(table.rows.map((r) => r.index)).toEqual([0, 2, 3])
  })

  it('keeps fewer than three creates as single changes', () => {
    expect(groupPlan([create(0, { a: 1 }), create(1, { a: 1 })]).map((s) => s.kind)).toEqual(['single', 'single'])
  })
})

describe('formatting', () => {
  it('formats values and countdowns', () => {
    expect(formatValue(null)).toBe('—')
    expect(formatValue({ a: 1 })).toBe('{"a":1}')
    expect(formatValue({ state: 'value', value: 'UZS' })).toBe('UZS')
    expect(formatValue({ state: 'value', value: null })).toBe('—')
    expect(formatValue({ state: 'absent' })).toBe('—')
    expect(formatValue({ state: 'redacted' })).toBe('••••••')
    expect(countdown(new Date(1000 + 65_000).toISOString(), 1000)).toBe('1:05')
    expect(countdown(new Date(0).toISOString(), 1000)).toBeUndefined()
  })

  it('builds the canonical agent reference', () => {
    expect(agentRef('invoice', '42')).toBe('app://invoice/42')
  })
})

describe('connectSnippets', () => {
  it('adds the bearer token to every client when given', () => {
    const s = connectSnippets('https://erp.example.com/mcp', 'iota', 'iota_abc')
    expect(s.map((x) => x.id)).toEqual(['claude', 'cursor', 'codex', 't3'])
    expect(s[0]!.text).toContain('claude mcp add --transport http iota https://erp.example.com/mcp')
    expect(s[0]!.text).toContain('Authorization: Bearer iota_abc')
    expect(JSON.parse(s[1]!.text).mcpServers.iota.headers.Authorization).toBe('Bearer iota_abc')
    expect(s[2]!.text).toContain('--bearer-token-env-var IOTA_MCP_TOKEN')
  })

  it('leaves the token out for OAuth', () => {
    expect(connectSnippets('https://x/mcp', 'iota').every((x) => !x.text.includes('Bearer'))).toBe(true)
  })
})

describe('routeFromPath', () => {
  it.each([
    ['/mcp/plans/p%201', { view: 'plan', planId: 'p 1' }],
    ['/mcp/approvals', { view: 'approvals' }],
    ['/mcp/problems', { view: 'problems' }],
    ['/mcp', { view: 'connections' }],
  ])('%s', (path, route) => expect(routeFromPath(path)).toEqual(route))
})

describe('translator', () => {
  it('uses Russian plural forms and host overrides', () => {
    const ru = createTranslator({ lang: 'ru-RU' })
    expect(ru('approvals.changes', { n: 1 })).toBe('1 изменение')
    expect(ru('approvals.changes', { n: 3 })).toBe('3 изменения')
    expect(ru('approvals.changes', { n: 5 })).toBe('5 изменений')
    const host = createTranslator({ lang: 'en', t: (k) => (k === 'plan.reject' ? 'Decline' : undefined) })
    expect(host('plan.reject')).toBe('Decline')
    expect(host('plan.approve')).toBe('Approve & apply')
  })
})
