import { expect, test, type Page } from '@playwright/test'
import { expectNoA11yViolations } from '../../../../../../web/testing/src/a11y'

/**
 * The section «Notifications» of automations (#1351, NP1–NP8) against the fixture host: the catalog, «Configure»,
 * «Send a test», the prior setup, the graphs that need attention, and the delivery step in the editor.
 */

test.beforeEach(async ({ page }) => { await page.clock.setFixedTime(new Date('2026-11-20T10:00:00Z')) })

const KASKO = '00000000-0000-4000-8000-0000000001a1'
const CRM = '00000000-0000-4000-8000-0000000001a2'
const SIGNED = 'kasko.policy.signed.v1'
const PAID = 'kasko.policy.paid.v1'
const CLAIM = 'kasko.claim.opened.v1'
const ASSIGNED = 'crm.client.assigned.v1'
const LEGACY = 'core.password.reset'

const calls = (page: Page) => page.evaluate(() => (window as unknown as { __calls: { method: string; params: unknown }[] }).__calls)
const settle = (page: Page) => page.evaluate(() => Promise.all(document.getAnimations()
  .filter((a) => a.effect?.getComputedTiming().iterations !== Infinity)
  .map((a) => a.finished.catch(() => undefined))))
/** The row of an event: a table row on a computer, a card on a phone. */
const row = (page: Page, key: string) => page.locator(`[data-testid="event-${key}"], [data-testid="card-${key}"]`).filter({ visible: true })
const catalog = async (page: Page) => { await expect(row(page, SIGNED)).toBeVisible() }
const openConfigure = async (page: Page, key: string) => {
  await row(page, key).getByTestId('configure').click()
  await expect(page.getByTestId('configure-dialog')).toBeVisible()
}

// S1/A1/Q1: the section's states at 1440 and 390 px, light and dark.
const states: { name: string; query: string; ready: (p: Page) => Promise<void>; open?: (p: Page) => Promise<void>; scope?: string }[] = [
  // NP1, NP5, NP6: the catalog with the graphs that need attention and an event on its prior setup.
  { name: 'notifications', query: '', ready: async (p) => { await catalog(p); await expect(p.getByTestId('attention')).toBeVisible(); await expect(row(p, LEGACY).getByTestId('legacy')).toBeVisible() } },
  // NP5: the prior setup alone (a search by its title).
  { name: 'notifications-legacy', query: 'q=password', ready: async (p) => { await expect(row(p, LEGACY).getByTestId('legacy')).toContainText('Prior setup') } },
  { name: 'notifications-empty-filtered', query: 'q=nothing', ready: async (p) => { await expect(p.getByTestId('notifications-empty-filtered')).toBeVisible() } },
  { name: 'notifications-empty', query: 'scenario=empty', ready: async (p) => { await expect(p.getByTestId('notifications-empty')).toBeVisible() } },
  { name: 'notifications-loading', query: 'scenario=loading', ready: async (p) => { await expect(p.getByTestId('notifications-loading')).toBeVisible() } },
  { name: 'notifications-error', query: 'scenario=error', ready: async (p) => { await expect(p.getByTestId('notifications-error')).toBeVisible() } },
  // NP7: read only, no action in the DOM.
  { name: 'notifications-read-only', query: 'cannot=manage', ready: async (p) => { await catalog(p); await expect(p.getByTestId('read-only-note')).toBeVisible() } },
  // NP2: «Configure» with a step the event cannot join, explained.
  {
    name: 'notifications-configure', query: '', scope: '[data-testid="configure-dialog"]',
    open: async (p) => { await catalog(p); await openConfigure(p, ASSIGNED); await p.getByTestId('graph-choice').getByText('Notifications: KASKO').click() },
    ready: async (p) => { await expect(p.getByTestId('node-why')).toBeVisible() },
  },
  {
    name: 'notifications-create', query: '', scope: '[data-testid="configure-dialog"]',
    open: async (p) => { await catalog(p); await openConfigure(p, CLAIM); await p.getByTestId('configure-mode').getByText('Create a new graph from the template').click() },
    ready: async (p) => { await expect(p.getByTestId('create-form')).toBeVisible() },
  },
]

