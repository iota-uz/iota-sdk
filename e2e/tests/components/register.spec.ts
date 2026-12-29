import { expect, test as base, type Page, type Request } from '@playwright/test';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { readFile } from 'node:fs/promises';
import path from 'node:path';
import { createInterface } from 'node:readline';

const test = base.extend<object, { fixtureURL: string }>({
	fixtureURL: [async ({}, use) => {
		const child = spawn('go', ['run', './e2e/fixtures/register'], {
			cwd: path.resolve(__dirname, '../../..'),
			stdio: ['pipe', 'pipe', 'inherit'],
		});
		const lines = createInterface({ input: child.stdout });
		const stopped = once(child, 'close');
		try {
			await use(await Promise.race([
				once(lines, 'line').then(([line]) => String(line)),
				stopped.then(([code]) => { throw new Error(`register fixture exited with code ${code}`); }),
			]));
		} finally {
			lines.close();
			child.stdin.end();
			await stopped;
		}
	}, { scope: 'worker', timeout: 180_000 }],
});

test.use({ viewport: { width: 1366, height: 768 } });
test.setTimeout(20_000);

const rows = (page: Page) => page.locator('[data-register-body] tbody tr', { hasText: 'EEIU' });
const search = (page: Page) => page.locator('input[name="Search"]');
const scrollToEnd = (page: Page) => rows(page).last().scrollIntoViewIfNeeded();
const openExport = async (page: Page) => {
	await page.locator('[data-test-id="export-open"]').click();
	await expect(page.locator('[data-export-dialog] dialog')).toBeVisible();
};
const listRequests = (page: Page) => {
	const seen: URL[] = [];
	page.on('request', (request: Request) => {
		const url = new URL(request.url());
		if (url.pathname === '/' && request.headers()['hx-request']) seen.push(url);
	});
	return seen;
};

test('search keeps the focus, the sort and the toolbar', async ({ page, fixtureURL }) => {
	await page.goto(`${fixtureURL}/?lang=en`);
	const requests = listRequests(page);
	const header = page.getByRole('columnheader', { name: 'Номер полиса' });
	await header.click();
	await header.click();
	await expect(rows(page).first()).toContainText('EEIU 00065');

	await search(page).click();
	await page.keyboard.type('Клиент 1', { delay: 30 });
	await expect(rows(page)).toHaveCount(10);
	await expect(search(page)).toBeFocused();
	await expect(rows(page).first()).toContainText('EEIU 00019');
	expect(requests.at(-1)!.searchParams.get('order')).toBe('desc');

	await page.getByRole('button', { name: 'Clear search' }).click();
	await expect(rows(page)).toHaveCount(25);
	await expect(rows(page).first()).toContainText('EEIU 00065');
});

test('rows load on scroll, and a failed page is retried without losing rows', async ({ page, fixtureURL }) => {
	await page.goto(`${fixtureURL}/?lang=en&Search=EEIU`);
	const requests = listRequests(page);
	await page.request.get(`${fixtureURL}/fail?count=1`);
	await scrollToEnd(page);
	const retry = page.getByRole('button', { name: 'Retry' });
	await expect(retry).toBeVisible();
	await expect(rows(page)).toHaveCount(25);

	await retry.click();
	await expect(rows(page)).toHaveCount(50);
	await expect(retry).toBeHidden();
	await scrollToEnd(page);
	await expect(rows(page)).toHaveCount(65);
	expect(requests.every((url) => url.searchParams.get('Search') === 'EEIU')).toBe(true);
	await expect(page.locator('#infinite-scroll-spinner')).toBeHidden();
});

