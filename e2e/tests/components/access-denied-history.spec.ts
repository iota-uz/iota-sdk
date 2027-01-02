import { expect, test } from '../../fixtures/test';
import { readFile } from 'node:fs/promises';
import path from 'node:path';

const assets = path.resolve(__dirname, '../../../modules/core/presentation/assets');
const scripts = '<script src="/assets/js/lib/htmx.min.js"></script><script type="module" src="/assets/js/alpine.js"></script>';

// A boosted app shell: the access request page answers 403 with the SDK
// header and opts out of history snapshots, like the real request page.
async function serve(page: import('@playwright/test').Page, restores: string[], loads: string[]) {
	await page.route('http://sdk-fixture.test/**', async (route) => {
		const request = route.request();
		const url = new URL(request.url());
		if (url.pathname.startsWith('/assets/')) {
			await route.fulfill({ contentType: 'text/javascript', body: await readFile(path.join(assets, url.pathname.slice('/assets/'.length))) });
			return;
		}
		const headers = request.headers();
		if (headers['hx-history-restore-request']) restores.push(url.pathname);
		else if (!headers['hx-request']) loads.push(url.pathname);
		const shell = (main: string) => `<html><head>${scripts}</head><body hx-boost="true"><nav><a href="/request">Request</a> <a href="/other">Other</a></nav><main>${main}</main></body></html>`;
		if (url.pathname === '/request') {
			await route.fulfill({
				status: 403,
				contentType: 'text/html',
				headers: { 'X-Iota-Access-Denied': 'page' },
				body: shell('<section data-access-denied="page" hx-history="false"><h1>Access denied</h1></section>'),
			});
			return;
		}
		await route.fulfill({ contentType: 'text/html', body: shell(`<h1>Page ${url.pathname}</h1>`) });
	});
}

// Regression (review): htmx drops a 403 answer to a history cache miss without
// beforeSwap, so Back to the request page kept the previous page's content
// under the request URL. Falsely green if the restore were never refetched.
test('history restore of the denied request page shows the 403 screen', async ({ page }) => {
	const restores: string[] = [];
	const loads: string[] = [];
	await serve(page, restores, loads);
	await page.goto('http://sdk-fixture.test/home');
	await expect(page.locator('h1')).toHaveText('Page /home');
	await page.waitForFunction(() => (window as unknown as { htmx?: unknown }).htmx !== undefined);

	await page.getByRole('link', { name: 'Request' }).click();
	await expect(page.locator('h1')).toHaveText('Access denied');
	await page.getByRole('link', { name: 'Other' }).click();
	await expect(page.locator('h1')).toHaveText('Page /other');

	await page.goBack();
	await expect(page).toHaveURL(/\/request$/);
	await expect(page.locator('h1')).toHaveText('Access denied');
	expect(restores).toEqual(['/request']);
	expect(loads).toEqual(['/home', '/request']);
});