for (const width of [1440, 390]) {
  for (const theme of ['light', 'dark']) {
    for (const s of states) {
      test(`${s.name} ${width} ${theme}`, async ({ page }) => {
        await page.setViewportSize({ width, height: 900 })
        await page.goto(`/?view=notifications&theme=${theme}&${s.query}`)
        await s.open?.(page)
        await s.ready(page)
        // No hover state from the last click in the shot.
        await page.mouse.move(0, 0)
        await settle(page)
        await expectNoA11yViolations(page, s.scope ? { include: [s.scope] } : {})
        await expect(page).toHaveScreenshot(`${s.name}-${width}-${theme}.png`)
      })
    }
  }
}

// NP3: the delivery step's panel in the editor (a computer: the phone shows a read-only outline).
for (const theme of ['light', 'dark']) {
  test(`deliver-step 1440 ${theme}`, async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 })
    await page.goto(`/?view=editor&id=${KASKO}&node=deliver&theme=${theme}`)
    const panel = page.getByTestId('deliver-recipients')
    await expect(panel.getByTestId('chip').filter({ hasText: 'Dilnoza Karimova' })).toBeVisible()
    await expect(panel.getByTestId('chip').filter({ hasText: 'Operators' })).toBeVisible()
    // The channels load after the panel: the shot waits for their checkboxes, never the loading line.
    const channels = page.getByTestId('deliver-channels')
    await expect(channels.getByText('Email', { exact: true })).toBeVisible()
    await expect(channels.getByRole('status')).toHaveCount(0)
    // The event's recipient is checked once the catalog's events reached the panel: the shot waits for it and
    // for its check mark's transition (settle runs after the state is final).
    await expect(page.getByTestId('deliver-keys').getByRole('checkbox', { name: 'Operator on duty' })).toBeChecked()
    await settle(page)
    await expectNoA11yViolations(page, { include: ['[data-testid="deliver-recipients"]', '[data-testid="deliver-channels"]'] })
    // The event recipient's box (checked, asserted above) lands a pixel up or down as the panel mounts: its
    // row is masked, everything else is compared exactly.
    await expect(page).toHaveScreenshot(`deliver-step-1440-${theme}.png`, { mask: [page.getByTestId('deliver-keys').locator('label')] })
  })
}

test('NP1: events by title and module, graphs with their state in words, «Not configured»; the search is in the URL', async ({ page }) => {
  await page.goto('/?view=notifications')
  await catalog(page)
  const modules = await page.getByTestId('module').locator('h2').allTextContents()
  expect(modules).toEqual(['CRM', 'KASKO', 'Users'])
  await expect(row(page, SIGNED)).toContainText('KASKO policy signed')
  await expect(page.getByTestId('notifications-page')).not.toContainText(SIGNED)
  await expect(row(page, SIGNED).getByTestId('graph-state')).toHaveText('On')
  await expect(row(page, SIGNED).getByRole('link', { name: 'Notifications: KASKO' })).toHaveAttribute('href', `/automations/${KASKO}`)
  await expect(row(page, 'crm.deal.won.v1').getByTestId('graph-state')).toHaveText('Off')
  await expect(row(page, CLAIM).getByTestId('not-configured')).toHaveText('Not configured')
  await expect(page.getByTestId('channels-link')).toHaveAttribute('href', '/settings/notifications/channels')
  await page.getByTestId('notifications-search').fill('claim')
  await expect(page).toHaveURL(/q=claim/)
  await expect(row(page, SIGNED)).toHaveCount(0)
  await page.reload()
  await expect(page.getByTestId('notifications-search')).toHaveValue('claim')
  await expect(row(page, CLAIM)).toBeVisible()
})

