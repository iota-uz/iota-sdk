import { afterAll, beforeAll, describe, expect, it } from 'vitest'
import type { EditorCatalog } from '@iota-uz/sdk/automation-editor'
import {
  absoluteTime, counted, editorLocale, errorText, graphPath, graphStatus, graphStatusText, highlight, inputFields, inputValue, intlTag, manualTriggers,
  readFilters, readRunsView, runDataOf, runStatusKey, runSummaryOf, translator, writeFilters, writeRunsView,
  type Translator,
} from './model'

const messages: Record<string, string> = {
  'Automations.Graphs.Status.Enabled': 'On v{version}',
  'Automations.Graphs.Status.Disabled': 'Off',
  'Automations.Graphs.Status.Pending': 'New version v{version}',
  'Automations.Graphs.Status.PendingEnabled': 'On v{enabled} · new version v{version}',
  'Automations.Graphs.Delete.Runs.Singular': '{count} запуск',
  'Automations.Graphs.Delete.Runs.Paucal': '{count} запуска',
  'Automations.Graphs.Delete.Runs.Multiple': '{count} запусков',
  'Automations.Graphs.Delete.Runs.Plural': '{count} запуска',
  'Automations.Graphs.Errors.Forbidden': 'No right',
  'Automations.Graphs.Errors.Generic': 'Could not {action}.',
}
const t = translator((k) => messages[k] ?? k)

describe('graph status', () => {
  it('names the status in words with the version (AL1)', () => {
    expect(graphStatusText(t, graphStatus({ enabled: true, enabled_version: 3, latest_version: 3, pending_version: false }))).toBe('On v3')
    expect(graphStatusText(t, graphStatus({ enabled: false, enabled_version: null, latest_version: 2, pending_version: false }))).toBe('Off')
    expect(graphStatusText(t, graphStatus({ enabled: true, enabled_version: 1, latest_version: 2, pending_version: true }))).toBe('On v1 · new version v2')
    expect(graphStatusText(t, graphStatus({ enabled: false, enabled_version: null, latest_version: 2, pending_version: true }))).toBe('New version v2')
  })
})

describe('counted', () => {
  it('takes the plural form of the language', () => {
    expect(counted(t, 'Delete.Runs', 1, 'ru')).toBe('1 запуск')
    expect(counted(t, 'Delete.Runs', 3, 'ru')).toBe('3 запуска')
    expect(counted(t, 'Delete.Runs', 5, 'ru')).toBe('5 запусков')
  })
})

describe('filters in the URL (D1, D2)', () => {
  it('reads and writes query and status, keeping other parameters', () => {
    expect(readFilters('?q=%20digest%20&status=attention')).toEqual({ query: 'digest', status: 'attention' })
    expect(readFilters('?status=bogus')).toEqual({ query: '', status: '' })
    expect(writeFilters('https://erp.test/automations?x=1&status=enabled', { query: 'a b', status: '' })).toBe('/automations?x=1&q=a+b')
  })
})

describe('errors (C1, C2)', () => {
  it('turns codes into phrases and never shows a raw code', () => {
    expect(errorText(t, { code: 'forbidden' }, 'save')).toBe('No right')
    expect(errorText(t, { details: { code: 'forbidden' } }, 'save')).toBe('No right')
    expect(errorText(t, { code: 'VALIDATION_FAILED_UNKNOWN' }, 'save')).toBe('Could not save.')
  })
})

describe('highlight', () => {
  it('keeps the text and marks keywords, strings, comments and numbers', () => {
    const src = 'const x = "a\\"b" // hi\nreturn 42 /* c */'
    const tokens = highlight(src)
    expect(tokens.map((x) => x.text).join('')).toBe(src)
    expect(tokens.filter((x) => x.kind === 'keyword').map((x) => x.text)).toEqual(['const', 'return'])
    expect(tokens.find((x) => x.kind === 'string')?.text).toBe('"a\\"b"')
    expect(tokens.filter((x) => x.kind === 'comment').map((x) => x.text)).toEqual(['// hi', '/* c */'])
    expect(tokens.find((x) => x.kind === 'number')?.text).toBe('42')
  })
  it('never treats markup as anything but text', () => {
    const src = '<img src=x onerror=alert(1)>'
    expect(highlight(src).map((x) => x.text).join('')).toBe(src)
  })
})

