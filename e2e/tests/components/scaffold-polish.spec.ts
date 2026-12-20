import { execFileSync } from 'node:child_process';
import { readFile } from 'node:fs/promises';
import path from 'node:path';
import { expect, test } from '@playwright/test';

const root = path.resolve(__dirname, '../../..');
const cssPath = path.join(root, 'modules/core/presentation/assets/css/main.min.css');
let fixture: string;

test.beforeAll(() => {
	fixture = execFileSync('go', ['run', './e2e/fixtures/scaffold'], {
		cwd: root, encoding: 'utf8', timeout: 120_000,
	});
});

for (const width of [1366, 390]) {
	test(`kanban scroll and drawer focus at ${width}px in light and dark`, async ({ page }) => {
		await page.setViewportSize({ width, height: 768 });
		await page.route('http://sdk-fixture.test/**', async (route) => {
			await route.fulfill(route.request().url().endsWith('/sdk.css')
				? { contentType: 'text/css', body: await readFile(cssPath) }
				: { contentType: 'text/html', body: fixture });
		});
		await page.goto('http://sdk-fixture.test/');
		const board = page.locator('#case-board .overflow-x-auto').first();
		const surface = board.locator('..');
		const lastCard = page.getByText('Case 06');
		const opener = page.getByRole('button', { name: 'Open case details' });
		const close = page.getByRole('button', { name: 'Close', exact: true });

		let lightSurface = '';
		for (const theme of ['light', 'dark']) {
			await page.locator('html').evaluate((html, dark) => html.classList.toggle('dark', dark), theme === 'dark');
			const background = await surface.evaluate((node) => getComputedStyle(node).backgroundColor);
			if (theme === 'light') lightSurface = background;
			else expect(background).not.toBe(lightSurface);
			expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
			expect(await board.evaluate((node) => node.scrollWidth)).toBeGreaterThan(await board.evaluate((node) => node.clientWidth));
			await expect(lastCard).not.toBeInViewport();
			await board.evaluate((node) => { node.scrollLeft = node.scrollWidth; });
			await expect(lastCard).toBeInViewport();
			await board.evaluate((node) => { node.scrollLeft = 0; });

			await opener.focus();
			await page.keyboard.press('Enter');
			await expect(close).toBeVisible();
			if (!(await close.evaluate((button) => button === document.activeElement))) await page.keyboard.press('Tab');
			await expect(close).toBeFocused();
			await expect(close).not.toHaveCSS('box-shadow', 'none');
			await expect(close).toHaveCSS('outline-style', 'none');
			await page.keyboard.press('Escape');

			await opener.click();
			await close.hover();
			await page.mouse.down();
			await expect(close).toBeFocused();
			await expect(close).toHaveCSS('box-shadow', 'none');
			await expect(close).toHaveCSS('outline-style', 'none');
			await page.mouse.up();
			await expect(close).toBeHidden();
		}
	});
}
