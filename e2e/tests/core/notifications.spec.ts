import { test, expect } from '../../fixtures/test';
import { login } from '../../fixtures/auth';
import { withDatabase } from '../../fixtures/database';
import { randomUUID } from 'node:crypto';

test('the notification inbox filters work with missing collapsed sidebar menu state', async ({ page }) => {
	await login(page, 'test@gmail.com', 'TestPass123!');
	const errors: string[] = [];
	page.on('pageerror', (error) => errors.push(error.message));
	await page.addInitScript(() => localStorage.setItem('sidebar-collapsed', 'true'));
	await page.goto('/notifications');
	await expect(page.getByTestId('notification-center')).toBeVisible();
	await expect(page.locator('.sidebar-collapsed:visible')).toBeVisible();
	await page.evaluate(() => {
		const { Alpine } = window as Window & {
			Alpine: { store(name: string): { menusByNav: object | null } };
		};
		Alpine.store('sidebarCollapsedMenus').menusByNav = null;
	});

	const filters = page.locator('#notification-filters');
	await filters.getByRole('button', { name: /add filter/i }).click();
	await filters.locator('[data-fb-label="Unread"]').click();
	await expect(page).toHaveURL((url) => url.searchParams.get('f') === 'unread:is:true');
	await filters.getByRole('button', { name: 'Clear all' }).click();
	await expect(page).toHaveURL((url) => !url.searchParams.has('f'));
	expect(errors).toEqual([]);
});

/**
 * Notifications are configured by automation graphs (#1351): the former settings page leads to the section
 * «Notifications» of automations, where an event gets a graph from the template; an event of the outbox is
 * then delivered by the graph, in the recipient's inbox, and «Send a test» reports whom it reached.
 */
test('an event configured in Automations → Notifications is delivered by its graph (NP1, NP2, NP8)', async ({ page, context }) => {
	test.setTimeout(120_000);
	await login(page, 'test@gmail.com', 'TestPass123!');
	const recipient = await withDatabase(async (db) => {
		const { rows: [row] } = await db.query('SELECT id, tenant_id, first_name, last_name FROM users WHERE email = $1', ['test@gmail.com']);
		return row as { id: number; tenant_id: string; first_name: string; last_name: string };
	});

	// The old address of the rules leads to the section.
	await page.goto('/settings/notifications');
	await expect(page).toHaveURL(/\/automations\/notifications$/);
	await expect(page.getByTestId('notifications-page')).toBeVisible();

	// NP1: the event by its name, with its module; search by name.
	await page.getByTestId('notifications-search').fill('Role created');
	const row = page.getByTestId('event-core.role.created.v1');
	await expect(row.getByTestId('event-title')).toHaveText(/Role created/);

	// NP2: a new graph from the template, the caller as its recipient; a toast links to the graph.
	await row.getByTestId('configure').click();
	const dialog = page.getByTestId('configure-dialog');
	await expect(dialog).toBeVisible();
	await dialog.getByText('Create a new graph from the template').click();
	await expect(dialog.getByTestId('create-form')).toBeVisible();
	const name = `Role notifications ${randomUUID().slice(0, 6)}`;
	await dialog.getByTestId('create-form').getByRole('textbox').first().fill(name);
	const fullName = `${recipient.first_name} ${recipient.last_name}`.trim();
	await dialog.getByTestId('picker-search').first().fill(recipient.first_name);
	await dialog.getByTestId('picker-option').filter({ hasText: fullName }).first().click();
	await expect(dialog.getByTestId('chip')).toContainText(fullName);
	await expect(dialog.getByTestId('chip')).toHaveCount(1);
	await dialog.getByTestId('configure-submit').click();
	await expect(dialog).toBeHidden();
	await expect(page.getByRole('button', { name: 'Open graph' })).toBeVisible();
	await expect(row.getByTestId('event-graphs')).toContainText('On');
	await expect(row.getByTestId('event-graphs')).toContainText(name);

	// The graph delivers an event of the outbox: the role's own notice, once.
	const roleName = `E2E role ${randomUUID().slice(0, 8)}`;
	await withDatabase(async (db) => {
		await db.query(`
			INSERT INTO extruntime.outbox_events (id, tenant_id, event, subject_entity, subject_key, payload)
			VALUES (gen_random_uuid(), $1, 'core.role.created.v1', 'core.role', '999999', $2)`,
			[recipient.tenant_id, JSON.stringify({ roleId: '999999', name: roleName })]);
	});
	await expect.poll(async () => withDatabase(async (db) => {
		const { rows } = await db.query('SELECT count(*)::int AS n FROM core.notifications WHERE tenant_id = $1 AND user_id = $2 AND body = $3', [recipient.tenant_id, recipient.id, roleName]);
		return rows[0].n as number;
	}), { timeout: 60_000 }).toBe(1);

	const inbox = await context.newPage();
	await inbox.goto('/notifications');
	await expect(inbox.getByTestId('notification').filter({ hasText: roleName })).toHaveCount(1);

	// NP8: the test notice goes to the people the graph names, told in words.
	await row.getByTestId('send-test').click();
	await expect(row.getByTestId('test-result')).toContainText('1');
});
