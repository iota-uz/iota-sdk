import { expect, test as base, type Page, type Response } from '@playwright/test';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import path from 'node:path';
import { createInterface } from 'node:readline';

const allowedFrameOrigin = 'https://allowed-frame.example.test';
const otherFrameOrigin = 'https://other-frame.example.test';

const test = base.extend<object, { fixtureURL: string }>({
	fixtureURL: [async ({}, use) => {
		const child = spawn('go', ['run', './e2e/fixtures/nonce-csp'], {
			cwd: path.resolve(__dirname, '../../..'),
			env: { ...process.env, CSP_FIXTURE_FRAME_ORIGIN: allowedFrameOrigin },
			detached: true,
			stdio: ['ignore', 'pipe', 'inherit'],
		});
		const lines = createInterface({ input: child.stdout });
		const stopped = once(child, 'close');
		try {
			const url = await Promise.race([
				once(lines, 'line').then(([line]) => String(line)),
				stopped.then(([code]) => { throw new Error(`CSP fixture exited with code ${code}`); }),
			]);
			await use(url);
		} finally {
			lines.close();
			if (child.pid && child.exitCode === null && child.signalCode === null) {
				process.kill(-child.pid, 'SIGTERM');
			}
			await stopped;
		}
	}, { scope: 'worker', timeout: 180_000 }],
});

test('enforced CSP allows configured child frames and blocks other origins and cross-origin parents', async ({ page, fixtureURL }) => {
	await page.route(`${allowedFrameOrigin}/child`, route => route.fulfill({
		contentType: 'text/html',
		body: '<h1>Allowed child</h1>',
	}));
	await page.route(`${otherFrameOrigin}/child`, route => route.fulfill({
		contentType: 'text/html',
		body: '<h1>Unconfigured child</h1>',
	}));

	await page.addInitScript(() => {
		document.addEventListener('securitypolicyviolation', event => {
			if (event.effectiveDirective === 'frame-src' && event.disposition === 'enforce') {
				document.documentElement.dataset.blockedFrame = new URL(event.blockedURI).origin;
			}
		});
	});
	policyNonce(await page.goto(fixtureURL));
	await page.evaluate(({ allowedFrameOrigin, otherFrameOrigin }) => {
		for (const [id, src] of [
			['same-origin', '/forbidden'],
			['allowed', `${allowedFrameOrigin}/child`],
			['unconfigured', `${otherFrameOrigin}/child`],
		]) {
			const frame = document.createElement('iframe');
			frame.id = id;
			frame.src = src;
			document.body.append(frame);
		}
	}, { allowedFrameOrigin, otherFrameOrigin });

	await expect(page.frameLocator('#same-origin').getByRole('heading', { name: "You don't have access to this page" })).toBeVisible();
	await expect(page.frameLocator('#allowed').getByRole('heading', { name: 'Allowed child' })).toBeVisible();
	await expect(page.locator('html')).toHaveAttribute('data-blocked-frame', otherFrameOrigin);

	await page.route(`${allowedFrameOrigin}/parent`, route => route.fulfill({
		contentType: 'text/html',
		body: `<iframe src="${fixtureURL}/forbidden"></iframe>`,
	}));
	const ancestorViolation = page.waitForEvent('console', {
		predicate: message => message.type() === 'error' && /frame-ancestors 'self'/.test(message.text()),
	});
	await page.goto(`${allowedFrameOrigin}/parent`);
	await ancestorViolation;
	await expect.poll(() => page.mainFrame().childFrames()[0]?.url()).toBe('chrome-error://chromewebdata/');
});

function policyNonce(response: Response | null): string {
	const policy = response?.headers()['content-security-policy'];
	const scriptPolicy = policy?.split(';').find(directive => directive.trim().startsWith('script-src '));
	expect(scriptPolicy).toBeDefined();
	expect(scriptPolicy).not.toMatch(/unsafe-inline|unsafe-hashes/);
	const nonce = scriptPolicy?.match(/'nonce-([^']+)'/)?.[1];
	expect(nonce).toBeTruthy();
	return nonce!;
}

