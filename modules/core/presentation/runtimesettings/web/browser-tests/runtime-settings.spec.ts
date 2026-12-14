import { expect, test, type Page } from '@playwright/test'

/**
 * The runtime settings screen against the fixture's fake API (fixtures/runtime-settings/fake.ts): the
 * deep link, search and filter, every typed editor, RequireReason, reset, read-only settings, a conflict
 * and the history drawer. e2e/tests/core/runtime-settings.spec.ts runs the same flows on the real server.
 */

const row = (page: Page, key: string) => page.locator(`[data-testid="setting-row"][data-key="${key}"]`)
type Call = { method: string; path: string; body?: Record<string, unknown> }
const calls = (page: Page) => page.evaluate(() => (window as unknown as { __calls: Call[] }).__calls)

test.beforeEach(async ({ page }) => {
  await page.clock.setFixedTime(new Date('2026-12-01T12:00:00Z'))
})

test('a ?group= deep link opens one group; search, filter and back keep the URL in sync', async ({ page }) => {
  await page.goto('/?group=osago')
  await expect(page.getByTestId('group')).toHaveCount(1)
  await expect(page.getByRole('tab', { selected: true })).toHaveAttribute('data-group', 'osago')

  await page.getByRole('tab', { name: /All groups/ }).click()
  await expect(page.getByTestId('group')).toHaveCount(3)
  await expect(page).not.toHaveURL(/group=/)

  await page.getByTestId('search').fill('registry')
  await expect(page.getByTestId('setting-row')).toHaveCount(3)
  await expect(page).toHaveURL(/q=registry/)
  await page.getByTestId('search').press('Escape')
  await expect(page.getByTestId('setting-row')).toHaveCount(8)

  await page.getByTestId('source-overridden').click()
  await expect(page.getByTestId('source-overridden')).toHaveAttribute('aria-pressed', 'true')
  await expect(page.getByTestId('setting-row')).toHaveCount(4)
  await expect(page).toHaveURL(/overridden=1/)

  // A group heading narrows the list to that group.
  await page.getByTestId('source-all').click()
  await page.getByTestId('group-link').first().click()
  await expect(page).toHaveURL(/group=billing/)
  await expect(page.getByTestId('group')).toHaveCount(1)
})

const tab = (page: Page, group: string) => page.locator(`[data-testid="group-tab"][data-group="${group}"]`)
const tabCounts = (page: Page) => page.getByTestId('group-tab').evaluateAll((els) => els.map((el) => [el.getAttribute('data-group'), el.querySelector('[data-testid="group-tab-count"]')?.textContent]))

