import { deflateSync } from 'zlib';
import { Locator, Page } from '@playwright/test';
import { test, expect } from '../../fixtures/test';
import { login } from '../../fixtures/auth';
import { resetTestDatabase } from '../../fixtures/test-data';

const crcTable = Array.from({ length: 256 }, (_, n) => {
	let c = n;
	for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
	return c >>> 0;
});

function crc32(buf: Buffer): number {
	let c = 0xffffffff;
	for (const b of buf) c = crcTable[(c ^ b) & 0xff] ^ (c >>> 8);
	return (c ^ 0xffffffff) >>> 0;
}

function chunk(type: string, data: Buffer): Buffer {
	const len = Buffer.alloc(4);
	len.writeUInt32BE(data.length);
	const body = Buffer.concat([Buffer.from(type, 'ascii'), data]);
	const crc = Buffer.alloc(4);
	crc.writeUInt32BE(crc32(body));
	return Buffer.concat([len, body, crc]);
}

// solidPNG encodes a size×size RGB image of one colour.
function solidPNG(size: number, [r, g, b]: [number, number, number]): Buffer {
	const header = Buffer.alloc(13);
	header.writeUInt32BE(size, 0);
	header.writeUInt32BE(size, 4);
	header[8] = 8;
	header[9] = 2;
	const row = Buffer.concat([Buffer.from([0]), Buffer.from(Array.from({ length: size }, () => [r, g, b]).flat())]);
	const pixels = Buffer.concat(Array.from({ length: size }, () => row));
	return Buffer.concat([
		Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
		chunk('IHDR', header),
		chunk('IDAT', deflateSync(pixels)),
		chunk('IEND', Buffer.alloc(0)),
	]);
}

// A logo whose left half is painted only by its <style> block and whose right
// half only by an embedded data: raster image.
const styledLogo = `<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" width="200" height="100" viewBox="0 0 200 100">
	<style>.fill { fill: #ff0000; }</style>
	<rect class="fill" x="0" y="0" width="100" height="100"/>
	<image x="100" y="0" width="100" height="100" preserveAspectRatio="none" href="data:image/png;base64,${solidPNG(4, [0, 0, 255]).toString('base64')}"/>
</svg>`;

const scriptedLogo = `<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><script>alert(1)</script><rect width="10" height="10"/></svg>`;

// pixelAt draws a rendered <img> onto a canvas and reads one pixel.
async function pixelAt(img: Locator, fx: number, fy: number): Promise<number[]> {
	return img.evaluate(
		(img: HTMLImageElement, [x, y]) => {
			const canvas = document.createElement('canvas');
			canvas.width = img.naturalWidth;
			canvas.height = img.naturalHeight;
			const c = canvas.getContext('2d')!;
			c.drawImage(img, 0, 0);
			return Array.from(c.getImageData(Math.floor(canvas.width * x), Math.floor(canvas.height * y), 1, 1).data);
		},
		[fx, fy],
	);
}

function waitForUpload(page: Page, path: string) {
	return page.waitForResponse((r) => r.request().method() === 'POST' && new URL(r.url()).pathname === path);
}