describe('manual start input (AL9)', () => {
  const schema = { type: 'object', required: ['amount'], properties: { amount: { type: 'integer', title: 'Amount' }, note: { type: 'string' }, urgent: { type: 'boolean' }, kind: { enum: ['a', 'b'] }, meta: { type: 'object' } } }
  it('builds fields from the schema', () => {
    expect(inputFields(schema).map((f) => [f.name, f.kind, f.required])).toEqual([
      ['amount', 'integer', true], ['note', 'text', false], ['urgent', 'boolean', false], ['kind', 'enum', false], ['meta', 'json', false],
    ])
  })
  it('reads values by type and reports the fields it cannot read', () => {
    const fields = inputFields(schema)
    expect(inputValue(fields, { amount: '12', note: ' hi ', urgent: true, meta: '{"a":1}' })).toEqual({ input: { amount: 12, note: 'hi', urgent: true, meta: { a: 1 } }, errors: {} })
    expect(inputValue(fields, { amount: '1.5', meta: '{' }).errors).toEqual({ amount: 'number', meta: 'json' })
    expect(inputValue(fields, {}).errors).toEqual({ amount: 'required' })
  })
  it('sends an enum value with its type', () => {
    const fields = inputFields({ type: 'object', properties: { level: { type: 'integer', enum: [1, 2] }, tag: { enum: ['1', 'b'] } } })
    expect(fields[0]!.options).toEqual(['1', '2'])
    expect(inputValue(fields, { level: '1', tag: '0' }).input).toEqual({ level: 2, tag: '1' })
  })
  it('finds the manual triggers of a graph', () => {
    const catalog = { events: [{ key: 'automation.manual.v1', title: 'Manual start', manual: true }, { key: 'x.v1', title: 'X' }] } as unknown as EditorCatalog
    const graph = { name: 'g', run_as: 'owner' as const, nodes: [], edges: [], triggers: [{ id: 'm', event: 'automation.manual.v1', params: { input_schema: schema } }, { id: 'e', event: 'x.v1' }] }
    expect(manualTriggers(graph, catalog)).toEqual([{ id: 'm', title: 'Manual start', schema }])
  })
})

describe('small helpers', () => {
  it('maps languages, paths and statuses', () => {
    expect(editorLocale('uz-Cyrl')).toBe('uz-Cyrl')
    expect(intlTag('oz')).toBe('uz-Cyrl')
    expect(editorLocale('ru')).toBe('ru')
    expect(editorLocale('pt-BR')).toBe('en')
    expect(graphPath('/automations/', 'a b', { tab: 'runs' })).toBe('/automations/a%20b?tab=runs')
    expect(graphPath('/automations', 'id', { run: 'r' })).toBe('/automations/id/runs/r')
    expect(graphPath('/automations', 'id', { run: 'r', node: 'email', tab: 'runs' })).toBe('/automations/id/runs/r?node=email')
    expect(runStatusKey('filter_failed')).toBe('Run.FilterFailed')
  })
})

describe('absoluteTime', () => {
  it.each(['en', 'ru', 'uz', 'oz'])('uses the same local 24-hour format for %s', (lang) => {
    expect(absoluteTime('2026-01-05T00:04:00', lang)).toBe('05.01.2026 00:04')
    expect(absoluteTime('2026-09-07T16:05:00', lang)).toBe('07.09.2026 16:05')
  })

  it.each(['', 'invalid', '0001-01-01', '0001-01-01T00:00:00Z'])('shows a dash for %j', (value) => {
    expect(absoluteTime(value, 'en')).toBe('—')
    expect(absoluteTime(value, 'en', 'Asia/Tashkent')).toBe('—')
  })
})

// The host's display zone (props.timeZone) wins over the browser's: a browser in UTC shows Tashkent's
// wall clock, past midnight on the next day.
describe('absoluteTime in a display time zone', () => {
  let tz: string | undefined
  beforeAll(() => { tz = process.env.TZ; process.env.TZ = 'UTC' })
  afterAll(() => { if (tz === undefined) delete process.env.TZ; else process.env.TZ = tz })

  it.each(['en', 'ru', 'uz', 'oz', 'uz-Cyrl'])('shows the configured zone for %s', (lang) => {
    expect(new Date('2026-12-14T21:10:00Z').getTimezoneOffset()).toBe(0)
    expect(absoluteTime('2026-12-14T21:10:00Z', lang, 'Asia/Tashkent')).toBe('15.12.2026 02:10')
  })

  it('keeps the browser zone without one, or with one the browser does not know', () => {
    expect(absoluteTime('2026-12-14T21:10:00Z', 'ru')).toBe('14.12.2026 21:10')
    expect(absoluteTime('2026-12-14T21:10:00Z', 'ru', '')).toBe('14.12.2026 21:10')
    expect(absoluteTime('2026-12-14T21:10:00Z', 'ru', 'Mars/Olympus')).toBe('14.12.2026 21:10')
  })
})

