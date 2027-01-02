import { expect, test as base, type Page, type Request } from '@playwright/test';
import { execFileSync, spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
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

const scroller = (page: Page) => page.locator('[data-register-body] .table-scroll-wrap > [x-ref="sc"]');
const box = async (page: Page, selector: string) => (await page.locator(selector).boundingBox())!;

test('the bar of a wide table keeps its height and leaves the rows visible', async ({ page, fixtureURL }) => {
	await page.goto(`${fixtureURL}/?lang=en&wide=1`);
	const bar = page.locator('[data-register-body] .proxy-scrollbar');
	await expect(bar).toBeVisible();
	await expect.poll(async () => (await bar.boundingBox())!.height).toBeLessThan(20);
	const cell = (await rows(page).nth(3).locator('td').first().boundingBox())!;
	const covered = await page.evaluate(([x, y]) => !!document.elementFromPoint(x, y)?.closest('.proxy-scrollbar'), [cell.x + 20, cell.y + cell.height / 2]);
	expect(covered).toBe(false);
});

test('a refresh keeps the place in the table, a new search starts from the top', async ({ page, fixtureURL }) => {
	await page.goto(`${fixtureURL}/?lang=en&wide=1`);
	await expect(rows(page)).toHaveCount(25);
	const place = () => scroller(page).evaluate((element) => [element.scrollLeft, element.scrollTop]);
	await scroller(page).evaluate((element) => element.scrollTo(300, 200));
	await expect.poll(place).toEqual([300, 200]);

	await rows(page).first().evaluate((row) => { row.id = 'old-row'; });
	await page.evaluate(() => document.body.dispatchEvent(new CustomEvent('policies-changed')));
	await expect(page.locator('#old-row')).toHaveCount(0);
	await expect.poll(place).toEqual([300, 200]);

	await search(page).fill('EEIU');
	await expect.poll(place).toEqual([300, 0]);
});

test('a register without search and filters has one settings button', async ({ page, fixtureURL }) => {
	const gear = page.getByRole('button', { name: 'Table settings' }).and(page.locator(':visible'));
	for (const width of [1366, 390]) {
		await page.setViewportSize({ width, height: 800 });
		await page.goto(`${fixtureURL}/?lang=en&bare=1`);
		await expect(rows(page).first()).toBeVisible();
		await expect(gear).toHaveCount(1);
	}
	await page.setViewportSize({ width: 1366, height: 800 });
	await page.getByRole('columnheader', { name: 'Номер полиса' }).click();
	await expect(page.locator('[data-table-sort="number"]')).toHaveCount(1);
	await expect(gear).toHaveCount(1);
});

test('an empty list shows the text of the host, and a search its own', async ({ page, fixtureURL }) => {
	await page.goto(`${fixtureURL}/empty?lang=en`);
	await expect(page.getByText('Полисов пока нет')).toBeVisible();
	await search(page).fill('no');
	await expect(page.getByText('Nothing found').filter({ visible: true })).toBeVisible();
	await page.getByRole('button', { name: 'Clear search' }).click();
	await expect(page.getByText('Полисов пока нет')).toBeVisible();
	await page.goto(`${fixtureURL}/?lang=en&empty=1`);
	await expect(page.locator('[data-own-empty]')).toHaveText('Все полисы сверены');
	await expect(page.getByRole('alert')).toHaveCount(0);
});

test('a placeholder loads the table and is not an alert', async ({ page, fixtureURL }) => {
	await page.goto(`${fixtureURL}/?lang=en&deferred=1`);
	await expect(page.locator('[data-deferred]')).toBeVisible();
	await expect(page.locator('[data-register-body] table')).toHaveCount(0);
	await expect(page.getByRole('alert')).toHaveCount(0);
	await expect(rows(page)).toHaveCount(25);
	await expect(page.locator('[data-deferred]')).toHaveCount(0);
});

test('a new search aborts the one still running', async ({ page, fixtureURL }) => {
	await page.goto(`${fixtureURL}/?lang=en`);
	const release: (() => void)[] = [];
	await page.route(/Search=slow/, async (route) => {
		await new Promise<void>((resolve) => release.push(resolve));
		await route.continue().catch(() => undefined);
	});
	const aborted = page.waitForEvent('requestfailed', (request) => request.url().includes('Search=slow'));
	await search(page).fill('slow');
	await expect.poll(() => release.length).toBe(1);
	await search(page).fill('Клиент 1');
	await aborted;
	await expect(rows(page)).toHaveCount(10);
	release.forEach((resolve) => resolve());
});

test('a locked action inside the register sends its own request', async ({ page, fixtureURL }) => {
	await page.goto(`${fixtureURL}/?lang=en&locked=1&Search=EEIU`);
	const sent = page.waitForRequest((request) => request.method() === 'POST', { timeout: 5_000 });
	await page.getByRole('button', { name: 'Request access' }).click();
	const request = await sent;
	expect(new URL(request.url()).pathname).toBe('/access-requests');
	const fields = new URLSearchParams(request.postData() ?? '');
	expect(fields.get('action')).toBe('Policy.Create');
	expect(fields.has('Search')).toBe(false);
	await expect(page.locator('[data-access-request-status="pending"]')).toBeVisible();

	await search(page).fill('Клиент 1');
	await expect(rows(page)).toHaveCount(10);
});

for (const [name, value] of Object.entries({
	'hx-encoding': 'multipart/form-data',
	'hx-select': '#absent',
	'hx-confirm': 'Save the record?',
	'hx-prompt': 'Reason',
	'hx-push-url': '/pushed',
	'hx-replace-url': '/replaced',
})) {
	test(`a locked action takes no ${name} from the form around it`, async ({ page, fixtureURL }) => {
		await page.goto(`${fixtureURL}/?lang=en&locked=1`);
		const button = page.getByRole('button', { name: 'Request access' });
		await button.evaluate((node, [attr, content]) => {
			// The register sets hx-push-url itself, which would hide the one under test.
			document.querySelectorAll('[data-register], [data-register-actions]').forEach((parent) => parent.removeAttribute('hx-push-url'));
			node.closest('form')!.setAttribute(attr, content);
		}, [name, value]);
		const address = page.url();
		const sent = page.waitForRequest((request) => request.method() === 'POST', { timeout: 5_000 });
		await button.click();
		expect((await sent).headers()['content-type']).toBe('application/x-www-form-urlencoded');
		await expect(page.locator('[data-access-request-status="pending"]')).toBeVisible();
		expect(await page.evaluate(() => location.href)).toBe(address);
	});
}

test('a locked action takes no hx-select-oob from the form around it', async ({ page, fixtureURL }) => {
	await page.route('**/access-requests', async (route) => {
		const response = await route.fetch();
		await route.fulfill({ response, body: `${await response.text()}<p id="total">from the response</p>` });
	});
	await page.goto(`${fixtureURL}/?lang=en&locked=1`);
	const button = page.getByRole('button', { name: 'Request access' });
	await button.evaluate((node) => {
		const form = node.closest('form')!;
		form.setAttribute('hx-select-oob', '#total');
		form.insertAdjacentHTML('beforebegin', '<p id="total">of the page</p>');
	});
	await button.click();
	await expect(page.locator('[data-access-request-status="pending"]')).toBeVisible();
	await expect(page.getByText('of the page', { exact: true })).toBeAttached();
});

test('a date range starts from the first row', async ({ page, fixtureURL }) => {
	await page.goto(`${fixtureURL}/?lang=en&wide=1`);
	await scroller(page).evaluate((element) => element.scrollTo(300, 200));
	await rows(page).first().evaluate((row) => { row.id = 'old-row'; });
	await page.evaluate(() => {
		const { htmx } = window as unknown as { htmx: { trigger(element: Element, name: string): void } };
		htmx.trigger(document.querySelector('form[data-register]')!, 'dateRangeChange');
	});
	await expect(page.locator('#old-row')).toHaveCount(0);
	await expect.poll(() => scroller(page).evaluate((element) => [element.scrollLeft, element.scrollTop])).toEqual([300, 0]);
});

// A host compiles its own theme from the SDK templates, without iota.css.
test('the rows scroll inside the panel under the theme of a host', async ({ page, fixtureURL }) => {
	const root = path.resolve(__dirname, '../../..');
	const dir = await mkdtemp(path.join(tmpdir(), 'register-theme-'));
	try {
		await writeFile(path.join(dir, 'in.css'), `@config "${root}/tailwind.config.js";\n@import "${root}/node_modules/tailwindcss/index.css" source(none);\n@source "${root}/components/**/*.templ";\n`);
		execFileSync('pnpm', ['exec', 'tailwindcss', '--input', path.join(dir, 'in.css'), '--output', path.join(dir, 'out.css')], { cwd: root, stdio: 'pipe' });
		await page.route('**/main.min.css', (route) => route.fulfill({ path: path.join(dir, 'out.css') }));
		await page.goto(`${fixtureURL}/?lang=en`);
		await expect(rows(page)).toHaveCount(25);
		const panel = await box(page, '[data-register-panel]');
		const table = (await scroller(page).boundingBox())!;
		expect(table.y + table.height).toBeLessThanOrEqual(panel.y + panel.height);
		expect(await scroller(page).evaluate((element) => element.scrollHeight > element.clientHeight)).toBe(true);
	} finally {
		await rm(dir, { recursive: true });
	}
});
