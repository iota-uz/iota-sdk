import type { Page } from '@playwright/test';
import { test, expect } from '../../fixtures/test';
import { login } from '../../fixtures/auth';
import { withDatabase } from '../../fixtures/database';

const EMAIL = 'test@gmail.com';

/** Replaces the user's notifications with three new ones; the last one leads nowhere. */
async function seed(): Promise<void> {
	await withDatabase(async (db) => {
		const { rows: [user] } = await db.query('SELECT id, tenant_id FROM users WHERE email = $1', [EMAIL]);
		await db.query('DELETE FROM core.notifications WHERE user_id = $1', [user.id]);
		for (const [i, [title, url]] of [['Access request', '/users'], ['Role changed', '/roles'], ['Nightly import finished', '']].entries()) {
			await db.query(
				`INSERT INTO core.notifications (id, tenant_id, user_id, event_key, level, title, body, action_url, created_at)
				 VALUES (gen_random_uuid(), $1, $2, 'e2e', 'info', $3, 'Details of the event', $4, now() - make_interval(mins => $5))`,
				[user.tenant_id, user.id, title, url, i],
			);
		}
	});
}

async function openBell(page: Page) {
	const bell = page.getByTestId('notification-bell');
	await bell.locator('summary').click();
	return { bell, rows: bell.getByTestId('notification-dropdown-item'), badge: page.getByTestId('notification-unread-count') };
}

test.beforeEach(async ({ page }) => {
	await login(page, EMAIL, 'TestPass123!');
	await seed();
});

test('opening a notification from the bell marks it read and moves it out of the new ones', async ({ page }) => {
	await page.goto('/notifications');
	let { bell, rows, badge } = await openBell(page);
	await expect(rows).toHaveCount(3);
	await expect(badge).toHaveText('3');

	// The whole row opens it, not just the title.
	await rows.filter({ hasText: 'Access request' }).click({ position: { x: 60, y: 50 } });
	await expect(page).toHaveURL(/\/users$/);
	await expect(badge).toHaveText('2');

	({ bell, rows, badge } = await openBell(page));
	await expect(rows).toHaveCount(2);
	await expect(rows.filter({ hasText: 'Access request' })).toHaveCount(0);

	// One that leads nowhere is read by the click, in place; the tab «All» keeps what is read.
	const all = bell.getByRole('button', { name: 'All', exact: true });
	await all.press('Enter');
	await expect(rows).toHaveCount(3);
	await expect(all).toBeFocused();
	await rows.filter({ hasText: 'Nightly import finished' }).click();
	await expect(badge).toHaveText('1');
	await expect(all).toHaveAttribute('aria-pressed', 'true');
	await expect(rows).toHaveCount(3);
});

for (const place of ['bell', 'center'] as const) {
	test(`clearing the new ones can be undone (${place})`, async ({ page }) => {
		await page.goto('/notifications');
		const badge = page.getByTestId('notification-unread-count');
		const root = place === 'bell' ? (await openBell(page)).bell : page.locator('main, body').last();
		const clear = place === 'bell' ? root.getByTestId('notifications-clear-new') : page.getByTestId('notification-center').getByTestId('notifications-clear-new');
		await clear.click();
		const undo = page.getByTestId('notifications-undo');
		await expect(undo).toHaveCount(1);
		await expect(undo).toBeVisible();
		await expect(undo).toContainText('Marked read: 3');
		await expect(badge).toHaveCount(0);
		await expect(clear).toHaveCount(0);

		await undo.getByRole('button', { name: 'Undo' }).click();
		await expect(undo).toHaveCount(0);
		await expect(badge).toHaveText('3');
		await expect(clear).toBeVisible();
	});
}