test.describe('upload inputs nested in htmx forms', () => {
	test.describe.configure({ mode: 'serial' });

	test.beforeAll(async ({ request }) => {
		await resetTestDatabase(request, { reseedMinimal: true });
	});

	test.beforeEach(async ({ page }) => {
		await login(page, 'test@gmail.com', 'TestPass123!');
	});

	test('account avatar uploads, previews and persists; a non-image is refused', async ({ page }) => {
		const pageErrors: string[] = [];
		page.on('pageerror', (e) => pageErrors.push(e.message));
		await page.goto('/account');
		const form = page.getByTestId('account-profile-form');
		const fileInput = form.locator('input[type=file]');

		const first = waitForUpload(page, '/uploads/avatar');
		await fileInput.setInputFiles({ name: 'first.png', mimeType: 'image/png', buffer: solidPNG(32, [200, 0, 0]) });
		expect((await first).status()).toBe(200);
		await expect(form.locator('img[alt="first.png"]')).toBeVisible();

		// A second upload on the same input must still find its own target.
		const uploaded = waitForUpload(page, '/uploads/avatar');
		await fileInput.setInputFiles({ name: 'avatar.png', mimeType: 'image/png', buffer: solidPNG(32, [0, 128, 0]) });
		expect((await uploaded).status()).toBe(200);
		const preview = form.locator('img[alt="avatar.png"]');
		await expect(preview).toBeVisible();
		await expect(form.locator('img[alt="first.png"]')).toHaveCount(0);
		await expect.poll(() => preview.evaluate((img: HTMLImageElement) => img.naturalWidth)).toBeGreaterThan(0);
		const avatarID = await form.locator('input[type=hidden][name=AvatarID]').inputValue();
		expect(avatarID).not.toBe('');
		const avatarSrc = await preview.getAttribute('src');

		// A saved profile answers HX-Refresh, so the page reloads itself.
		const save = waitForUpload(page, '/account');
		const refreshed = page.waitForEvent('load');
		await form.getByTestId('account-profile-save').click();
		expect((await save).status()).toBe(200);
		await refreshed;
		const saved = page.getByTestId('account-profile-form');
		await expect(saved.locator('input[type=hidden][name=AvatarID]')).toHaveValue(avatarID);
		const avatar = saved.locator(`img[src="${avatarSrc}"]`).first();
		await expect(avatar).toBeVisible();
		await expect.poll(() => avatar.evaluate((img: HTMLImageElement) => img.complete && img.naturalWidth)).toBeGreaterThan(0);

		const refusedByServer = waitForUpload(page, '/uploads/avatar');
		await page.getByTestId('account-profile-form').locator('input[type=file]').setInputFiles({
			name: 'notes.png',
			mimeType: 'image/png',
			buffer: Buffer.from('plain text pretending to be an image'),
		});
		expect((await refusedByServer).status()).toBeGreaterThanOrEqual(400);
		await expect(page.getByTestId('account-profile-form').getByRole('alert').filter({ hasText: 'The file must be a PNG, JPEG, GIF or WebP image.' })).toBeVisible();

		await page.getByTestId('account-profile-form').locator('input[type=file]').setInputFiles({
			name: 'notes.txt',
			mimeType: 'text/plain',
			buffer: Buffer.from('plain text'),
		});
		await expect(page.getByTestId('account-profile-form').getByRole('alert').filter({ hasText: 'notes.txt' })).toBeVisible();
		expect(pageErrors).toEqual([]);
	});

	test('an upload keeps its own sync and fields inside a form with hx-sync, hx-vals and hx-headers', async ({ page }) => {
		const pageErrors: string[] = [];
		page.on('pageerror', (e) => pageErrors.push(e.message));
		await page.goto('/account');
		const form = page.getByTestId('account-profile-form');
		// The form gets the request settings a consumer's form may carry. htmx
		// reads them when a request is issued.
		await form.evaluate((el) => {
			el.setAttribute('hx-sync', 'this:drop');
			el.setAttribute('hx-vals', JSON.stringify({ formKey: 'form', _id: 'not-the-input', _name: 'NotAvatarID' }));
			el.setAttribute('hx-headers', JSON.stringify({ 'X-Consumer-Token': 'kept' }));
		});

		// Hold the form's own request in flight.
		let releaseSave: () => void = () => {};
		const saveHeld = new Promise<void>((resolve) => (releaseSave = resolve));
		await page.route('**/account', async (route) => {
			if (route.request().method() !== 'POST') return route.continue();
			await saveHeld;
			await route.abort();
		});
		const saveSent = page.waitForRequest((r) => r.method() === 'POST' && new URL(r.url()).pathname === '/account');
		await form.getByTestId('account-profile-save').click();
		await saveSent;

		// The input's own hx-sync governs it: the form's in-flight request does
		// not drop the upload.
		const uploaded = waitForUpload(page, '/uploads/avatar');
		await form.locator('input[type=file]').setInputFiles({ name: 'synced.png', mimeType: 'image/png', buffer: solidPNG(16, [0, 0, 200]) });
		const response = await uploaded;
		releaseSave();
		expect(response.status()).toBe(200);
		const request = response.request();
		// Consumer headers are inherited on purpose (a CSRF or tenant header set
		// on the page must reach the upload route).
		expect(request.headers()['x-consumer-token']).toBe('kept');
		// Inherited hx-vals cannot replace the input's own fields.
		const body = request.postDataBuffer()!.toString('latin1');
		expect(body).toMatch(/name="_name"\r\n\r\nAvatarID\r\n/);
		expect(body).not.toContain('not-the-input');
		expect(body).not.toContain('NotAvatarID');
		await expect(form.locator('img[alt="synced.png"]')).toBeVisible();
		expect(pageErrors).toEqual([]);
	});

	test('tenant logo accepts a clean SVG that renders in the sidebar and refuses a scripted one', async ({ page }) => {
		await page.goto('/settings/logo');
		const fullLogo = page.locator('#logo-form-fields input[type=file]').first();

		const uploaded = waitForUpload(page, '/uploads');
		await fullLogo.setInputFiles({ name: 'logo.svg', mimeType: 'image/svg+xml', buffer: Buffer.from(styledLogo) });
		expect((await uploaded).status()).toBe(200);
		const preview = page.locator('#logo-form-fields img[alt="logo.svg"]');
		await expect(preview).toBeVisible();
		await expect.poll(() => preview.evaluate((img: HTMLImageElement) => img.naturalWidth)).toBeGreaterThan(0);

		// The preview already carries LogoID; wait for the save itself before
		// reloading, or the sidebar may still show the previous logo.
		const saved = page.waitForResponse((r) => r.request().method() === 'POST' && new URL(r.url()).pathname === '/settings/logo');
		await page.locator('button[form=logo-form][type=submit]').click();
		const saveResponse = await saved;
		expect(saveResponse.status()).toBe(200);
		await saveResponse.finished();
		await expect(page.locator('#logo-form-fields input[type=hidden][name=LogoID]')).toHaveValue(/\d+/);
		await page.reload();

		const sidebarLogo = page.getByRole('link', { name: 'Logo', exact: true }).locator('img[width="150"]');
		await expect(sidebarLogo).toBeVisible();
		const src = await sidebarLogo.getAttribute('src');
		expect(src).toMatch(/\.svg$/);
		const served = await page.request.get(src!);
		expect(served.headers()['content-type']).toContain('image/svg+xml');
		expect(served.headers()['content-disposition']).toContain('attachment');
		expect(served.headers()['x-frame-options']).toBe('SAMEORIGIN');
		expect(served.headers()['content-security-policy']).toContain('sandbox');
		await expect.poll(() => sidebarLogo.evaluate((img: HTMLImageElement) => img.complete && img.naturalWidth)).toBeGreaterThan(0);
		expect(await pixelAt(sidebarLogo, 0.25, 0.5)).toEqual([255, 0, 0, 255]);
		expect(await pixelAt(sidebarLogo, 0.75, 0.5)).toEqual([0, 0, 255, 255]);

		const refused = waitForUpload(page, '/uploads');
		await page.locator('#logo-form-fields input[type=file]').nth(1).setInputFiles({
			name: 'scripted.svg',
			mimeType: 'image/svg+xml',
			buffer: Buffer.from(scriptedLogo),
		});
		expect((await refused).status()).toBeGreaterThanOrEqual(400);
		await expect(page.locator('#logo-form-fields').getByRole('alert').filter({ hasText: 'This SVG contains scripts' })).toBeVisible();
	});
});
