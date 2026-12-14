import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { fireEvent, waitFor, within } from '@solidjs/testing-library'
import { SDK_IDENTITY, mountSolidClientRoute } from '@iota-uz/sdk/solid'
import RuntimeSettings from './RuntimeSettings.solid.generated'
import en from '../../locales/en.json'
import { installFake, type FakeOptions } from './fixtures/runtime-settings/fake'

const API = '/api/settings/runtime'

function messages(): Record<string, string> {
  const out: Record<string, string> = {}
  const walk = (prefix: string, v: unknown) => {
    if (typeof v === 'string') { if (prefix.startsWith('RuntimeSettings.')) out[prefix] = v; return }
    if (v && typeof v === 'object') for (const [k, c] of Object.entries(v)) walk(prefix ? `${prefix}.${k}` : k, c)
  }
  walk('', en)
  return out
}

let dispose: (() => void) | undefined
let root: HTMLElement
const realFetch = window.fetch

function mount(opts: Partial<FakeOptions> = {}, search = '', wrapFetch?: (f: typeof window.fetch) => typeof window.fetch) {
  window.history.replaceState(null, '', `/settings/runtime${search}`)
  const fake: FakeOptions = { scenario: 'default', delay: 0, readOnly: false, conflictOnce: false, historyFails: false, calls: [], ...opts }
  installFake(API, fake)
  if (wrapFetch) window.fetch = wrapFetch(window.fetch)
  root = document.createElement('div')
  document.body.append(root)
  dispose = mountSolidClientRoute({
    root,
    component: RuntimeSettings,
    props: {},
    context: {
      bootstrapVersion: '1.0.0', protocolVersion: SDK_IDENTITY.protocolVersion, sdkReleaseVersion: SDK_IDENTITY.releaseVersion, sdkCommit: SDK_IDENTITY.sourceCommit, theme: 'light',
      locale: { language: 'en', messages: messages() },
      initial: { basePath: '/settings/runtime', apiPath: API, settingsPath: '/settings' },
    },
  })
  return fake
}

const row = (key: string) => root.querySelector<HTMLElement>(`[data-testid="setting-row"][data-key="${key}"]`)!
const loaded = () => waitFor(() => expect(root.querySelectorAll('[data-testid="setting-row"]').length).toBeGreaterThan(0))
const body = () => within(document.body)

beforeEach(() => { document.body.innerHTML = '' })
afterEach(() => {
  dispose?.()
  dispose = undefined
  window.fetch = realFetch
})