describe('runs wire', () => {
  const wire = {
    run: {
      run_id: 'r-1', automation_id: 'a-1', version: 2, state: 'blocked' as const, status: 'blocked' as const, trigger_kind: 'event', trigger_id: 'created',
      subject: { entity: 'core.user', key: '42' }, current_nodes: ['email'], error: null, created_at: '2026-11-20T09:00:00Z', updated_at: '2026-11-20T09:01:00Z',
      subject_url: '/users/42',
    },
    tokens: [{ id: 't-1', parent: null, node_id: 'email', status: 'waiting', foreach_index: null }, { id: 't-2', parent: 't-1', node_id: 'join', status: 'waiting', foreach_index: null }],
    steps: [{ token_id: 't-1', seq: 1, node_id: 'email', attempt: 1, outcome: '', error: { code: 'effect_failed', message: 'refused' }, started_at: '2026-11-20T09:00:00Z', ended_at: null }],
    waits: [
      { token_id: 't-1', node_id: 'email', wait_id: 'call-1', kind: 'call', timeout_at: null, status: 'open' },
      { token_id: 't-2', node_id: 'join', wait_id: 'join-1', kind: 'join', timeout_at: null, status: 'open' },
      { token_id: 't-1', node_id: 'email', wait_id: 'old', kind: 'timer', timeout_at: null, status: 'fired' },
    ],
  }
  it('maps a run: subject with its link, open waits only (a join is not a wait), tokens and steps', () => {
    const d = runDataOf(wire)
    expect(d.subject).toEqual({ entity: 'core.user', key: '42', url: '/users/42' })
    expect(d.trigger).toBe('created')
    expect(d.waits).toEqual([{ node: 'email', token_id: 't-1', kind: 'call', since: '2026-11-20T09:01:00Z', timeout_at: null, wait_id: 'call-1' }])
    expect(d.tokens.map((t) => t.state)).toEqual(['waiting', 'waiting'])
    expect(d.steps[0]).toMatchObject({ node: 'email', outcome: null, logs: [], error: { code: 'effect_failed', message: 'refused' } })
    expect(runSummaryOf({ ...wire.run, subject: { entity: 'none', key: '' } }).subject).toBeNull()
  })
  it('keeps the Runs tab in the URL and reads it back', () => {
    const href = writeRunsView('/automations', 'a-1', { run: '00000000-0000-4000-8000-0000000000f1', node: 'email', state: ['failed', 'done'], subject: 'c-' }, 'https://x.test/automations/a-1?version=2&tab=runs')
    expect(href).toBe('/automations/a-1/runs/00000000-0000-4000-8000-0000000000f1?version=2&node=email&state=failed%2Cdone&subject=c-')
    const url = new URL(href, 'https://x.test')
    expect(readRunsView(url.pathname, url.search)).toEqual({ run: '00000000-0000-4000-8000-0000000000f1', node: 'email', state: ['failed', 'done'], subject: 'c-' })
    expect(writeRunsView('/automations', 'a-1', { run: null, state: [], subject: '' }, 'https://x.test/automations/a-1')).toBe('/automations/a-1?tab=runs')
    expect(readRunsView('/automations/a-1', '?tab=runs&state=bogus,waiting')).toEqual({ run: null, node: null, state: ['waiting'], subject: '' })
  })
})

