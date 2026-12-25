import { test, expect, type Page } from '../../fixtures/test';

/** The date window of filter chips, on the filter builder example of the development showcase. */
const EXAMPLE = '/_dev/components/form';

const conditions = (page: Page) => page.getByTestId('filter-builder-conditions');
const chip = (page: Page) => page.locator('#example-filters [data-fb-chip-wrapper]').first();
const openChip = async (page: Page) => {
	await chip(page).locator('button').first().click();
	await expect(chip(page).locator('[data-fb-date]')).toBeVisible();
};

test.describe('filter builder date window', () => {
	test.beforeEach(async ({ page }) => {
		await page.goto(EXAMPLE);
	});

	test('a ready period takes two clicks, stays relative and is shown on reopening', async ({ page }) => {
		await openChip(page);
		await chip(page).locator('[data-fb-preset="last_quarter"]').click();
		await expect(conditions(page)).toContainText('received_at:between:preset:last_quarter');
		await expect(page).toHaveURL(/preset%3Alast_quarter/);

		await openChip(page);
		await expect(chip(page).locator('[data-fb-preset="last_quarter"]')).toHaveAttribute('aria-pressed', 'true');
		await expect(chip(page).locator('[data-fb-date-input="from"]')).not.toHaveValue('');
		await expect(chip(page).locator('[data-fb-day][aria-pressed="true"]')).toHaveCount(1);
	});

	test('a range is picked by two days or typed', async ({ page }) => {
		await page.goto(`${EXAMPLE}?fb=1&f=received_at:between:2024-02-01,2024-02-03`);
		await openChip(page);
		await chip(page).locator('[data-fb-day="2024-02-20"]').click();
		await chip(page).locator('[data-fb-day="2024-02-10"]').click();
		await expect(conditions(page)).toContainText('received_at:between:2024-02-10,2024-02-20');

		await openChip(page);
		await expect(chip(page).locator('[data-in-range]')).toHaveCount(9);
		await chip(page).locator('[data-fb-date-input="from"]').fill('2024-02-29');
		await chip(page).locator('[data-fb-date-input="to"]').fill('2024-03-05');
		await chip(page).locator('[data-fb-date-input="to"]').press('Enter');
		await expect(conditions(page)).toContainText('received_at:between:2024-02-29,2024-03-05');
	});

	test('all time removes only its own condition', async ({ page }) => {
		await page.goto(`${EXAMPLE}?fb=1&f=received_at:between:preset:today&f=state:is:new`);
		await openChip(page);
		await chip(page).locator('[data-fb-preset="all_time"]').click();
		await expect(conditions(page)).not.toContainText('received_at');
		await expect(conditions(page)).toContainText('state:is:new');
	});
});
