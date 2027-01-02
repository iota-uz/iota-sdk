import { test, expect } from '../../fixtures/test';
import { login } from '../../fixtures/auth';

test('Spotlight close keeps a keyboard focus indicator in forced colors', async ({ page }) => {
	await page.setViewportSize({ width: 390, height: 844 });
	await page.emulateMedia({ forcedColors: 'active' });
	await login(page, 'test@gmail.com', 'TestPass123!');
	await page.goto('/account');

	await page.getByTestId('spotlight-trigger-mobile').press('Enter');
	const spotlight = page.getByRole('dialog', { name: 'Search' });
	await expect(spotlight.locator('input[x-ref="input"]')).toBeFocused();
	const close = spotlight.getByRole('button', { name: 'Close' });
	await close.focus();
	await expect(close).toBeFocused();
	await expect(close).toHaveCSS('outline-style', 'solid');
	await expect(close).toHaveCSS('outline-width', '2px');
});