test('export downloads the chosen columns under the current filters and remembers the choice', async ({ page, fixtureURL }) => {
	await page.goto(`${fixtureURL}/?lang=en`);
	await search(page).fill('Клиент 1');
	await expect(rows(page)).toHaveCount(10);
	await openExport(page);
	await expect(page.locator('[data-test-id="export-count"]')).toContainText('10');
	await page.getByText('CSV', { exact: true }).click();
	const columns = page.locator('[data-export-dialog]').getByRole('group');
	await columns.getByText('Премия').click();
	await columns.getByText('Примечание').click();
	const [download] = await Promise.all([page.waitForEvent('download'), page.locator('[data-test-id="export-submit"]').click()]);
	expect(download.suggestedFilename()).toBe('Полисы.csv');
	expect(await readFile(await download.path(), 'utf8')).toBe('number,client,status,note\n10\n');
	await expect(page.locator('[data-export-dialog] dialog')).toBeHidden();

	await page.reload();
	await openExport(page);
	await expect(page.getByRole('radio', { name: 'CSV' })).toBeChecked();
	await expect(columns.getByLabel('Премия')).not.toBeChecked();
	await page.getByRole('button', { name: 'Clear all' }).click();
	await expect(page.locator('[data-test-id="export-submit"]')).toBeDisabled();
});

test('export shows the reason of a refusal and keeps the window open', async ({ page, fixtureURL }) => {
	await page.route('**/export/count*', (route) => route.fulfill({ json: { count: 1 } }));
	await page.goto(`${fixtureURL}/?lang=en&Search=broken`);
	await openExport(page);
	await page.locator('[data-test-id="export-submit"]').click();
	await expect(page.locator('[data-test-id="export-error"]')).toHaveText('Слишком много строк');
	await expect(page.locator('[data-export-dialog] dialog')).toBeVisible();
});

test('a filter cleared from the form does not come back from the address', async ({ page, fixtureURL }) => {
	await page.goto(`${fixtureURL}/?lang=en&Search=EEIU&f=status:is:active`);
	await expect(page.locator('form[data-register] [name="f"]')).toHaveCount(1);
	await page.evaluate(() => {
		document.querySelectorAll('form[data-register] [name="f"]').forEach((field) => field.remove());
	});
	const count = page.waitForRequest((request) => request.url().includes('/export/count'));
	await openExport(page);
	const query = new URL((await count).url()).searchParams;
	expect(query.has('f')).toBe(false);
	expect(query.get('Search')).toBe('EEIU');
});

test('a background export is queued, followed and listed', async ({ page, fixtureURL }) => {
	await page.goto(`${fixtureURL}/?lang=en&mode=background`);
	await openExport(page);
	const file = page.waitForEvent('download');
	await page.locator('[data-test-id="export-submit"]').click();
	const card = page.locator('[data-export-jobs] [data-export-job]');
	await expect(card).toHaveAttribute('data-status', 'pending');
	await expect(card).toHaveAttribute('data-status', 'ready', { timeout: 10_000 });
	expect((await file).suggestedFilename()).toContain('.xlsx');

	await openExport(page);
	await page.locator('[data-test-id="export-jobs-open"]').click();
	await expect(page.locator('[data-test-id="export-jobs"] [data-export-job]')).toHaveCount(2);
});

test('menus and the window work from the keyboard', async ({ page, fixtureURL }) => {
	await page.goto(`${fixtureURL}/?lang=en`);
	const add = page.getByRole('button', { name: 'Add', exact: true });
	await add.focus();
	await page.keyboard.press('Enter');
	await page.keyboard.press('ArrowDown');
	await expect(page.getByRole('menuitem', { name: /ОСАГО|каско/ }).first()).toBeVisible();
	await page.keyboard.press('Escape');
	await expect(page.getByRole('menuitem', { name: 'Полис ОСАГО' })).toBeHidden();
	await expect(add).toBeFocused();

	await page.locator('[data-test-id="export-open"]').focus();
	await page.keyboard.press('Enter');
	await expect(page.locator('[data-export-dialog] dialog')).toBeVisible();
	await page.keyboard.press('Escape');
	await expect(page.locator('[data-export-dialog] dialog')).toBeHidden();
	await expect(page.locator('[data-test-id="export-open"]')).toBeFocused();
});

test('the toolbar takes two rows on a phone and nothing overflows', async ({ page, fixtureURL }) => {
	await page.setViewportSize({ width: 390, height: 844 });
	await page.goto(`${fixtureURL}/?lang=en`);
	await expect(rows(page).first()).toBeVisible();
	const actions = await page.locator('[data-register-actions]').boundingBox();
	expect(actions!.height).toBeLessThan(48);
	expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390);
	for (const button of await page.locator('[data-register-actions] button:visible').all()) {
		await expect(button).toHaveAccessibleName(/\S/);
	}
});