test('D1: Back after «Reset the search» restores the search in the field and in the catalog', async ({ page }) => {
  await page.goto('/?view=notifications')
  await catalog(page)
  const search = page.getByTestId('notifications-search')
  await search.fill('nothing')
  await expect(page).toHaveURL(/q=nothing/)
  await page.getByTestId('notifications-empty-filtered').getByRole('button').click()
  await expect(search).toHaveValue('')
  await expect(row(page, SIGNED)).toBeVisible()
  await page.goBack()
  await expect(search).toHaveValue('nothing')
  await expect(page.getByTestId('notifications-empty-filtered')).toBeVisible()
})

test('K5: Enter chooses only among the results of what the field holds, never those of a query typed over', async ({ page }) => {
  // The recipients searches are held by the fixture and released in order, so the search of «dil» is still
  // unanswered when Enter is pressed, whatever the runner's speed.
  await page.goto('/?view=notifications&holdOn=automations.recipients')
  const held = () => page.evaluate(() => (window as unknown as { __heldCalls: (m: string) => number }).__heldCalls('automations.recipients'))
  const release = () => page.evaluate(() => (window as unknown as { __releaseCall: (m: string) => boolean }).__releaseCall('automations.recipients'))
  await catalog(page)
  await openConfigure(page, CLAIM)
  const dialog = page.getByTestId('configure-dialog')
  await dialog.getByTestId('configure-mode').getByText('Create a new graph from the template').click()
  const people = dialog.getByTestId('picker-users')
  await people.getByTestId('picker-search').click()
  await expect.poll(held).toBeGreaterThan(0)
  while ((await held()) > 0) await release()
  await expect(people.getByTestId('picker-count')).toHaveText('Shown: 20, there are more')
  // Enter while the search of «dil» is held: the unfiltered list is not what was asked for.
  await people.getByTestId('picker-search').fill('dil')
  await expect.poll(held).toBe(1)
  await people.getByTestId('picker-search').press('Enter')
  await expect(people.getByTestId('chip')).toHaveCount(0)
  await release()
  await expect(people.getByTestId('picker-option')).toHaveCount(1)
  await expect(people.getByTestId('chip')).toHaveCount(0)
  await people.getByTestId('picker-search').press('Enter')
  await expect(people.getByTestId('chip')).toHaveText('Dilnoza Karimova')
})

test('NP2: an event is added to a delivery step; a toast opens the graph and the row shows it', async ({ page }) => {
  await page.goto('/?view=notifications')
  await catalog(page)
  await openConfigure(page, CLAIM)
  await expect(page).toHaveURL(/configure=kasko\.claim\.opened\.v1/)
  const dialog = page.getByTestId('configure-dialog')
  await dialog.getByTestId('graph-choice').getByText('Notifications: KASKO').click()
  await expect(dialog.getByTestId(`node-deliver`)).toBeEnabled()
  await expect(dialog.getByTestId('node-choice')).toContainText('Delivers: KASKO policy signed, KASKO policy paid')
  await dialog.getByTestId('node-choice').getByText('Delivery step 1').click()
  await dialog.getByTestId('configure-submit').click()
  await expect(page.getByText('«KASKO claim opened» is added to «Notifications: KASKO»')).toBeVisible()
  await expect(dialog).toHaveCount(0)
  await expect(row(page, CLAIM).getByRole('link', { name: 'Notifications: KASKO' })).toBeVisible()
  const adds = (await calls(page)).filter((c) => c.method === 'automations.notifications_add')
  expect(adds).toEqual([{ method: 'automations.notifications_add', params: { event_key: CLAIM, automation_id: KASKO, deliver_node_id: 'deliver', expected_version: 3 } }])
  await page.getByRole('button', { name: 'Open graph' }).click()
  await expect(page).toHaveURL(new RegExp(`/automations/${KASKO}$`))
})

