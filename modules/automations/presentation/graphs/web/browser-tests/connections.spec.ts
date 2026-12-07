import { expect, test, type Page } from '@playwright/test'

const setup = '/?view=new&connectorSetup'
const field = (page: Page) => page.getByTestId('connection-field')
const form = (page: Page) => page.getByTestId('connection-form')
const cardError = (page: Page) => page.locator('.iota-flow__node .ae-badge--error')
const calls = (page: Page) => page.evaluate(() =>
  (window as unknown as { __calls: { method: string; params: Record<string, unknown> }[] }).__calls)

async function pick(page: Page, query: string, title: RegExp, disconnected = true) {
  await page.locator('[aria-keyshortcuts="Control+K"], [aria-keyshortcuts="Meta+K"]').click()
  const palette = page.locator('.ae-palette')
  await palette.getByRole('combobox').fill(query)
  const entry = palette.getByRole('option', { name: title })
  if (disconnected) await expect(entry).toContainText('Not connected')
  await entry.click()
  await expect(field(page)).toBeVisible()
}

test.describe('Connector setup', () => {
  test('connects a Telegram bot from an unsaved action after confirmation and refreshes its chats', async ({ page }) => {
    await page.goto(setup)
    await pick(page, 'telegram.send', /Telegram message/)
    await expect(cardError(page)).toContainText('no connection', { ignoreCase: true })
    const draft = 'Still in the unsaved graph'
    await page.locator('.ae-panel [data-param="text"] textarea').first().fill(draft)
    await field(page).getByRole('button', { name: 'Connect account' }).click()
    await form(page).getByLabel('Name', { exact: true }).fill('Support bot')
    const token = form(page).locator('[data-field="token"]')
    await expect(token).toHaveAttribute('type', 'password')
    await token.fill('fixture-token')
    await form(page).getByTestId('form-save').click()
    await expect(form(page).getByTestId('form-warnings')).toContainText('already used by another service')
    await form(page).getByText('Connect anyway').click()
    await form(page).getByTestId('form-save').click()

    await expect(form(page)).toHaveCount(0)
    await expect(field(page).getByRole('combobox')).toHaveValue('bot-1')
    await expect(field(page).getByRole('button', { name: 'Add connection' })).toBeVisible()
    await expect(cardError(page)).toHaveCount(0)
    await expect(page.locator('.ae-panel [data-param="text"] textarea').first()).toHaveValue(draft)
    const chat = page.getByRole('combobox', { name: 'Chat' })
    await chat.click()
    await expect(page.getByRole('option', { name: 'Sales team' })).toBeVisible()
    const requests = await calls(page)
    const create = requests.filter((call) => call.method === 'automations.connections.create').map(({ params }) => params)
    expect(create).toHaveLength(2)
    expect(create[0]!.idempotency_key).toBeTruthy()
    expect(create[1]!.idempotency_key).toBe(create[0]!.idempotency_key)
    expect(create[1]!.confirm).toEqual(['foreign_webhook@123456'])
    expect(requests.filter((call) => call.method === 'automations.catalog')).toHaveLength(2)
    expect(requests.some((call) => call.method === 'automations.search_options' && call.params.connection === 'bot-1')).toBe(true)
  })

  test('enables an opt-in platform key in one click and selects it in the draft', async ({ page }) => {
    await page.goto(setup)
    await pick(page, 'ai.llm', /Ask a model/)
    await field(page).getByRole('button', { name: 'Enable platform key' }).click()
    await expect(field(page).getByRole('combobox')).toHaveValue('platform:openai')
    await expect(cardError(page)).toHaveCount(0)
    expect((await calls(page)).find((c) => c.method === 'automations.platform.set_enabled')?.params).toEqual({ kind: 'openai', enabled: true })
  })

  test('an author without Connections.Manage can add the node and sees the administrator hint', async ({ page }) => {
    await page.goto(setup + '&cannot=connections')
    await pick(page, 'telegram.send', /Telegram message/)
    await expect(field(page).getByTestId('connection-admin-note')).toContainText('Ask an administrator')
    await expect(field(page).getByRole('button')).toHaveCount(0)
  })

  test('a Telegram trigger requires a tenant bot even when a platform bot exists', async ({ page }) => {
    await page.goto(setup + '&platformBot')
    await pick(page, 'telegram.message_received.v1', /Telegram message received/)
    await expect(cardError(page)).toContainText('no connection', { ignoreCase: true })
    await expect(field(page)).toContainText('your organization’s own connection')
    await expect(field(page).getByRole('combobox')).toHaveCount(0)
    await expect(field(page).getByRole('button', { name: 'Connect account' })).toBeVisible()
  })

  test('shows the missing encryption configuration and keeps the platform opt-in available', async ({ page }) => {
    await page.goto(setup + '&noConnectionKeys')
    await pick(page, 'ai.llm', /Ask a model/)
    await expect(field(page).getByTestId('connections-not-configured')).toContainText('no encryption key configured')
    await expect(field(page).getByRole('button', { name: 'Connect account' })).toHaveCount(0)
    await expect(field(page).getByRole('button', { name: 'Enable platform key' })).toBeVisible()
  })

  test('authorizes a trigger’s Google email account in a new tab and selects it in the original draft', async ({ page, context }) => {
    await page.goto(setup)
    await pick(page, 'email.message_received.v1', /Email received/)
    const draftURL = page.url()
    await field(page).getByRole('button', { name: 'Connect account' }).click()
    await form(page).getByLabel('Name', { exact: true }).fill('Support inbox')
    await form(page).getByTestId('preset').selectOption('gmail')
    await form(page).getByTestId('form-save').click()
    const signIn = form(page).getByTestId('oauth-open')
    await expect(signIn).toHaveAttribute('target', '_blank')
    await expect(form(page)).toContainText('If your browser blocks it')
    const newTab = context.waitForEvent('page')
    await signIn.click()
    const popup = await newTab
    await expect(field(page).getByRole('combobox')).toHaveValue('00000000-0000-4000-8000-000000000153')
    await expect(page).toHaveURL(draftURL)
    await expect(cardError(page)).toHaveCount(0)
    await expect(form(page)).toHaveCount(0)
    expect((await calls(page)).find((c) => c.method === 'automations.connections.oauth_start')?.params).toMatchObject({ preset: 'gmail', popup: true })
    await popup.close()
  })
})
