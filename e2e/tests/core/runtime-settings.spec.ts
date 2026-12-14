import { test, expect, type Page } from '../../fixtures/test';
import { login, logout } from '../../fixtures/auth';
import { resetTestDatabase, seedScenario } from '../../fixtures/test-data';

/**
 * /settings/runtime against the real runtime settings API (#1555).
 *
 * The development server (built with -tags dev, as the suite does) registers
 * the showcase settings of internal/devshowcase: one of every type, two with
 * RequireReason, one with a Validate hook per number and one without a
 * WritePermission (read only for everybody).
 */
const row = (page: Page, key: string) => page.locator(`[data-testid="setting-row"][data-key="${key}"]`);
const API = '/api/settings/runtime';

interface ApiSetting { key: string; is_overridden: boolean; revision: number }

/** Unsafe API calls pass the same-origin guard like the page's own requests. */
const origin = (page: Page) => ({ Origin: new URL(page.url()).origin });

async function apiSetting(page: Page, key: string): Promise<ApiSetting> {
	const res = await page.request.get(`${API}/${key}`);
	expect(res.ok(), await res.text()).toBeTruthy();
	return res.json();
}

/** Saves an override through the API, at the setting's current revision. */
async function apiSet(page: Page, key: string, value: unknown, reason = '') {
	const { revision } = await apiSetting(page, key);
	const res = await page.request.put(`${API}/${key}`, { headers: origin(page), data: { value, reason, revision } });
	expect(res.ok(), await res.text()).toBeTruthy();
}

/** Removes an override through the API. */
async function apiReset(page: Page, key: string, reason = '') {
	const { revision } = await apiSetting(page, key);
	const res = await page.request.post(`${API}/${key}/reset`, { headers: origin(page), data: { reason, revision } });
	expect(res.ok(), await res.text()).toBeTruthy();
}

/** Every showcase setting back at its default, so a test does not depend on what ran before it. */
async function resetAll(page: Page) {
	const res = await page.request.get(API);
	expect(res.ok()).toBeTruthy();
	const { items } = await res.json() as { items: ApiSetting[] };
	for (const s of items) {
		if (s.is_overridden && s.key.startsWith('showcase.')) await apiReset(page, s.key, 'E2E: back to defaults');
	}
}

