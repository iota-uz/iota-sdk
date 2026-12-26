import { expect, test } from '@playwright/test';

test('a cell that names a record is a link and its id is not shown', async ({ page }) => {
 await page.goto('/gallery.html?screen=chat&mode=records');
 const card = page.getByTestId('bichat-table-card');
 // False green if only the first row were read: a record without access and a foreign address stay text.
 await expect(card.getByTestId('bichat-record-link')).toHaveCount(3);
 await expect(card.getByRole('link', { name: 'EAI 0004512' })).toHaveAttribute('href', '/portfolio/policies/p-1');
 await expect(card.getByText('EAI 0003977')).toBeVisible();
 await expect(card.getByText('p-1')).toHaveCount(0);
 await expect(card.locator('thead')).not.toContainText('policy_id');
 await card.locator('thead').getByRole('button', { name: /^Премия, сум/ }).first().click();
 await expect(card.getByRole('link', { name: 'EAI 0004498' })).toHaveAttribute('href', '/portfolio/policies/p-2');
});