describe('RuntimeSettings', () => {
  it('groups the settings in API order and marks read-only ones', async () => {
    mount()
    await loaded()
    const groups = [...root.querySelectorAll('[data-testid="group"]')].map((g) => g.getAttribute('data-group'))
    expect(groups).toEqual(['billing', 'osago', 'notifications'])
    expect(row('osago.partner_code').dataset.writable).toBe('false')
    expect(within(row('osago.partner_code')).queryByTestId('value-input')).toBeNull()
    expect(within(row('osago.partner_code')).getByTestId('value-readonly').textContent).toBe('EAI')
    expect(within(row('billing.min_payment')).getByTestId('source-badge').dataset.source).toBe('overridden')
    expect(root.querySelector('[data-testid="summary"]')!.textContent).toBe('8 of 8 settings · 4 overridden')
  })

  it('opens on the ?group= of a deep link and keeps the filter in the URL', async () => {
    mount({}, '?group=osago')
    await loaded()
    expect([...root.querySelectorAll('[data-testid="group"]')].map((g) => g.getAttribute('data-group'))).toEqual(['osago'])
    fireEvent.input(root.querySelector('[data-testid="search"]')!, { target: { value: 'timeout' } })
    await waitFor(() => expect(root.querySelectorAll('[data-testid="setting-row"]').length).toBe(1))
    expect(window.location.search).toBe('?group=osago&q=timeout')
  })

  it('filters by group tabs with counts that follow the search and the source filter', async () => {
    mount()
    await loaded()
    const tabs = () => [...root.querySelectorAll<HTMLElement>('[data-testid="group-tab"]')]
    const counts = () => tabs().map((x) => [x.dataset.group, x.querySelector('[data-testid="group-tab-count"]')!.textContent])
    const selected = () => tabs().filter((x) => x.getAttribute('aria-selected') === 'true').map((x) => x.dataset.group)
    expect(root.querySelector('[data-testid="group-filter"]')).toBeNull()
    expect(counts()).toEqual([['', '8'], ['billing', '3'], ['osago', '3'], ['notifications', '2']])
    expect(tabs()[0]!.textContent).toContain('All groups')
    expect(selected()).toEqual([''])

    // The panel is labelled by the active tab; a click opens one group and writes ?group=.
    fireEvent.click(tabs()[2]!)
    await waitFor(() => expect(selected()).toEqual(['osago']))
    expect([...root.querySelectorAll('[data-testid="group"]')].map((g) => g.getAttribute('data-group'))).toEqual(['osago'])
    expect(window.location.search).toBe('?group=osago')
    const panel = root.querySelector<HTMLElement>('[role="tabpanel"]')!
    expect(panel.getAttribute('aria-labelledby')).toBe(tabs()[2]!.id)
    expect(tabs()[2]!.getAttribute('aria-controls')).toBe(panel.id)
    expect(tabs().map((x) => x.tabIndex)).toEqual([-1, -1, 0, -1])

    // Search and «Overridden only» narrow the list inside the tab and recount every tab.
    fireEvent.click(root.querySelector('[data-testid="source-overridden"]')!)
    await waitFor(() => expect(window.location.search).toBe('?group=osago&overridden=1'))
    expect(root.querySelectorAll('[data-testid="setting-row"]').length).toBe(2)
    expect(counts()).toEqual([['', '4'], ['billing', '1'], ['osago', '2'], ['notifications', '1']])
    fireEvent.input(root.querySelector('[data-testid="search"]')!, { target: { value: 'timeout' } })
    await waitFor(() => expect(root.querySelectorAll('[data-testid="setting-row"]').length).toBe(1))
    expect(counts()).toEqual([['', '1'], ['billing', '0'], ['osago', '1'], ['notifications', '0']])
    expect(window.location.search).toBe('?group=osago&overridden=1&q=timeout')

    // Arrow keys move between tabs and open them; Home goes back to «all».
    fireEvent.keyDown(tabs()[2]!, { key: 'ArrowRight' })
    await waitFor(() => expect(selected()).toEqual(['notifications']))
    expect(document.activeElement).toBe(tabs()[3])
    expect(root.querySelector('[data-testid="no-match"]')).not.toBeNull()
    fireEvent.keyDown(tabs()[3]!, { key: 'Home' })
    await waitFor(() => expect(selected()).toEqual(['']))
    expect(window.location.search).toBe('?overridden=1&q=timeout')
  })

  it('follows the back button to another group', async () => {
    mount({}, '?group=billing')
    await loaded()
    window.history.replaceState(null, '', '/settings/runtime?group=notifications')
    window.dispatchEvent(new PopStateEvent('popstate'))
    await waitFor(() => expect(root.querySelector('[data-testid="group-tab"][aria-selected="true"]')!.getAttribute('data-group')).toBe('notifications'))
    expect([...root.querySelectorAll('[data-testid="group"]')].map((g) => g.getAttribute('data-group'))).toEqual(['notifications'])
  })

  it('treats a listed group without a readable setting as unknown, so the tabs and the list agree', async () => {
    // The API still lists «archive» (its last setting left the list), but it has no tab.
    mount({}, '?group=archive', (f) => async (input, init) => {
      const res = await f(input, init)
      if (String(input).endsWith(API) && (init?.method ?? 'GET') === 'GET') {
        const body = await res.json() as { groups: unknown[]; items: unknown[] }
        body.groups.push({ key: 'archive', label: 'Archive', order: 99, count: 0, overridden_count: 0 })
        return new Response(JSON.stringify(body), { status: 200, headers: { 'content-type': 'application/json' } })
      }
      return res
    })
    await loaded()
    expect(root.querySelector('[data-testid="unknown-group"]')!.textContent).toContain('archive')
    const tabs = [...root.querySelectorAll<HTMLElement>('[data-testid="group-tab"]')]
    expect(tabs.map((x) => x.dataset.group)).toEqual(['', 'billing', 'osago', 'notifications'])
    expect(tabs.filter((x) => x.getAttribute('aria-selected') === 'true').map((x) => x.dataset.group)).toEqual([''])
    expect(root.querySelector('[role="tabpanel"]')!.getAttribute('aria-labelledby')).toBe(tabs[0]!.id)
    expect(root.querySelectorAll('[data-testid="group"]').length).toBe(3)
  })

  it('shows no «reason required» badge in the list', async () => {
    mount()
    await loaded()
    expect(row('billing.payment_provider').querySelector('[data-testid="reason-badge"]')).toBeNull()
    expect(root.textContent).not.toContain('Reason required')
  })

  it('reports an unknown group and shows every setting', async () => {
    mount({}, '?group=nope')
    await loaded()
    expect(root.querySelector('[data-testid="unknown-group"]')).not.toBeNull()
    expect(root.querySelectorAll('[data-testid="group"]').length).toBe(3)
    expect(root.querySelector('[data-testid="group-tab"][aria-selected="true"]')!.getAttribute('data-group')).toBe('')
  })

  it('renders nothing editable for a user who may only read', async () => {
    mount({ readOnly: true })
    await loaded()
    expect(root.querySelectorAll('[data-testid="value-input"], [data-testid="value-select"], [data-testid="value-switch"]').length).toBe(0)
    expect(root.querySelectorAll('[data-testid="reset"]').length).toBe(0)
    expect(root.querySelectorAll('[data-testid="history"]').length).toBe(8)
  })

  it('shows an empty state when no setting is readable', async () => {
    mount({ scenario: 'empty' })
    await waitFor(() => expect(root.querySelector('[data-testid="empty"]')).not.toBeNull())
  })

  it('shows the server validation message and saves a valid value', async () => {
    const fake = mount()
    await loaded()
    const r = row('billing.min_payment')
    const input = within(r).getByTestId('value-input') as HTMLInputElement
    fireEvent.input(input, { target: { value: '99999999' } })
    fireEvent.click(within(r).getByTestId('save'))
    await waitFor(() => expect(within(r).getByTestId('row-error').textContent).toContain('between 0 and 10000000'))

    fireEvent.input(input, { target: { value: '7000' } })
    fireEvent.keyDown(input, { key: 'Enter' })
    await waitFor(() => expect(within(row('billing.min_payment')).queryByTestId('row-error')).toBeNull())
    const put = fake.calls.filter((c) => c.method === 'PUT').at(-1)!
    expect(put.body).toEqual({ value: 7000, reason: '', revision: 2 })
  })

  it('requires a reason before saving a RequireReason setting', async () => {
    const fake = mount()
    await loaded()
    const r = row('billing.payment_provider')
    fireEvent.change(within(r).getByTestId('value-select'), { target: { value: 'uzum' } })
    fireEvent.click(within(r).getByTestId('save'))
    await waitFor(() => expect(document.querySelector('[data-testid="change-dialog"]')).not.toBeNull())
    fireEvent.click(body().getByTestId('change-confirm'))
    await waitFor(() => expect(body().getByTestId('change-dialog').textContent).toContain('Enter a reason'))
    expect(fake.calls.some((c) => c.method === 'PUT')).toBe(false)

    fireEvent.input(body().getByTestId('reason-input'), { target: { value: 'Provider migration' } })
    fireEvent.click(body().getByTestId('change-confirm'))
    await waitFor(() => expect(within(row('billing.payment_provider')).getByTestId('source-badge').dataset.source).toBe('overridden'))
    expect(fake.calls.find((c) => c.method === 'PUT')!.body).toEqual({ value: 'uzum', reason: 'Provider migration', revision: 0 })
  })

  it('resets an override to the default', async () => {
    const fake = mount()
    await loaded()
    fireEvent.click(within(row('osago.request_timeout')).getByTestId('reset'))
    await waitFor(() => expect(document.querySelector('[data-testid="change-dialog"]')).not.toBeNull())
    expect(body().getByTestId('change-summary').textContent).toContain('30s')
    fireEvent.click(body().getByTestId('change-confirm'))
    await waitFor(() => expect(within(row('osago.request_timeout')).getByTestId('source-badge').dataset.source).toBe('default'))
    expect((within(row('osago.request_timeout')).getByTestId('value-input') as HTMLInputElement).value).toBe('30s')
    expect(fake.calls.find((c) => c.path.endsWith('/reset'))!.body).toEqual({ reason: '', revision: 3 })
  })

  it('reloads a setting changed meanwhile and says so', async () => {
    mount({ conflictOnce: true })
    await loaded()
    const r = row('notifications.retry_backoff')
    fireEvent.input(within(r).getByTestId('value-input'), { target: { value: '10m' } })
    fireEvent.click(within(r).getByTestId('save'))
    await waitFor(() => expect(within(row('notifications.retry_backoff')).getByTestId('row-error').textContent).toContain('changed this setting meanwhile'))
  })

  it('opens the history drawer with the audit trail', async () => {
    mount()
    await loaded()
    fireEvent.click(within(row('billing.min_payment')).getByTestId('history'))
    await waitFor(() => expect(body().getAllByTestId('history-entry').length).toBe(2))
    const [first, second] = body().getAllByTestId('history-entry')
    expect(first!.textContent).toContain('Aziza Karimova')
    expect(first!.textContent).toContain('Card processing fees went up')
    expect(within(first!).getByTestId('history-change').textContent).toContain('2,000 UZS')
    expect(within(first!).getByTestId('history-change').textContent).toContain('5,000 UZS')
    expect(second!.textContent).toContain('No reason given')
  })
})
