import { expect, test, type Page } from '@playwright/test'
import { expectNoA11yViolations } from '../../../../../../web/testing/src/a11y'

/**
 * Every state of the runtime settings screen at 1440 and 390 px (the list and a group tab also at 1366),
 * light and dark: no serious or critical axe violation, and a screenshot against the Linux baseline
 * (browser-tests/__screenshots__).
 */

// Finite animations (a drawer sliding in) finish; infinite ones (a skeleton's pulse) are frozen by the
// screenshot's animations: 'disabled'.
const settle = (page: Page) => page.evaluate(() => Promise.all(document.getAnimations()
  .filter((a) => a.effect?.getComputedTiming().iterations !== Infinity)
  .map((a) => a.finished.catch(() => undefined))))

const row = (page: Page, key: string) => page.locator(`[data-testid="setting-row"][data-key="${key}"]`)

// The fixture's clock (fake.ts NOW): relative times and the history's dates do not move between runs.
const NOW = new Date('2026-12-01T12:00:00Z')

// scope: the open modal layer, when the page behind is inert (its own state is checked as «list»).
interface State { name: string; query: string; scope?: string; open?: (page: Page) => Promise<void>; ready: (page: Page) => Promise<void> }

const loaded = async (page: Page) => { await expect(page.getByTestId('setting-row').first()).toBeVisible() }
const dialogOpen = async (page: Page) => {
  await expect(page.getByTestId('change-dialog')).toBeVisible()
  await page.waitForFunction(() => {
    const d = document.querySelector<HTMLElement>('[data-testid="change-dialog"]')
    return Boolean(d) && getComputedStyle(d!).opacity === '1'
  })
}

const states: State[] = [
  { name: 'list', query: '', ready: loaded },
  { name: 'group', query: 'group=osago', ready: async (p) => { await expect(p.getByTestId('group')).toHaveCount(1) } },
  { name: 'read-only', query: 'readOnly', ready: loaded },
  { name: 'no-match', query: 'q=nothing-like-this', ready: async (p) => { await expect(p.getByTestId('no-match')).toBeVisible() } },
  { name: 'empty', query: 'scenario=empty', ready: async (p) => { await expect(p.getByTestId('empty')).toBeVisible() } },
  { name: 'error', query: 'scenario=error', ready: async (p) => { await expect(p.getByTestId('load-error')).toBeVisible() } },
  { name: 'loading', query: 'scenario=loading', ready: async (p) => { await expect(p.getByTestId('loading')).toBeVisible() } },
  {
    name: 'invalid', query: 'group=billing',
    open: async (p) => {
      await loaded(p)
      await row(p, 'billing.min_payment').getByTestId('value-input').fill('99999999')
      await row(p, 'billing.min_payment').getByTestId('save').click()
      await row(p, 'billing.commission_rate').getByTestId('value-input').fill('abc')
    },
    ready: async (p) => { await expect(row(p, 'billing.min_payment').getByTestId('row-error')).toContainText('between 0 and 10000000') },
  },
  {
    name: 'reason', query: 'group=billing', scope: '[data-testid="change-dialog"]',
    open: async (p) => {
      await loaded(p)
      await row(p, 'billing.payment_provider').getByTestId('value-select').selectOption('uzum')
      await row(p, 'billing.payment_provider').getByTestId('save').click()
      await dialogOpen(p)
      await p.getByTestId('change-confirm').click()
    },
    ready: async (p) => { await expect(p.getByTestId('change-dialog').getByRole('alert')).toBeVisible() },
  },
  {
    name: 'history', query: '', scope: '[data-testid="history-drawer"]',
    open: async (p) => { await loaded(p); await row(p, 'billing.min_payment').getByTestId('history').click() },
    ready: async (p) => { await expect(p.getByTestId('history-entry')).toHaveCount(2) },
  },
]

// 1366 (a common laptop) adds the list and its group tabs; every state is checked at 1440 and 390.
const at1366 = new Set(['list', 'group'])

for (const width of [1366, 1440, 390]) {
  for (const theme of ['light', 'dark'] as const) {
    for (const s of states.filter((x) => width !== 1366 || at1366.has(x.name))) {
      test(`${s.name} ${width} ${theme}`, async ({ page }) => {
        await page.clock.setFixedTime(NOW)
        await page.setViewportSize({ width, height: 900 })
        await page.emulateMedia({ reducedMotion: 'reduce' })
        await page.goto(`/?theme=${theme}${s.query ? `&${s.query}` : ''}`)
        await s.open?.(page)
        await s.ready(page)
        await page.evaluate(() => document.fonts.ready)
        await settle(page)
        await expectNoA11yViolations(page, s.scope ? { include: [s.scope] } : {})
        // A focus ring fades in; focus is the keyboard tests' business, the baseline is the layout. The
        // blur starts the ring's fade-out transition, which settle waits for.
        await page.evaluate(() => (document.activeElement as HTMLElement | null)?.blur())
        await page.waitForFunction(() => document.activeElement === null || document.activeElement === document.body)
        await settle(page)
        await expect(page).toHaveScreenshot(`${s.name}-${width}-${theme}.png`, { fullPage: true })
      })
    }
  }
}
