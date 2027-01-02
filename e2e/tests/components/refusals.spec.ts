import { execFileSync } from 'node:child_process';
import { readFile } from 'node:fs/promises';
import path from 'node:path';
import { expect, test } from '../../fixtures/test';

type Page = import('@playwright/test').Page;

const root = path.resolve(__dirname, '../../..');
const assets = path.join(root, 'modules/core/presentation/assets');
let fixture: string;

test.beforeAll(() => {
	fixture = execFileSync('go', ['run', './e2e/fixtures/scaffold', '-refusals'], { cwd: root, encoding: 'utf8', timeout: 120_000 });
});

test.use({ viewport: { width: 1366, height: 768 } });

type Answer = { status: number; body: string; delay?: number };

// Opens the board; answers decides what the server says to each move.
async function open(page: Page, answer: (form: URLSearchParams) => Answer = () => ({ status: 200, body: '' })) {
	const posts: URLSearchParams[] = [];
	await page.route('http://sdk-fixture.test/**', async (route) => {
		const { pathname } = new URL(route.request().url());
		if (route.request().method() === 'POST') {
			const form = new URLSearchParams(route.request().postData() ?? '');
			posts.push(form);
			const { status, body, delay = 0 } = answer(form);
			await new Promise((resolve) => { setTimeout(resolve, delay); });
			await route.fulfill({ status, contentType: 'text/plain; charset=utf-8', body });
		} else if (pathname === '/') {
			await route.fulfill({ contentType: 'text/html', body: fixture });
		} else {
			const type = pathname.endsWith('.js') ? 'text/javascript' : pathname.endsWith('.css') ? 'text/css' : 'application/octet-stream';
			await route.fulfill({ contentType: type, body: await readFile(path.join(assets, pathname.replace(/^\/assets\//, '/'))) });
		}
	});
	await page.goto('http://sdk-fixture.test/');
	await page.waitForFunction(() => '_x_dataStack' in (document.querySelector('[data-toast-container]') ?? {}));
	return posts;
}

const column = (page: Page, key: string) => page.locator(`#kanban-column-cards-${key}`);
const toast = (page: Page) => page.locator('[data-toast]');
// Drags in small steps: Sortable moves the card while the pointer travels.
async function move(page: Page, card: string, to: string) {
	const [from, target] = [await page.getByText(card, { exact: true }).boundingBox(), await column(page, to).boundingBox()];
	await page.mouse.move(from!.x + 40, from!.y + 20);
	await page.mouse.down();
	await page.mouse.move(target!.x + 60, target!.y + 15, { steps: 15 });
	await page.waitForTimeout(200);
	await page.mouse.move(target!.x + 62, target!.y + 16, { steps: 2 });
	await page.mouse.up();
	// Sortable ignores a card while its 150 ms animation runs.
	await page.waitForTimeout(250);
}

test('a refused card returns to its place and the reason is shown', async ({ page }) => {
	const posts = await open(page, () => ({ status: 422, body: 'Заявка уже согласована' }));
	await move(page, 'Case 01', '1');
	await expect(toast(page)).toContainText('Заявка уже согласована');
	await expect(column(page, '0')).toContainText('Case 01');
	await expect(column(page, '1')).not.toContainText('Case 01');
	expect(Object.fromEntries(posts[0]!)).toMatchObject({ cardKey: '0', cardOldCol: '0', cardNewCol: '1' });
});

test('a card dropped where it was posts nothing', async ({ page }) => {
	const posts = await open(page);
	await move(page, 'Case 02', '1');
	await move(page, 'Case 01', '1');
	await expect.poll(() => posts.length).toBe(1);
	expect(posts[0]!.get('cardKey')).toBe('0');
});

test('an accepted card stays', async ({ page }) => {
	await open(page);
	await move(page, 'Case 01', '1');
	await expect(column(page, '1')).toContainText('Case 01');
	await expect(toast(page)).toHaveCount(0);
});

test('only the refused one of two quick moves is undone', async ({ page }) => {
	const posts = await open(page, (form) => form.get('cardKey') === '0' ? { status: 409, body: 'Занято', delay: 1500 } : { status: 200, body: '' });
	await move(page, 'Case 01', '2');
	await move(page, 'Case 02', '2');
	await expect(toast(page)).toContainText('Занято');
	await expect(column(page, '0')).toContainText('Case 01');
	await expect(column(page, '2')).toContainText('Case 02');
	await expect.poll(() => posts.length).toBe(2);
});

test('a hook sends the moved card, and its failure is shown with the reason', async ({ page }) => {
	const posts = await open(page);
	const hook = (body: string) => page.evaluate((source) => { (window as never as { check: unknown }).check = new Function('ctx', source); }, body);
	await hook('return undefined');
	await move(page, 'Case 03', '1');
	await expect.poll(() => posts.map((form) => form.get('cardKey'))).toEqual(['2']);

	await hook(`return Promise.reject('Сначала приложите полис')`);
	await move(page, 'Case 04', '1');
	await expect(toast(page)).toContainText('Сначала приложите полис');
	await expect(column(page, '3')).toContainText('Case 04');

	await hook('return false');
	await move(page, 'Case 05', '1');
	await expect(column(page, '4')).toContainText('Case 05');
	expect(posts).toHaveLength(1);
	await expect(toast(page)).toHaveCount(1);
});

const notify = (page: Page, message: string, action?: { label: string; href: string }) =>
	page.evaluate((detail) => { window.dispatchEvent(new CustomEvent('notify', { detail })); }, { variant: 'error', title: 'Не сохранено', message, action });

test('a toast is above an open modal, can be used there, and outlives it', async ({ page }) => {
	await open(page);
	await page.getByRole('button', { name: 'Open case details' }).click();
	await notify(page, 'Причина');
	await expect(toast(page)).toBeInViewport();
	const onTop = () => toast(page).evaluate((node) => {
		const box = node.getBoundingClientRect();
		return node.contains(document.elementFromPoint(box.x + box.width / 2, box.y + box.height / 2));
	});
	await expect.poll(onTop).toBe(true);
	// The region has the size and place it has on the page, not the popover defaults.
	const box = (await page.locator('[data-toast-container]').boundingBox())!;
	expect(Math.round(box.x + box.width)).toBe(1366);
	expect(box.y).toBe(0);
	await expect(page.locator('[data-toast-container]')).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');

	await page.locator('#focus-drawer').evaluate((dialog: HTMLDialogElement) => { dialog.close(); });
	await expect(toast(page)).toBeVisible();
	await page.getByRole('button', { name: 'Open case details' }).click();
	await expect.poll(onTop).toBe(true);
	await toast(page).getByRole('button').click();
	await expect(toast(page)).toHaveCount(0);
	await expect(page.locator('#focus-drawer')).toBeVisible();
});

test('a toast survives a modal that htmx removes', async ({ page }) => {
	await open(page);
	await page.getByRole('button', { name: 'Open case details' }).click();
	await notify(page, 'Сохранено');
	await expect(toast(page)).toBeVisible();
	await page.evaluate(() => { (window as never as { htmx: { swap(t: string, c: string, s: object): void } }).htmx.swap('#focus-drawer', '', { swapStyle: 'outerHTML' }); });
	await expect(page.locator('#focus-drawer')).toHaveCount(0);
	await expect(toast(page)).toBeVisible();
});