for (const width of [1366, 1440, 390]) {
  for (const theme of ['light', 'dark'] as const) {
    test(`group tabs ${width} ${theme}: counts, ?group= in the URL, search and «overridden only» together`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 })
      await page.goto(`/?theme=${theme}`)
      const tabs = page.getByRole('tablist', { name: 'Setting groups' })
      await expect(tabs.getByRole('tab')).toHaveText([/All groups\s*8/, /Billing\s*3/, /OSAGO\s*3/, /Notifications\s*2/])
      await expect(tab(page, '')).toHaveAttribute('aria-selected', 'true')
      await expect(page.getByTestId('group-filter')).toHaveCount(0)

      // A tab opens its group and writes ?group=; the panel is the list of that tab.
      await tab(page, 'notifications').click()
      await expect(page).toHaveURL(/[?&]group=notifications(&|$)/)
      await expect(tab(page, 'notifications')).toHaveAttribute('aria-selected', 'true')
      await expect(page.getByTestId('group')).toHaveCount(1)
      await expect(page.getByRole('tabpanel')).toHaveAttribute('aria-labelledby', (await tab(page, 'notifications').getAttribute('id'))!)
      // On a phone the row scrolls sideways to the active tab; the page itself never does.
      // (ratio < 1: the tab's underline overlaps the row's border, which the scroll container clips.)
      await expect(tab(page, 'notifications')).toBeInViewport({ ratio: 0.9 })
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width)
      const overflow = await tabs.evaluate((el) => el.scrollWidth > el.clientWidth)
      expect(overflow).toBe(width < 768)

      // «Overridden only» and the search narrow the open tab and recount every tab.
      await page.getByTestId('source-overridden').click()
      await expect(page).toHaveURL(/overridden=1/)
      await expect(page).toHaveURL(/group=notifications/)
      expect(await tabCounts(page)).toEqual([['', '4'], ['billing', '1'], ['osago', '2'], ['notifications', '1']])
      await expect(page.getByTestId('setting-row')).toHaveCount(1)
      await page.getByTestId('search').fill('registry')
      await expect(page).toHaveURL(/q=registry/)
      await expect(page.getByTestId('no-match')).toBeVisible()
      expect(await tabCounts(page)).toEqual([['', '2'], ['billing', '0'], ['osago', '2'], ['notifications', '0']])

      // Keyboard: arrows move between tabs and open them, Home goes back to «all».
      await tab(page, 'notifications').focus()
      await page.keyboard.press('ArrowLeft')
      await expect(tab(page, 'osago')).toBeFocused()
      await expect(page).toHaveURL(/group=osago/)
      await expect(page.getByTestId('setting-row')).toHaveCount(2)
      await page.keyboard.press('Home')
      await expect(tab(page, '')).toBeFocused()
      await expect(page).not.toHaveURL(/group=/)
      await expect(page).toHaveURL(/overridden=1/)
      await expect(page).toHaveURL(/q=registry/)

      // The browser's back button restores the URL's tab after a reload of the deep link.
      await page.goto(`/?theme=${theme}&group=billing`)
      await expect(tab(page, 'billing')).toHaveAttribute('aria-selected', 'true')
      await page.goto(`/?theme=${theme}&group=osago`)
      await page.goBack()
      await expect(tab(page, 'billing')).toHaveAttribute('aria-selected', 'true')
      await expect(page.getByTestId('group')).toHaveAttribute('data-group', 'billing')
    })
  }
}

test('a narrower window keeps the active group tab in view', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  await page.goto('/?group=notifications')
  const active = tab(page, 'notifications')
  await expect(active).toHaveAttribute('aria-selected', 'true')
  await page.setViewportSize({ width: 390, height: 844 })
  await expect(active).toBeInViewport({ ratio: 0.9 })
})

test('the list has no «reason required» badge, and a RequireReason setting still asks for one', async ({ page }) => {
  await page.goto('/?group=billing')
  const provider = row(page, 'billing.payment_provider')
  await expect(provider).toBeVisible()
  await expect(page.getByTestId('reason-badge')).toHaveCount(0)
  await expect(page.getByText('Reason required')).toHaveCount(0)
  await provider.getByTestId('value-select').selectOption('uzum')
  await provider.getByTestId('save').click()
  await page.getByTestId('change-confirm').click()
  await expect(page.getByTestId('change-dialog').getByRole('alert')).toContainText('Enter a reason')
  expect((await calls(page)).filter((c) => c.method !== 'GET')).toEqual([])
})

test('an unknown group says so and shows everything', async ({ page }) => {
  await page.goto('/?group=does-not-exist')
  await expect(page.getByTestId('unknown-group')).toContainText('does-not-exist')
  await expect(page.getByTestId('group')).toHaveCount(3)
  await expect(page.getByRole('tab', { selected: true })).toHaveAttribute('data-group', '')
})