test('NP2: a step the event cannot join is disabled with the reason; Back closes the dialog', async ({ page }) => {
  await page.goto('/?view=notifications')
  await catalog(page)
  await openConfigure(page, ASSIGNED)
  const dialog = page.getByTestId('configure-dialog')
  await dialog.getByTestId('graph-choice').getByText('Notifications: KASKO').click()
  await expect(dialog.getByTestId('node-deliver')).toBeDisabled()
  await expect(dialog.getByTestId('node-why')).toContainText('this event has no recipient Operator on duty')
  await expect(dialog.getByTestId('configure-submit')).toBeDisabled()
  await page.goBack()
  await expect(dialog).toHaveCount(0)
})

test('NP2 / AS3: a version saved meanwhile is named with who and when; «Reload» reads the graphs again', async ({ page }) => {
  await page.goto('/?view=notifications&notifConflict')
  await catalog(page)
  await openConfigure(page, CLAIM)
  const dialog = page.getByTestId('configure-dialog')
  await dialog.getByTestId('graph-choice').getByText('Notifications: KASKO').click()
  await dialog.getByTestId('node-choice').getByText('Delivery step 1').click()
  await dialog.getByTestId('configure-submit').click()
  await expect(dialog.getByTestId('configure-conflict')).toContainText('Changed by Aziz Rakhimov at 20.11.2026 09:10')
  await expect(dialog.getByTestId('configure-submit')).toBeDisabled()
  await dialog.getByTestId('configure-reload').click()
  await expect(dialog.getByTestId('configure-conflict')).toHaveCount(0)
  await dialog.getByTestId('configure-submit').click()
  await expect(page.getByText('«KASKO claim opened» is added to «Notifications: KASKO»')).toBeVisible()
  const adds = (await calls(page)).filter((c) => c.method === 'automations.notifications_add')
  expect(adds.map((c) => (c.params as { expected_version: number }).expected_version)).toEqual([3, 4])
})

test('NP2 / NP3 / K5: a new graph from the template with people found by search, shown by name', async ({ page }) => {
  await page.goto('/?view=notifications')
  await catalog(page)
  await openConfigure(page, CLAIM)
  const dialog = page.getByTestId('configure-dialog')
  await dialog.getByTestId('configure-mode').getByText('Create a new graph from the template').click()
  await expect(dialog.getByTestId('graph-name')).toHaveValue('Notifications: KASKO')
  await expect(dialog.getByTestId('configure-submit')).toBeDisabled()
  const people = dialog.getByTestId('picker-users')
  await people.getByTestId('picker-search').click()
  await expect(people.getByTestId('picker-count')).toHaveText('Shown: 20, there are more')
  await people.getByTestId('picker-more').click()
  await expect(people.getByTestId('picker-count')).toHaveText('Found: 24')
  await people.getByTestId('picker-search').fill('dil')
  await expect(people.getByTestId('picker-option')).toHaveCount(1)
  await expect(people.locator('mark')).toHaveText('Dil')
  await people.getByTestId('picker-search').press('Enter')
  await expect(people.getByTestId('chip')).toHaveText('Dilnoza Karimova')
  await people.getByTestId('picker-search').fill('zzz')
  await expect(people.getByTestId('picker-empty')).toHaveText('Nothing matches «zzz»')
  // Esc closes the list only; the dialog stays.
  await people.getByTestId('picker-search').press('Escape')
  await expect(people.getByRole('listbox')).toHaveCount(0)
  await expect(dialog).toBeVisible()
  const groups = dialog.getByTestId('picker-groups')
  await groups.getByTestId('picker-search').click()
  await expect(groups.getByTestId('picker-count')).toHaveText('3 of 3')
  await groups.getByTestId('picker-search').press('ArrowDown')
  await groups.getByTestId('picker-search').press('Enter')
  await expect(groups.getByTestId('chip')).toHaveText('Support')
  await groups.getByTestId('picker-search').press('Escape')
  await dialog.getByTestId('recipient-keys').getByText('Buyer').click()
  await dialog.getByTestId('channels').getByText('Email').click()
  await dialog.getByTestId('configure-submit').click()
  await expect(page.getByText('«Notifications: KASKO» is created and on')).toBeVisible()
  const creates = (await calls(page)).filter((c) => c.method === 'automations.notifications_create')
  expect(creates).toHaveLength(1)
  expect(creates[0]!.params).toEqual({
    name: 'Notifications: KASKO', event_keys: [CLAIM],
    params: { users: [2], groups: ['00000000-0000-4000-8000-00000000c002'], roles: [], recipient_keys: ['buyer'], channels: ['in_app', 'email'], level: '' },
  })
})

