import { test, expect } from '../../fixtures/test';
import { login } from '../../fixtures/auth';
import { ADMIN, PASSWORD } from './inbox';

for (const viewport of [{ width: 1366, height: 768 }, { width: 390, height: 844 }]) {
	for (const theme of ['light', 'dark']) {
		test(`notifications scroll within the shell at ${viewport.width}px in ${theme} mode`, async ({ page }) => {
			await page.setViewportSize(viewport);
			await page.addInitScript(theme => localStorage.setItem('iota-theme', theme), theme);
			await login(page, ADMIN, PASSWORD);
			await page.goto('/automations/notifications');
			await expect(page.getByTestId('module').last()).toBeVisible();
			await expect.poll(() => page.evaluate(() => document.documentElement.classList.contains('dark'))).toBe(theme === 'dark');

			const outlet = page.locator('[data-iota-shell-outlet]');
			await outlet.evaluate(el => { el.scrollTop = el.scrollHeight; });
			await expect.poll(() => page.evaluate(() => {
				const root = document.scrollingElement!;
				return root.scrollHeight - root.clientHeight;
			})).toBe(0);
		});
	}
}
