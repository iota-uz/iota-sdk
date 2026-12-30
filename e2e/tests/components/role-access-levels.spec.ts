import { readFile } from 'node:fs/promises';
import path from 'node:path';
import { expect, test } from '../../fixtures/test';

type Page = import('@playwright/test').Page;

const alpine = path.resolve(__dirname, '../../../modules/core/presentation/assets/js');

const permission = (id: string, checked: string[], level = '') =>
	`<input type="checkbox" name="Permissions[${id}]" data-permission-id="${id}" ${level && `data-permission-level="${level}"`} ${checked.includes(id) ? 'checked' : ''}>`;

// The markup contract of roles/levels.templ: a section with two levels.
// hidden counts granted permissions without a checkbox, missing lists levels
// that lack one.
function section(name: string, level: string, view: string[], manage: string[], checked: string[], { hidden = { view: 0, manage: 0 }, missing = '' } = {}) {
	const data = JSON.stringify({ level, granted: checked.length + hidden.view + hidden.manage, hidden }).replace(/"/g, '&quot;');
	const radios = ['none', 'view', 'manage'].map((value) => `<label><input type="radio" form="${name}-none" name="${name}-level"
		value="${value}" data-access-level @change="choose($el.value)" ${value === level ? 'checked' : ''}>${value}</label>`).join('');
	return `<div data-test-id="${name}" data-permission-set-label="${name}" data-permission-missing="${missing}" x-data="createPermissionLevelData(${data})" @change.window="onChange($event)">
		<div role="radiogroup" aria-label="${name}">${radios}</div>
		<b x-show="level === 'partial'">partial</b><i x-text="otherSets"></i><u x-text="granted"></u>
		${view.map((id) => permission(id, checked, 'view')).join('')}${manage.map((id) => permission(id, checked, 'manage')).join('')}
	</div>`;
}

const toggle = (name: string, id: string, checked: string[], missing = '') =>
	`<div data-test-id="${name}" data-permission-set-label="${name}" data-permission-missing="${missing}">${permission(id, checked)}</div>`;

async function open(page: Page, form: string) {
	await page.route('http://sdk-fixture.test/**', async (route) => {
		const { pathname } = new URL(route.request().url());
		if (pathname.startsWith('/js/')) {
			await route.fulfill({ contentType: 'text/javascript', body: await readFile(path.join(alpine, pathname.slice('/js/'.length))) });
			return;
		}
		await route.fulfill({ contentType: 'text/html', body: `<html><head><script type="module" src="/js/alpine.js"></script></head><body><form>${form}</form></body></html>` });
	});
	await page.goto('http://sdk-fixture.test/');
	await page.waitForFunction(() => document.querySelector('[x-data]') !== null && '_x_dataStack' in document.querySelector('[x-data]')!);
}

// The permissions a submitted form would grant, without repeats.
const submitted = (page: Page) => page.evaluate(() =>
	[...new Set(new FormData(document.querySelector('form')!).keys())].map((key) => key.replace(/^Permissions\[|\]$/g, '')).sort());
const radio = (page: Page, name: string, level: string) => page.getByTestId(name).getByRole('radio', { name: level });

test.beforeEach(({ playwright }) => playwright.selectors.setTestIdAttribute('data-test-id'));

test('manage grants the view permissions, view keeps only them, none clears all', async ({ page }) => {
	await open(page, section('users', 'none', ['read'], ['create', 'delete'], []));
	expect(await submitted(page)).toEqual([]);

	await radio(page, 'users', 'manage').check();
	expect(await submitted(page)).toEqual(['create', 'delete', 'read']);
	await radio(page, 'users', 'view').check();
	expect(await submitted(page)).toEqual(['read']);
	await radio(page, 'users', 'none').check();
	expect(await submitted(page)).toEqual([]);
});

test('levels work from the keyboard', async ({ page }) => {
	await open(page, section('users', 'none', ['read'], ['create'], []));
	await page.keyboard.press('Tab');
	await expect(radio(page, 'users', 'none')).toBeFocused();
	await page.keyboard.press('ArrowRight');
	await page.keyboard.press('ArrowRight');
	await expect(radio(page, 'users', 'manage')).toBeChecked();
	expect(await submitted(page)).toEqual(['create', 'read']);
});

test('manage without view is partial and stays as it is until a choice', async ({ page }) => {
	await open(page, section('users', 'partial', ['read'], ['create', 'delete'], ['create', 'delete']));
	await expect(page.getByText('partial')).toBeVisible();
	await expect(page.getByRole('radio', { checked: true })).toHaveCount(0);
	expect(await submitted(page)).toEqual(['create', 'delete']);

	await radio(page, 'users', 'manage').check();
	await expect(page.getByText('partial')).toBeHidden();
	expect(await submitted(page)).toEqual(['create', 'delete', 'read']);
});

test('changing single permissions updates the level', async ({ page }) => {
	await open(page, section('users', 'manage', ['read'], ['create'], ['read', 'create']));
	const box = (id: string) => page.locator(`input[data-permission-id="${id}"]`);
	await box('read').uncheck();
	await expect(page.getByText('partial')).toBeVisible();
	await box('read').check();
	await expect(radio(page, 'users', 'manage')).toBeChecked();
	await box('create').uncheck();
	await expect(radio(page, 'users', 'view')).toBeChecked();
});

test('a shared permission stays while another section is granted in full', async ({ page }) => {
	const held = ['settings', 'mail'];
	await open(page,
		section('mail', 'view', ['settings', 'mail'], ['mail-edit'], held)
		+ section('sms', 'partial', ['settings', 'sms'], ['sms-edit'], ['settings']));

	// sms never had its own level, so its copy does not keep the permission.
	await radio(page, 'mail', 'none').check();
	expect(await submitted(page)).toEqual([]);
	await expect(radio(page, 'sms', 'none')).toBeChecked();

	await radio(page, 'mail', 'view').check();
	await radio(page, 'sms', 'view').check();
	// click, not check: the section goes back to what it still grants.
	await radio(page, 'mail', 'none').click();
	expect(await submitted(page)).toEqual(['settings', 'sms']);
	await expect(page.getByTestId('mail').getByText('partial')).toBeVisible();
	await expect(page.getByTestId('mail').locator('i')).toHaveText('«sms»');

	await radio(page, 'sms', 'none').check();
	expect(await submitted(page)).toEqual([]);
	await expect(radio(page, 'mail', 'none')).toBeChecked();
});

test('a plain toggle with the same permission takes part in the level', async ({ page }) => {
	await open(page, section('users', 'none', ['read'], ['create'], []) + toggle('auditor', 'read', []));
	const box = page.getByTestId('auditor').locator('input');
	await box.check();
	await expect(radio(page, 'users', 'view')).toBeChecked();
	await expect(page.getByTestId('users').locator('i')).toHaveText('«auditor»');
	await box.uncheck();
	await expect(radio(page, 'users', 'none')).toBeChecked();
	expect(await submitted(page)).toEqual([]);
});

test('sets that lack a hidden permission do not keep a shared one', async ({ page }) => {
	await open(page,
		section('a', 'manage', ['p'], ['a'], ['p', 'a'])
		+ section('b', 'partial', [], ['p', 'q'], ['p', 'q'], { missing: 'view' })
		+ toggle('plain', 'a', ['a'], 'set'));

	await radio(page, 'a', 'none').check();
	expect(await submitted(page)).toEqual(['q']);
	await expect(radio(page, 'a', 'none')).toBeChecked();
});

test('hidden granted permissions count in the level after any change', async ({ page }) => {
	await open(page, section('users', 'manage', ['read'], [], ['read'], { hidden: { view: 0, manage: 2 } })
		+ '<input type="checkbox" aria-label="theme">');
	await page.getByRole('checkbox', { name: 'theme' }).check();
	await page.evaluate(() => new Promise(requestAnimationFrame));
	await expect(radio(page, 'users', 'manage')).toBeChecked();
	await expect(page.getByTestId('users').locator('u')).toHaveText('3');

	await page.locator('input[data-permission-id="read"]').uncheck();
	await expect(page.getByText('partial')).toBeVisible();
	await expect(page.getByTestId('users').locator('u')).toHaveText('2');
});

test('clearing a plain toggle refreshes every section with a copy', async ({ page }) => {
	await open(page,
		section('first', 'partial', ['read', 'x'], ['x-edit'], ['read'])
		+ section('second', 'partial', ['read', 'y'], ['y-edit'], ['read'])
		+ toggle('auditor', 'read', ['read']));
	await page.getByTestId('auditor').locator('input').uncheck();
	expect(await submitted(page)).toEqual([]);
	for (const name of ['first', 'second']) {
		await expect(radio(page, name, 'none')).toBeChecked();
		await expect(page.getByTestId(name).locator('i')).toHaveText('');
	}
});