test.describe('runtime settings page', () => {
	// The tests share the worker's database; each one starts from the defaults (beforeEach) and seeds
	// the overrides and history it needs, so any one of them runs alone.
	test.describe.configure({ mode: 'serial' });

	test.beforeAll(async ({ request }) => {
		await resetTestDatabase(request, { reseedMinimal: false });
		await seedScenario(request, 'comprehensive');
	});

	test.beforeEach(async ({ page }) => {
		await page.setViewportSize({ width: 1280, height: 900 });
		await login(page, 'test@gmail.com', 'TestPass123!');
		await resetAll(page);
	});

	test.afterEach(async ({ page }) => {
		await logout(page);
	});

	test('the settings hub links to the grouped settings', async ({ page }) => {
		await page.goto('/settings');
		await page.getByRole('link', { name: /Runtime settings/ }).click();
		await expect(page).toHaveURL(/\/settings\/runtime$/);
		await expect(page.getByRole('heading', { name: 'Runtime settings', level: 1 })).toBeVisible();
		const groups = page.getByTestId('group');
		await expect(groups).toHaveCount(3);
		await expect(groups.nth(0)).toHaveAttribute('data-group', 'showcase-billing');
		await expect(groups.nth(1)).toHaveAttribute('data-group', 'showcase-registry');
		await expect(groups.nth(2)).toHaveAttribute('data-group', 'showcase-notifications');
		await expect(row(page, 'showcase.billing.min_payment').getByTestId('setting-label')).toHaveText('Minimum payment');
		await expect(row(page, 'showcase.billing.min_payment').getByTestId('source-badge')).toHaveAttribute('data-source', 'default');
	});

	test('?group= deep-links into one group; search and the overridden filter narrow it', async ({ page }) => {
		await page.goto('/settings/runtime?group=showcase-registry');
		await expect(page.getByTestId('group')).toHaveCount(1);
		await expect(page.getByTestId('group')).toHaveAttribute('data-group', 'showcase-registry');
		await expect(page.getByRole('tab', { selected: true })).toHaveAttribute('data-group', 'showcase-registry');

		await page.getByTestId('search').fill('timeout');
		await expect(page.getByTestId('setting-row')).toHaveCount(1);
		await expect(row(page, 'showcase.registry.request_timeout')).toBeVisible();
		await expect(page).toHaveURL(/q=timeout/);
		await expect(page).toHaveURL(/group=showcase-registry/);

		await page.getByTestId('source-overridden').click();
		await expect(page.getByTestId('no-match')).toBeVisible();
		await page.getByTestId('clear-filters').click();
		await expect(page.getByTestId('group')).toHaveCount(3);
		await expect(page).toHaveURL(/\/settings\/runtime$/);
	});

	for (const viewport of [{ width: 1366, height: 900 }, { width: 1440, height: 900 }, { width: 390, height: 844 }]) {
		for (const scheme of ['light', 'dark'] as const) {
			test(`group tabs filter with counts and ?group= (${viewport.width}px, ${scheme})`, async ({ page }) => {
				await apiSet(page, 'showcase.registry.request_timeout', '45s');
				await page.setViewportSize(viewport);
				await page.emulateMedia({ colorScheme: scheme });
				await page.goto('/settings/runtime');

				const tablist = page.getByRole('tablist', { name: 'Setting groups' });
				const tab = (group: string) => tablist.locator(`[data-testid="group-tab"][data-group="${group}"]`);
				const count = async (group: string) => Number(await tab(group).getAttribute('data-count'));
				await expect(tablist.getByRole('tab')).toHaveCount(4);
				await expect(tablist.getByRole('tab').nth(0)).toContainText('All groups');
				await expect(tab('')).toHaveAttribute('aria-selected', 'true');
				await expect(page.getByTestId('group-filter')).toHaveCount(0);
				// Each tab counts its group's settings; «all» counts every one.
				const rows = await page.getByTestId('setting-row').count();
				expect(await count('')).toBe(rows);
				for (const group of ['showcase-billing', 'showcase-registry', 'showcase-notifications']) {
					expect(await count(group)).toBe(await page.locator(`[data-testid="group"][data-group="${group}"] [data-testid="setting-row"]`).count());
				}
				// The page never scrolls sideways; on a phone the tab row does.
				expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(viewport.width);

				await tab('showcase-notifications').click();
				await expect(page).toHaveURL(/[?&]group=showcase-notifications(&|$)/);
				await expect(tab('showcase-notifications')).toHaveAttribute('aria-selected', 'true');
				await expect(tab('showcase-notifications')).toBeInViewport({ ratio: 0.9 });
				await expect(page.getByTestId('group')).toHaveCount(1);
				await expect(page.getByTestId('group')).toHaveAttribute('data-group', 'showcase-notifications');

				// «Overridden only» and the search work inside the tab and recount the tabs.
				await tab('showcase-registry').click();
				await page.getByTestId('source-overridden').click();
				await expect(page).toHaveURL(/overridden=1/);
				await expect(page).toHaveURL(/group=showcase-registry/);
				await expect(page.getByTestId('setting-row')).toHaveCount(1);
				await expect(row(page, 'showcase.registry.request_timeout')).toBeVisible();
				await expect(tab('showcase-registry')).toHaveAttribute('data-count', '1');
				await expect(tab('showcase-billing')).toHaveAttribute('data-count', '0');
				await page.getByTestId('source-all').click();
				await page.getByTestId('search').fill('timeout');
				await expect(page).toHaveURL(/q=timeout/);
				await expect(page.getByTestId('setting-row')).toHaveCount(1);
				await expect(tab('showcase-registry')).toHaveAttribute('data-count', '1');

				// Keyboard: Home goes back to «all» and keeps the search.
				await tab('showcase-registry').focus();
				await page.keyboard.press('Home');
				await expect(tab('')).toBeFocused();
				await expect(page).not.toHaveURL(/group=/);
				await expect(page).toHaveURL(/q=timeout/);

				// A reload keeps the tab from the URL.
				await page.goto('/settings/runtime?group=showcase-billing');
				await expect(tab('showcase-billing')).toHaveAttribute('aria-selected', 'true');
				await expect(page.getByTestId('group')).toHaveAttribute('data-group', 'showcase-billing');
			});
		}
	}

	test('typed editors validate on the client and surface the server Validate hook', async ({ page }) => {
		await page.goto('/settings/runtime');
		const minPayment = row(page, 'showcase.billing.min_payment');
		const input = minPayment.getByTestId('value-input');

		await input.fill('12.5');
		await expect(minPayment.getByTestId('row-error')).toContainText('whole number');
		await expect(minPayment.getByTestId('save')).toBeDisabled();

		// Valid for the type, refused by the setting's own Validate hook: the server's message is shown.
		await input.fill('99999999');
		await minPayment.getByTestId('save').click();
		await expect(minPayment.getByTestId('row-error')).toContainText('between 0 and 10000000');
		await expect(minPayment.getByTestId('source-badge')).toHaveAttribute('data-source', 'default');

		await input.fill('5000');
		await input.press('Enter');
		await expect(minPayment.getByTestId('source-badge')).toHaveAttribute('data-source', 'overridden');
		await expect(minPayment.getByTestId('setting-meta')).toBeVisible();
		await expect(minPayment.getByTestId('row-error')).toHaveCount(0);

		const rate = row(page, 'showcase.billing.commission_rate');
		await rate.getByTestId('value-input').fill('3,75');
		await rate.getByTestId('save').click();
		await expect(rate.getByTestId('source-badge')).toHaveAttribute('data-source', 'overridden');
		await expect(rate.getByTestId('value-input')).toHaveValue('3.75');

		const backoff = row(page, 'showcase.notifications.retry_backoff');
		await backoff.getByTestId('value-input').fill('10 minutes');
		await expect(backoff.getByTestId('row-error')).toContainText('duration');
		await backoff.getByTestId('value-input').fill('90s');
		await backoff.getByTestId('save').click();
		await expect(backoff.getByTestId('source-badge')).toHaveAttribute('data-source', 'overridden');
		await expect(backoff.getByTestId('value-input')).toHaveValue('1m30s');

		const subject = row(page, 'showcase.notifications.digest_subject');
		await subject.getByTestId('value-input').fill('Morning summary');
		await subject.getByTestId('save').click();
		await expect(subject.getByTestId('source-badge')).toHaveAttribute('data-source', 'overridden');

		// The overrides are persisted: a reload shows them.
		await page.reload();
		await expect(row(page, 'showcase.billing.min_payment').getByTestId('value-input')).toHaveValue('5000');
		await expect(page.getByTestId('summary')).toContainText('4 overridden');
	});

	test('RequireReason blocks a save and a reset without a reason', async ({ page }) => {
		await page.goto('/settings/runtime');
		const provider = row(page, 'showcase.billing.payment_provider');
		// The list carries no «reason required» badge; the dialog still asks for the reason. The rows
		// are loaded first, so the absence is not checked against the loading skeleton.
		await expect(provider).toBeVisible();
		await expect(page.getByTestId('reason-badge')).toHaveCount(0);
		await expect(page.getByText('Reason required')).toHaveCount(0);
		await provider.getByTestId('value-select').selectOption('click');
		await provider.getByTestId('save').click();

		const dialog = page.getByTestId('change-dialog');
		await expect(dialog).toBeVisible();
		await expect(dialog.getByTestId('change-summary')).toContainText('Payme');
		await expect(dialog.getByTestId('change-summary')).toContainText('Click');
		await dialog.getByTestId('change-confirm').click();
		await expect(dialog.getByRole('alert')).toContainText('reason');
		await expect(provider.getByTestId('source-badge')).toHaveAttribute('data-source', 'default');

		await dialog.getByTestId('reason-input').fill('Payme maintenance window');
		await dialog.getByTestId('change-confirm').click();
		await expect(dialog).toBeHidden();
		await expect(provider.getByTestId('source-badge')).toHaveAttribute('data-source', 'overridden');
		await expect(provider.getByTestId('value-select')).toHaveValue('click');

		// A switch: cancelling the reason keeps the saved value.
		const sync = row(page, 'showcase.registry.sync_enabled');
		await sync.locator('label:has([role=switch])').click();
		await expect(dialog).toBeVisible();
		await dialog.getByTestId('change-cancel').click();
		await expect(dialog).toBeHidden();
		await expect(sync.getByRole('switch')).toBeChecked();
		await expect(sync.getByTestId('source-badge')).toHaveAttribute('data-source', 'default');

		await sync.locator('label:has([role=switch])').click();
		await dialog.getByTestId('reason-input').fill('Registry outage INC-42');
		await dialog.getByTestId('change-confirm').click();
		await expect(dialog).toBeHidden();
		await expect(sync.getByRole('switch')).not.toBeChecked();
		await expect(sync.getByTestId('source-badge')).toHaveAttribute('data-source', 'overridden');

		// Resetting a RequireReason setting asks for a reason too.
		await provider.getByTestId('reset').click();
		await dialog.getByTestId('change-confirm').click();
		await expect(dialog.getByRole('alert')).toBeVisible();
		await dialog.getByTestId('reason-input').fill('Payme is back');
		await dialog.getByTestId('change-confirm').click();
		await expect(dialog).toBeHidden();
		await expect(provider.getByTestId('source-badge')).toHaveAttribute('data-source', 'default');
		await expect(provider.getByTestId('value-select')).toHaveValue('payme');
	});

	test('reset to default removes the override', async ({ page }) => {
		await apiSet(page, 'showcase.billing.min_payment', 5000);
		await page.goto('/settings/runtime?overridden=1');
		const minPayment = row(page, 'showcase.billing.min_payment');
		await expect(minPayment.getByTestId('setting-default')).toContainText('1,000 UZS');
		await minPayment.getByTestId('reset').click();
		const dialog = page.getByTestId('change-dialog');
		await expect(dialog.getByTestId('change-summary')).toContainText('1,000 UZS');
		await dialog.getByTestId('change-confirm').click();
		await expect(dialog).toBeHidden();
		// Under "Overridden only" the setting leaves the list once its override is gone.
		await expect(minPayment).toHaveCount(0);
		await page.getByTestId('source-all').click();
		await expect(minPayment.getByTestId('source-badge')).toHaveAttribute('data-source', 'default');
		await expect(minPayment.getByTestId('value-input')).toHaveValue('1000');
		await expect(minPayment.getByTestId('reset')).toHaveCount(0);
	});

	test('a setting without WritePermission renders read only', async ({ page }) => {
		await page.goto('/settings/runtime?group=showcase-registry');
		const code = row(page, 'showcase.registry.partner_code');
		await expect(code).toHaveAttribute('data-writable', 'false');
		await expect(code.getByTestId('readonly-badge')).toBeVisible();
		await expect(code.getByTestId('value-readonly')).toHaveText('EAI');
		await expect(code.getByTestId('value-input')).toHaveCount(0);
		await expect(code.getByTestId('reset')).toHaveCount(0);

		const api = await page.request.get('/api/settings/runtime?group=showcase-registry');
		expect(api.ok()).toBeTruthy();
		const body = await api.json() as { items: Array<{ key: string; can_write: boolean }> };
		expect(body.items.find((s) => s.key === 'showcase.registry.partner_code')?.can_write).toBe(false);
		expect(body.items.find((s) => s.key === 'showcase.registry.request_timeout')?.can_write).toBe(true);
	});

	for (const scheme of ['light', 'dark'] as const) {
		test(`the history drawer shows the audit trail (${scheme})`, async ({ page }) => {
			// This run's own trail: a change with a reason, then a reset. Earlier runs may have left
			// older entries below them.
			await apiSet(page, 'showcase.billing.payment_provider', 'click', 'Payme maintenance window');
			await apiReset(page, 'showcase.billing.payment_provider', 'Payme is back');
			await page.emulateMedia({ colorScheme: scheme });
			await page.goto('/settings/runtime');
			await row(page, 'showcase.billing.payment_provider').getByTestId('history').click();
			const drawer = page.getByTestId('history-drawer');
			await expect(drawer).toBeVisible();
			const entries = drawer.getByTestId('history-entry');
			await expect(entries.nth(1)).toBeVisible();
			// Newest first: the reset, then the change with its reason and author.
			await expect(entries.nth(0)).toHaveAttribute('data-action', 'reset');
			await expect(entries.nth(0).getByTestId('history-reason')).toContainText('Payme is back');
			await expect(entries.nth(1)).toHaveAttribute('data-action', 'set');
			await expect(entries.nth(1).getByTestId('history-change')).toContainText('Payme');
			await expect(entries.nth(1).getByTestId('history-change')).toContainText('Click');
			await expect(entries.nth(1).getByTestId('history-reason')).toContainText('Payme maintenance window');
			await expect(entries.nth(1)).toContainText(/\S+ \S+/);
			await drawer.getByRole('button', { name: 'Close' }).click();
			await expect(drawer).toBeHidden();
		});
	}
});
