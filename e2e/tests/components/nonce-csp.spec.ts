import { expect, test as base, type Page, type Response } from '@playwright/test';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import path from 'node:path';
import { createInterface } from 'node:readline';

const test = base.extend<object, { fixtureURL: string }>({
	fixtureURL: [async ({}, use) => {
		const child = spawn('go', ['run', './e2e/fixtures/nonce-csp'], {
			cwd: path.resolve(__dirname, '../../..'),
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