async function dropFile(page: Page, id: string, name: string, contents = 'sample') {
	const transfer = await page.evaluateHandle(({ name, contents }) => {
		const data = new DataTransfer();
		data.items.add(new File([contents], name, { type: 'text/plain' }));
		return data;
	}, { name, contents });
	try {
		await page.locator(`[data-iota-upload-drop="${id}"]`).dispatchEvent('drop', { dataTransfer: transfer });
	} finally {
		await transfer.dispose();
	}
}

test('theme, file chooser, upload and removal work under enforced CSP', async ({ page, fixtureURL }) => {
	await page.emulateMedia({ colorScheme: 'light' });
	policyNonce(await page.goto(fixtureURL));
	await page.locator('label[for="theme-light"]').click();
	await page.locator('label[for="theme-dark"]').click();
	await expect(page.locator('html')).toHaveClass(/\bdark\b/);
	await page.reload();
	await expect(page.locator('#theme-dark')).toBeChecked();

	const chooserReady = page.waitForEvent('filechooser');
	await page.getByRole('button', { name: 'Browse files' }).click();
	const chooser = await chooserReady;
	await chooser.setFiles({ name: 'receipt.txt', mimeType: 'text/plain', buffer: Buffer.from('receipt') });
	await expect(page.getByText('receipt.txt')).toBeVisible();
	await expect(page.locator('input[name="attachments"]')).toHaveValue('42');
	await expect(page.locator('input[name="attachments"]')).toHaveAttribute('form', 'fixture-form');
	await expect(page.locator('#initial-file')).toHaveValue('');
	await page.getByRole('button', { name: 'Remove file' }).click();
	await expect(page.locator('input[name="attachments"]')).toHaveCount(0);
});

test('first HTMX swap loads SDK behavior without authorizing injected handlers or fragment scripts', async ({ page, fixtureURL }) => {
	await page.addInitScript(() => {
		document.addEventListener('securitypolicyviolation', event => {
			if (event.effectiveDirective === 'script-src-attr' || event.effectiveDirective === 'script-src-elem') {
				const key = event.effectiveDirective === 'script-src-attr' ? 'blockedAttributes' : 'blockedScripts';
				document.documentElement.dataset[key] = String(Number(document.documentElement.dataset[key] || 0) + 1);
			}
		});
	});
	const documentNonce = policyNonce(await page.goto(`${fixtureURL}/?without-upload`));
	expect(await page.evaluate(() => '__upload' in window)).toBe(false);
	const fragmentReady = page.waitForResponse(response => response.url() === `${fixtureURL}/fragment`);
	await page.getByRole('button', { name: 'Load attachment form' }).click();
	const fragment = await fragmentReady;
	const fragmentNonce = policyNonce(fragment);
	expect(fragmentNonce).not.toBe(documentNonce);
	expect(await fragment.text()).toContain(`nonce="${fragmentNonce}"`);
	await expect.poll(() => page.evaluate(() => '__upload' in window)).toBe(true);
	// The script runs on insertion; htmx binds the inserted input when it settles.
	await expect(page.locator('#fragment .htmx-added')).toHaveCount(0);

	await dropFile(page, 'swapped-file', 'large.txt', 'a'.repeat(64));
	await expect(page.getByRole('alert')).toHaveText(/large.txt.*too large/);
	await dropFile(page, 'swapped-file', 'drop.txt');
	await expect(page.getByText('drop.txt')).toBeVisible();
	await expect(page.getByRole('alert')).toBeHidden();
	await page.getByRole('button', { name: 'Remove file' }).click();
	await expect(page.getByText('drop.txt')).toHaveCount(0);

	const field = page.getByRole('group', { name: 'Translations' });
	await field.getByRole('button', { name: 'Add Language' }).click();
	await field.locator('.locale-value').last().fill('Hola');
	await expect(field.locator('input[name="translations"]')).toHaveValue('{"es":"Hola"}');
	page.once('dialog', dialog => dialog.accept());
	await field.getByTitle('Remove this language').last().click();
	await expect(field.locator('input[name="translations"]')).toHaveValue('{}');

	await page.getByRole('button', { name: 'Injected handler' }).click();
	await expect(page.locator('html')).toHaveAttribute('data-blocked-attributes', '2');
	await expect(page.locator('html')).toHaveAttribute('data-blocked-scripts', '1');
	expect(await page.locator('body').evaluate(body => ({
		click: body.dataset.nativeClick,
		error: body.dataset.nativeError,
		script: body.dataset.fragmentInline,
	}))).toEqual({ click: undefined, error: undefined, script: undefined });

	await page.getByRole('button', { name: 'Load transfer' }).click();
	const transfer = page.locator('form[data-iota-transfer-form]');
	await transfer.locator('select').selectOption('2');
	await transfer.locator('input[name="Amount"]').fill('20');
	await transfer.locator('input[name="ExchangeRate"]').fill('1.5');
	await expect(transfer.locator('input[name="DestinationAmount"]')).toHaveValue('30.00');
	await transfer.locator('input[name="DestinationAmount"]').fill('40');
	await expect(transfer.locator('input[name="ExchangeRate"]')).toHaveValue('2.000000');
	await transfer.locator('select').selectOption('3');
	await expect(transfer.locator('[data-iota-transfer-exchange]')).toBeHidden();
	await expect(transfer.locator('input[name="IsExchange"]')).toHaveValue('false');
});