test('NP4: a recipient key one event lacks is an error at the step; the fix moves the event to its own delivery step', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  await page.goto(`/?view=editor&id=${KASKO}&splitCase`)
  await page.getByRole('button', { name: 'Validate' }).click()
  const dock = page.locator('.ae-validation')
  await expect(dock).toContainText('event "KASKO policy paid" (trigger paid) has no recipient "buyer"')
  const fix = dock.getByRole('button', { name: 'Move the event to its own delivery node', exact: true })
  await fix.click()
  await expect(dock).toContainText('No problems found')
  await page.locator('.ae-save').click()
  await expect.poll(async () => (await calls(page)).filter((c) => c.method === 'automations.save').length).toBe(1)
  const saved = (await calls(page)).find((c) => c.method === 'automations.save')!.params as { graph: { nodes: { id: string; params: unknown }[]; edges: { from: { node: string; outcome: string }; to: string }[] } }
  const copy = saved.graph.nodes.find((n) => n.id === 'deliver_2')
  expect(copy?.params).toEqual({ recipients: { users: [2], groups: ['00000000-0000-4000-8000-00000000c001'], recipient_keys: ['operator'] }, channels: ['in_app', 'email'] })
  expect(saved.graph.edges).toContainEqual({ from: { node: 'paid', outcome: 'fired' }, to: 'deliver_2' })
  expect(saved.graph.edges).toContainEqual({ from: { node: 'signed', outcome: 'fired' }, to: 'deliver' })
  expect(saved.graph.edges).toContainEqual({ from: { node: 'deliver_2', outcome: 'sent' }, to: 'fin' })
})

test('NP3: the delivery step offers only the recipient keys every event of the step declares; channels are checkboxes', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  await page.goto(`/?view=editor&id=${KASKO}&node=deliver`)
  const keys = page.getByTestId('deliver-keys')
  await expect(keys.getByText('Operator on duty')).toBeVisible()
  await expect(keys.getByText('Buyer')).toHaveCount(0)
  const channels = page.getByTestId('deliver-channels')
  await expect(channels.getByLabel('Email')).toBeChecked()
  await expect(channels.getByLabel('Telegram')).not.toBeChecked()
  const roles = page.getByTestId('deliver-recipients').getByTestId('picker-roles')
  await roles.getByTestId('picker-search').click()
  await roles.getByTestId('picker-search').fill('man')
  // The roles arrive by a request: Enter chooses once the filtered option is there.
  await expect(roles.getByTestId('picker-option').filter({ hasText: 'Manager' })).toBeVisible()
  await roles.getByTestId('picker-search').press('Enter')
  // The picker stays open with its search while the step changes (the slot is not remounted).
  await expect(roles.getByTestId('chip')).toHaveText('Manager')
  await expect(roles.getByTestId('picker-search')).toHaveValue('man')
  await expect(roles.getByTestId('picker-search')).toBeFocused()
})