test('typed editors: int64, float64, duration, string, enum and bool', async ({ page }) => {
  await page.goto('/')
  // int64: client validation, then the server's Validate hook, then a save with Enter.
  const min = row(page, 'billing.min_payment')
  await min.getByTestId('value-input').fill('1.5')
  await expect(min.getByTestId('row-error')).toContainText('whole number')
  await expect(min.getByTestId('save')).toBeDisabled()
  await min.getByTestId('value-input').fill('-1')
  await min.getByTestId('save').click()
  await expect(min.getByTestId('row-error')).toContainText('between 0 and 10000000')
  await min.getByTestId('value-input').fill('12000')
  await min.getByTestId('value-input').press('Enter')
  await expect(min.getByTestId('row-error')).toHaveCount(0)
  await expect(min.getByTestId('setting-meta')).toContainText('Test User')

  // Escape drops an edit.
  await min.getByTestId('value-input').fill('1')
  await min.getByTestId('value-input').press('Escape')
  await expect(min.getByTestId('value-input')).toHaveValue('12000')
  await expect(min.getByTestId('save')).toHaveCount(0)

  // float64 with a decimal comma.
  const rate = row(page, 'billing.commission_rate')
  await rate.getByTestId('value-input').fill('3,5')
  await rate.getByTestId('save').click()
  await expect(rate.getByTestId('source-badge')).toHaveAttribute('data-source', 'overridden')
  await expect(rate.getByTestId('value-input')).toHaveValue('3.5')

  // duration: a format hint, a client error and the server's canonical form back.
  const backoff = row(page, 'notifications.retry_backoff')
  await backoff.getByTestId('value-input').fill('2 hours')
  await expect(backoff.getByTestId('row-error')).toContainText('duration')
  await backoff.getByTestId('value-input').fill('2h')
  await backoff.getByTestId('save').click()
  await expect(backoff.getByTestId('value-input')).toHaveValue('2h')
  await expect(backoff.getByTestId('source-badge')).toHaveAttribute('data-source', 'overridden')

  // enum (RequireReason) and bool (RequireReason) go through the reason dialog.
  const provider = row(page, 'billing.payment_provider')
  await provider.getByTestId('value-select').selectOption('click')
  await provider.getByTestId('save').click()
  await page.getByTestId('reason-input').fill('Switching gateways')
  await page.getByTestId('change-confirm').click()
  await expect(page.getByTestId('change-dialog')).toBeHidden()
  await expect(provider.getByTestId('value-select')).toHaveValue('click')

  const sync = row(page, 'osago.sync_enabled')
  await expect(sync.getByRole('switch')).not.toBeChecked()
  await sync.locator('label:has([role=switch])').click()
  await page.getByTestId('reason-input').fill('Registry is back')
  await page.getByTestId('change-confirm').click()
  await expect(sync.getByRole('switch')).toBeChecked()

  const sent = (await calls(page)).filter((c) => c.method === 'PUT')
  expect(sent.map((c) => [c.path, c.body?.value])).toEqual([
    ['/api/settings/runtime/billing.min_payment', -1],
    ['/api/settings/runtime/billing.min_payment', 12000],
    ['/api/settings/runtime/billing.commission_rate', 3.5],
    ['/api/settings/runtime/notifications.retry_backoff', '2h'],
    ['/api/settings/runtime/billing.payment_provider', 'click'],
    ['/api/settings/runtime/osago.sync_enabled', true],
  ])
  expect(sent.at(-1)!.body).toEqual({ value: true, reason: 'Registry is back', revision: 1 })
  await expect(page.getByTestId('summary')).toContainText('7 overridden')
})

test('RequireReason: no request without a reason; cancelling keeps the saved value', async ({ page }) => {
  await page.goto('/?group=osago')
  const sync = row(page, 'osago.sync_enabled')
  await sync.locator('label:has([role=switch])').click()
  await expect(page.getByTestId('change-dialog')).toBeVisible()
  await page.getByTestId('reason-input').fill('   ')
  await page.getByTestId('change-confirm').click()
  await expect(page.getByTestId('change-dialog').getByRole('alert')).toContainText('Enter a reason')
  await page.getByTestId('change-cancel').click()
  await expect(page.getByTestId('change-dialog')).toBeHidden()
  await expect(sync.getByRole('switch')).not.toBeChecked()
  expect((await calls(page)).filter((c) => c.method !== 'GET')).toEqual([])
})

test('reset to default removes the override and updates the badge and counts', async ({ page }) => {
  await page.goto('/?group=osago')
  const timeout = row(page, 'osago.request_timeout')
  await expect(page.getByTestId('group-count')).toContainText('2 overridden')
  await timeout.getByTestId('reset').click()
  await expect(page.getByTestId('change-summary')).toContainText('45s')
  await expect(page.getByTestId('change-summary')).toContainText('30s')
  await page.getByTestId('change-confirm').click()
  await expect(timeout.getByTestId('source-badge')).toHaveAttribute('data-source', 'default')
  await expect(timeout.getByTestId('value-input')).toHaveValue('30s')
  await expect(timeout.getByTestId('reset')).toHaveCount(0)
  await expect(page.getByTestId('group-count')).toContainText('1 overridden')

  // A RequireReason setting needs a reason for the reset as well.
  const sync = row(page, 'osago.sync_enabled')
  await sync.getByTestId('reset').click()
  await page.getByTestId('change-confirm').click()
  await expect(page.getByTestId('change-dialog').getByRole('alert')).toBeVisible()
  await page.getByTestId('reason-input').fill('Back to normal')
  await page.getByTestId('change-confirm').click()
  await expect(sync.getByTestId('source-badge')).toHaveAttribute('data-source', 'default')
  await expect(sync.getByRole('switch')).toBeChecked()
})