test('recovery actions print and copy scoped codes, then navigate and go back', async ({ page, context, fixtureURL }) => {
	await context.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: fixtureURL });
	await page.addInitScript(() => {
		window.print = () => { document.body.dataset.printed = 'yes'; };
	});
	policyNonce(await page.goto(`${fixtureURL}/recovery`));
	await page.locator('[data-iota-print]').click();
	await expect(page.locator('body')).toHaveAttribute('data-printed', 'yes');
	await Promise.all([
		page.waitForEvent('dialog').then(dialog => dialog.accept()),
		page.locator('[data-iota-copy-recovery-codes]').click(),
	]);
	expect(await page.evaluate(() => navigator.clipboard.readText())).toBe('test-one\ntest-two');
	await page.getByRole('link', { name: 'Continue' }).click();
	await expect(page).toHaveURL(`${fixtureURL}/forbidden`);
	await page.getByRole('button', { name: 'Go Back' }).click();
	await expect(page).toHaveURL(`${fixtureURL}/recovery`);
});

test('swapped multilingual controls wait for their runtime and preserve untouched translations', async ({ page, fixtureURL }) => {
	let releaseRuntime!: () => void;
	const runtimeGate = new Promise<void>(resolve => { releaseRuntime = resolve; });
	await page.route(/\/assets\/js\/multilang-input-.*\.js$/, async route => {
		await runtimeGate;
		await route.continue();
	});
	await page.goto(`${fixtureURL}/?without-upload&prefilled`);
	await page.getByRole('button', { name: 'Load attachment form' }).click();
	const field = page.getByRole('group', { name: 'Translations' });
	const add = field.getByRole('button', { name: 'Add Language' });
	const hidden = field.locator('input[name="translations"]');
	const readTranslations = () => hidden.inputValue().then(value => JSON.parse(value));
	try {
		await expect(add).toBeDisabled();
		await expect(field.locator('.multilang-inputs')).toHaveAttribute('inert', '');
	} finally {
		releaseRuntime();
	}
	await expect(add).toBeEnabled();
	expect(await readTranslations()).toEqual({ en: '  Hello  ', ru: 'Привет' });
	await add.click();
	await expect(field.locator('.locale-row')).toHaveCount(5);

	const original = field.locator('.locale-row').filter({ has: page.getByPlaceholder('en', { exact: true }) }).first();
	const renamed = field.locator('.locale-row').filter({ has: page.getByPlaceholder('ru', { exact: true }) });
	await renamed.locator('.locale-code').fill('en');
	await renamed.locator('.locale-code').press('Tab');
	await expect(field.getByText('Duplicate language code')).toHaveCount(2);
	expect(await readTranslations()).toEqual({ en: 'Hello', ru: 'Привет' });
	await Promise.all([
		page.waitForEvent('dialog').then(dialog => dialog.accept()),
		original.getByTitle('Remove this language').click(),
	]);
	await expect(field.getByText('Duplicate language code')).toHaveCount(0);
	expect(await readTranslations()).toEqual({ en: 'Привет' });
});