describe('notifications (#1351)', () => {
  const ev = (key: string, module: string, title: string, keys: string[] = []) => ({
    key, module, title, description: '', native: true, graphs: [], recipient_keys: keys.map((k) => ({ key: k, name: k.toUpperCase() })),
  })
  const t: Translator = (key, vars) => `${key}${vars ? JSON.stringify(vars) : ''}`

  it('groups the catalog by module and searches by the event title, not its key', async () => {
    const { eventGroups } = await import('./model')
    const events = [ev('crm.b', 'CRM', 'Deal won'), ev('kasko.a', 'KASKO', 'Policy signed'), ev('crm.a', 'CRM', 'Client assigned')]
    expect(eventGroups(events, '', 'en').map((g) => [g.module, g.events.map((e) => e.title)])).toEqual([
      ['CRM', ['Client assigned', 'Deal won']], ['KASKO', ['Policy signed']],
    ])
    expect(eventGroups(events, 'DEAL', 'en').flatMap((g) => g.events.map((e) => e.key))).toEqual(['crm.b'])
    expect(eventGroups(events, 'crm.', 'en')).toEqual([])
  })

  it('a delivery step takes an event only when the event has every recipient key it names', async () => {
    const { nodeChoice } = await import('./model')
    const node = { id: 'd', events: ['a'], recipient_keys: ['operator'] }
    expect(nodeChoice(ev('b', 'M', 'B', ['operator', 'buyer']), node)).toEqual({ ok: true })
    expect(nodeChoice(ev('b', 'M', 'B', ['buyer']), node)).toEqual({ ok: false, reason: 'keys', keys: ['operator'] })
    expect(nodeChoice(ev('a', 'M', 'A', ['operator']), node)).toEqual({ ok: false, reason: 'already' })
  })

  it('says the test result in words', async () => {
    const { testResultText } = await import('./model')
    expect(testResultText(t, { recipients: 3, to_self: false, skipped_keys: ['buyer'] }, 'en', (k) => `«${k}»`))
      .toBe('Notifications.Test.Sent.Plural{"count":3} Notifications.Test.Skipped{"keys":"«buyer»"}')
    expect(testResultText(t, { recipients: 1, to_self: true, skipped_keys: [] }, 'en', (k) => k)).toBe('Notifications.Test.ToSelf')
  })

  it('offers the recipient keys every trigger that reaches a step declares', async () => {
    const { commonRecipientKeys } = await import('./model')
    const graph = {
      name: 'g', run_as: 'owner' as const,
      triggers: [{ id: 's', event: 'signed' }, { id: 'p', event: 'paid' }, { id: 'x', event: 'other' }],
      nodes: [{ id: 'b', type: 'branch', params: {} }, { id: 'd', type: 'notifications.deliver_rule', params: {} }, { id: 'lone', type: 'end', params: {} }],
      edges: [{ from: { node: 's', outcome: 'fired' }, to: 'd' }, { from: { node: 'p', outcome: 'fired' }, to: 'b' }, { from: { node: 'b', outcome: 'true' }, to: 'd' }],
    }
    const catalog = { events: [{ key: 'signed', participants: ['buyer', 'operator'] }, { key: 'paid', participants: ['operator'] }] } as never
    expect(commonRecipientKeys(graph, catalog, 'd')).toEqual(['operator'])
    expect(commonRecipientKeys(graph, catalog, 'lone')).toEqual([])
    const { reachingEvents } = await import('./model')
    // The events whose names label the step's keys: those that reach it, straight or through a step.
    expect([...reachingEvents(graph, 'd')].sort()).toEqual(['paid', 'signed'])
    expect(reachingEvents(graph, 'lone').size).toBe(0)
  })

  it('reads and writes the step params as the node stores them', async () => {
    const { readRecipients, writeRecipients, readChannels, writeChannels } = await import('./model')
    const r = readRecipients({ users: [2, 5], groups: ['g-1'], recipient_keys: ['operator'], junk: 1 })
    expect(r).toEqual({ users: ['2', '5'], groups: ['g-1'], roles: [], recipient_keys: ['operator'] })
    expect(writeRecipients({ ...r, users: ['5'] })).toEqual({ users: [5], groups: ['g-1'], recipient_keys: ['operator'] })
    expect(readRecipients(null)).toEqual({ users: [], groups: [], roles: [], recipient_keys: [] })
    expect(readChannels(undefined)).toEqual(['in_app'])
    expect(writeChannels(['in_app'])).toBeUndefined()
    expect(writeChannels([])).toBeUndefined()
    expect(writeChannels(['in_app', 'email', 'email'])).toEqual(['in_app', 'email'])
  })

  it('names why a graph needs attention and why a save was refused, never by code', async () => {
    const { attentionText, saveErrorText } = await import('./model')
    expect(attentionText(t, { reason: 'no_owner' })).toBe('Notifications.Attention.NoOwner')
    expect(attentionText(t, { reason: 'owner_lost_access', owner: 'Aziz' })).toBe('Notifications.Attention.OwnerLostNamed{"name":"Aziz"}')
    expect(saveErrorText(t, [{ code: 'recipient_key_not_declared' }])).toBe('Notifications.Errors.KeyNotDeclared')
    expect(saveErrorText(t, [{ code: 'SOMETHING_NEW' }])).toBe('Notifications.Errors.Invalid')
  })
})