test('NP5: an event on its prior setup shows its recipients and channels, without «Configure» or an error', async ({ page }) => {
  await page.goto('/?view=notifications')
  await catalog(page)
  const legacy = row(page, LEGACY)
  await expect(legacy.getByTestId('legacy')).toContainText('Prior setup')
  await expect(legacy.getByTestId('legacy')).toContainText('Dilnoza Karimova, Support')
  await expect(legacy.getByTestId('legacy')).toContainText('In the app, Email')
  await expect(legacy.getByTestId('configure')).toHaveCount(0)
  await expect(legacy.locator('[role="alert"], .text-danger')).toHaveCount(0)
})

test('NP5a: a graph for an event delivered by default starts with its current recipients', async ({ page }) => {
  await page.goto('/?view=notifications&configure=access.request.submitted.v1')
  const dialog = page.getByTestId('configure-dialog')
  await expect(dialog.getByTestId('create-form')).toBeVisible()
  await expect(dialog.getByLabel('Approvers of the request')).toBeChecked()
  await expect(dialog.getByTestId('channels').getByLabel('Email')).toBeChecked()
  await expect(dialog.getByTestId('nobody-hint')).toHaveCount(0)
})

test('NP6: a graph without an owner needs attention, with the reason; «Become the owner» turns it on', async ({ page }) => {
  await page.goto('/?view=notifications')
  const item = page.getByTestId(`attention-${CRM}`)
  await expect(item.getByTestId('attention-reason')).toHaveText('Off: nobody who manages notifications owns it, so it cannot run.')
  await item.getByTestId('take-ownership').click()
  await expect(page.getByText('«Notifications: CRM» is on; you are its owner')).toBeVisible()
  await expect(page.getByTestId('attention')).toHaveCount(0)
  await expect(row(page, 'crm.deal.won.v1').getByTestId('graph-state')).toHaveText('On')
  expect((await calls(page)).filter((c) => c.method === 'automations.notifications_own')).toEqual([{ method: 'automations.notifications_own', params: { id: CRM } }])
})

test('NP7: without the right to manage notifications the catalog has no action in the DOM', async ({ page }) => {
  await page.goto('/?view=notifications&cannot=manage')
  await catalog(page)
  await expect(page.getByTestId('read-only-note')).toContainText('Manage notification settings')
  await expect(page.getByTestId('configure')).toHaveCount(0)
  await expect(page.getByTestId('send-test')).toHaveCount(0)
  await expect(page.getByTestId('take-ownership')).toHaveCount(0)
  // A link with «configure» opens nothing without the right.
  await page.goto(`/?view=notifications&cannot=manage&configure=${CLAIM}`)
  await catalog(page)
  await expect(page.getByTestId('configure-dialog')).toHaveCount(0)
})

test('NP8: «Send a test» says the result in words', async ({ page }) => {
  await page.goto('/?view=notifications&delay=300')
  await catalog(page)
  await row(page, SIGNED).getByTestId('send-test').click()
  await expect(row(page, SIGNED).getByTestId('send-test')).toHaveText('Sending…')
  await expect(row(page, SIGNED).getByTestId('test-result')).toHaveText('Sent to 3 recipients. Skipped (a test has no such participant): Buyer.')
  await row(page, CLAIM).getByTestId('send-test').click()
  await expect(row(page, CLAIM).getByTestId('test-result')).toHaveText('Nothing delivers this event yet: the test was sent to you.')
  expect((await calls(page)).filter((c) => c.method === 'automations.notifications_test').map((c) => c.params)).toEqual([{ event_key: SIGNED }, { event_key: CLAIM }])
})

test('T6: 390 px has no horizontal scroll; the list links to the section', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/?view=notifications')
  await catalog(page)
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  expect(overflow).toBeLessThanOrEqual(0)
  await page.goto('/')
  await expect(page.getByTestId('notifications-link')).toHaveAttribute('href', '/automations/notifications')
  await expect(page.getByTestId('notifications-link')).toHaveAccessibleName('Notifications')
})