test('search select reloads for the selected label and reports invalid endpoints', async ({ page, fixtureURL }) => {
	policyNonce(await page.goto(`${fixtureURL}/search-select`));
	const search = page.getByPlaceholder('Search fruit');
	await search.fill('ap');
	await expect(page.getByText('Apricot', { exact: true })).toBeVisible();
	await page.getByText('Apple', { exact: true }).click();
	await expect(search).toHaveValue('Apple');
	await expect(page.locator('input[name="fruit"]')).toHaveValue('1');
	const refreshed = page.waitForResponse(response => new URL(response.url()).searchParams.get('q') === 'Apple');
	await search.focus();
	await refreshed;
	await expect(page.getByText('Apple', { exact: true })).toBeVisible();
	await expect(page.getByText('Apricot', { exact: true })).toHaveCount(0);
	await page.getByPlaceholder('Invalid search').fill('ab');
	await expect(page.getByText('Error loading results.', { exact: true })).toBeVisible();
});

test('a chart refresh preserves formatters, legend state and drilldown under enforced CSP', async ({ page, fixtureURL }) => {
	await page.addInitScript(() => {
		document.addEventListener('securitypolicyviolation', event => {
			if (event.effectiveDirective === 'script-src-elem' && event.blockedURI === 'inline') {
				document.documentElement.dataset.chartInlineBlocked = 'yes';
			}
		});
	});
	const documentNonce = policyNonce(await page.goto(`${fixtureURL}/chart`));
	const result = page.locator('#chart-result');
	const bars = result.locator('.apexcharts-bar-area');
	const renewed = result.locator('.apexcharts-legend-series').filter({ hasText: 'Renewed' });
	const output = page.locator('#chart-selection');

	await expect(result.getByText('12 policies', { exact: true })).toBeVisible();
	await bars.first().click();
	await expect(output).toHaveText('Selected initial bar');
	await expect(page.locator('html')).not.toHaveAttribute('data-chart-inline-blocked');
	await renewed.click();
	await expect(renewed).toHaveClass(/apexcharts-inactive-legend/);

	const fragmentReady = page.waitForResponse(response => response.url() === `${fixtureURL}/chart-fragment`);
	await page.getByRole('button', { name: 'Refresh chart' }).click();
	const fragment = await fragmentReady;
	expect(fragment.request().headers()['hx-request']).toBe('true');
	const fragmentNonce = policyNonce(fragment);
	expect(fragmentNonce).not.toBe(documentNonce);
	expect(await fragment.text()).toContain(`nonce="${fragmentNonce}"`);

	await expect(result.getByText('24 policies', { exact: true })).toBeVisible();
	await expect(renewed).toHaveClass(/apexcharts-inactive-legend/);
	const canvas = await result.locator('.apexcharts-canvas').elementHandle();
	try {
		await result.evaluate(root => document.dispatchEvent(new CustomEvent('sdk:rerenderCharts', { detail: { root } })));
		await expect.poll(() => canvas.evaluate(element => element.isConnected)).toBe(false);
		await expect(renewed).toHaveClass(/apexcharts-inactive-legend/);
	} finally {
		await canvas.dispose();
	}
	await renewed.click();
	await expect(renewed).not.toHaveClass(/apexcharts-inactive-legend/);
	await bars.first().click();
	await expect(output).toHaveText('Selected 24');

	await expect(page.locator('html')).toHaveAttribute('data-chart-inline-blocked', 'yes');
	await expect(page.locator('body')).not.toHaveAttribute('data-chart-fragment-inline');
});

for (const name of ['forbidden', 'not-found']) {
	test(`the last action of the standalone ${name} page is reachable on a short screen`, async ({ page, fixtureURL }) => {
		await page.setViewportSize({ width: 700, height: 300 });
		await page.goto(`${fixtureURL}/${name}`);
		await page.mouse.move(350, 150);
		await page.mouse.wheel(0, 3000);
		await expect(page.locator('main, body').first().locator('section a:visible, section button:visible').last()).toBeInViewport({ ratio: 1 });
	});
}

test('Home returns to a 403 page once the access request is sent', async ({ page, fixtureURL }) => {
	await page.goto(`${fixtureURL}/forbidden-request`);
	const home = page.locator('[data-access-denied-home] a');
	await expect(page.locator('[data-access-request-submit]')).toBeVisible();
	await expect(home).toBeHidden();
	await page.locator('[data-access-request-submit]').click();
	await expect(page.locator('[data-access-request-status="pending"]')).toHaveCount(1);
	await expect(home).toBeVisible();
});