test('read-only settings and a read-only user have no editor and no reset', async ({ page }) => {
  await page.goto('/')
  const code = row(page, 'osago.partner_code')
  await expect(code.getByTestId('readonly-badge')).toBeVisible()
  await expect(code.getByTestId('value-readonly')).toHaveText('EAI')
  await expect(code.locator('input, select')).toHaveCount(0)

  await page.goto('/?readOnly')
  await expect(page.getByTestId('setting-row')).toHaveCount(8)
  await expect(page.locator('[data-testid="setting-row"] input, [data-testid="setting-row"] select')).toHaveCount(0)
  await expect(page.getByTestId('reset')).toHaveCount(0)
  await expect(page.getByTestId('readonly-badge')).toHaveCount(8)
  await expect(page.getByTestId('history')).toHaveCount(8)
})

test('a concurrent change reloads the setting and explains the conflict', async ({ page }) => {
  await page.goto('/?conflictOnce&group=notifications')
  const backoff = row(page, 'notifications.retry_backoff')
  await backoff.getByTestId('value-input').fill('1m')
  await backoff.getByTestId('save').click()
  await expect(backoff.getByTestId('row-error')).toContainText('changed this setting meanwhile')
  await backoff.getByTestId('value-input').fill('1m')
  await backoff.getByTestId('save').click()
  await expect(backoff.getByTestId('source-badge')).toHaveAttribute('data-source', 'overridden')
})

test('the history drawer lists who changed what, when and why, and records a new change', async ({ page }) => {
  await page.goto('/')
  await row(page, 'billing.min_payment').getByTestId('history').click()
  const drawer = page.getByTestId('history-drawer')
  await expect(drawer.getByTestId('history-entry')).toHaveCount(2)
  const first = drawer.getByTestId('history-entry').first()
  await expect(first).toHaveAttribute('data-action', 'set')
  await expect(first).toContainText('Aziza Karimova')
  await expect(first.getByTestId('history-change')).toContainText('2,000 UZS')
  await expect(first.getByTestId('history-change')).toContainText('5,000 UZS')
  await expect(first.getByTestId('history-reason')).toContainText('Card processing fees went up')
  await expect(drawer.getByTestId('history-entry').nth(1)).toContainText('No reason given')
  await page.keyboard.press('Escape')
  await expect(drawer).toBeHidden()

  await row(page, 'notifications.retry_backoff').getByTestId('history').click()
  await expect(page.getByTestId('history-empty')).toBeVisible()
  await page.keyboard.press('Escape')

  await row(page, 'osago.request_timeout').getByTestId('reset').click()
  await page.getByTestId('reason-input').fill('Default is enough')
  await page.getByTestId('change-confirm').click()
  await row(page, 'osago.request_timeout').getByTestId('history').click()
  const entry = page.getByTestId('history-entry').first()
  await expect(entry).toHaveAttribute('data-action', 'reset')
  await expect(entry.getByTestId('history-reason')).toContainText('Default is enough')
})

test('a failed history load offers a retry', async ({ page }) => {
  await page.goto('/?historyFails')
  await row(page, 'billing.min_payment').getByTestId('history').click()
  await expect(page.getByTestId('history-error')).toBeVisible()
})

test('every locale renders the screen', async ({ page }) => {
  for (const [lang, title] of [['ru', 'Настройки времени выполнения'], ['uz', 'Ish vaqti sozlamalari'], ['uz-Cyrl', 'Иш вақти созламалари'], ['en', 'Runtime settings']] as const) {
    await page.goto(`/?lang=${lang}`)
    await expect(page.getByRole('heading', { level: 1 })).toHaveText(title)
    await expect(page.getByTestId('setting-row')).toHaveCount(8)
  }
})
