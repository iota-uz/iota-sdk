import { execFileSync } from 'node:child_process';
import { mkdtempSync, rmSync } from 'node:fs';
import { createServer, type Server } from 'node:http';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { devices, type Page } from '@playwright/test';
import { expect, test as base } from '../../fixtures/test';
import { isolationMode } from '../../fixtures/isolation';
import { login } from '../../fixtures/auth';
import { withDatabase } from '../../fixtures/database';
import { expectNoA11yViolations } from '../../../web/testing/src/a11y';
import { ADMIN, PASSWORD, decisions, people, sessionOf, taskIDOf } from './inbox';

const PARTNER = 'test-didox-partner';
const TOKEN = 'test-didox-user-key';
const TIN = '302936161';
const DOCUMENT = '11F092E3428D10C68F7B1E0008000075';
const TASK = 'Подписать в Didox';
const CERTIFICATE = 'CN=Warehouse Signer,O=Example,UID=302936161,validfrom=2020.01.01 00:00:00,validto=2040.01.01 23:59:59';
const CONTENT = Buffer.from('{"actdoc":{"actno":"12","actdate":"2026-12-01"}}');
let fake: Server;
let keyDir: string;
let state: number;
let signCalls: number;
let timestampCalls: number;
let rejectCalls: number;
let amount: number;
const rejectionReason = 'Ж'.repeat(4000);
let unavailable = false;
let loseResponse = true;

async function startFake() {
	state = 2;
	amount = 224000;
	signCalls = timestampCalls = rejectCalls = 0;
	keyDir = mkdtempSync(join(tmpdir(), 'didox-test-cert-'));
	execFileSync('openssl', ['req', '-x509', '-newkey', 'rsa:2048', '-nodes', '-days', '1', '-subj',
		'/CN=Warehouse Signer/UID=' + TIN, '-keyout', join(keyDir, 'key.pem'), '-out', join(keyDir, 'cert.pem')], { stdio: 'ignore' });
	fake = createServer(async (req, res) => {
		const path = new URL(req.url ?? '/', 'http://didox.test').pathname;
		const chunks: Buffer[] = [];
		for await (const chunk of req) chunks.push(chunk);
		const body = Buffer.concat(chunks).toString();
		const json = (data: unknown, status = 200) => {
			res.writeHead(status, { 'Content-Type': 'application/json' });
			res.end(JSON.stringify(data));
		};
		if (req.headers['partner-authorization'] !== PARTNER) return json({}, 403);
		if (path === '/v1/auth/' + TIN + '/password/ru' && JSON.parse(body).password === 'fixture-password') {
			return json({ token: TOKEN, taxId: TIN, name: 'Example Company' });
		}
		if (path === '/v1/auth/' + TIN + '/token/ru' && JSON.parse(body).signature === 'timestamped-signature') {
			return json({ token: TOKEN, taxId: TIN, name: 'Example Company' });
		}
		if (path !== '/v1/dsvs/timestamp' && req.headers['user-key'] !== TOKEN) return json({}, 401);
		switch (path) {
			case '/v2/documents/statistics/all': return json({ data: [] });
			case '/v2/documents': return json({ data: [], total: 0, next_page_url: null });
			case '/v1/documents/' + DOCUMENT: return json({ data: {
				document: { doc_id: DOCUMENT, doctype: '005', doc_status: state, owner: 0,
					name: '12', partnerTin: '310529901', partnerCompany: 'Example Supplier', total_delivery_sum_with_vat: amount,
					updated_unix: 1796083200 + state + amount },
				json: JSON.parse(CONTENT.toString()),
				toSign: 'partner-signature',
			} });
			case '/v1/documents/view/' + DOCUMENT + '/html/ru':
				res.writeHead(200, { 'Content-Type': 'text/html' });
				return res.end('<h1>Акт №12</h1>');
			case '/v1/documents/view/' + DOCUMENT + '/pdf/ru':
				res.writeHead(200, { 'Content-Type': 'application/pdf' });
				return res.end('%PDF-1.4\n');
			case '/v1/documents/' + DOCUMENT + '/documentBase64': return json({ data: CONTENT.toString('base64') });
			case '/v1/documents/' + DOCUMENT + '/tosign': return json({ data: { ...JSON.parse(CONTENT.toString()), notes: JSON.parse(body).comment } });
			case '/v1/dsvs/timestamp':
				timestampCalls++;
				if (!JSON.parse(body).signatureHex) return json({}, 422);
				return json({ success: true, timeStampTokenB64: 'timestamped-signature' });
			case '/v1/dsvs/signature/join': return json({ pkcs7B64: 'joined-signature' });
			case '/v1/documents/' + DOCUMENT + '/sign':
				signCalls++;
				if (unavailable) return json({}, 503);
				if (JSON.parse(body).signature !== 'joined-signature') return json({}, 422);
				state = 3;
				if (loseResponse) return req.socket.destroy();
				return json({ data: true });
			case '/v1/documents/' + DOCUMENT + '/reject':
				rejectCalls++;
				if (JSON.parse(body).comment !== rejectionReason) return json({}, 422);
				state = 4;
				return json({ data: true });
			default: return json({}, 404);
		}
	});
	await new Promise<void>(resolve => fake.listen(0, '127.0.0.1', resolve));
	const addr = fake.address();
	if (!addr || typeof addr === 'string') throw new Error('Could not bind fake Didox');
	return {
		AUTOMATION_DIDOX_BASEURL: 'http://127.0.0.1:' + addr.port,
		AUTOMATION_DIDOX_PARTNERTOKEN: PARTNER,
		AUTOMATION_CONNECTIONS_KEYS: 'fixture:' + 'a9'.repeat(32),
	};
}

const test = base.extend({
	e2eServerEnv: [async ({}, use) => {
		try {
			await use(await startFake());
		} finally {
			if (fake) await new Promise<void>((resolve, reject) => fake.close(error => error ? reject(error) : resolve()));
			if (keyDir) rmSync(keyDir, { recursive: true, force: true });
		}
	}, { scope: 'worker' }],
});

test.skip(isolationMode() === 'shared', 'Didox fixtures require an isolated worker server');

test.setTimeout(180_000);

async function rpc(page: Page, url: string, method: string, params: unknown) {
	return page.evaluate(async ({ url, method, params }) => {
		const response = await fetch(url, {
			method: 'POST', headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify({ jsonrpc: '2.0', id: 1, method, params }),
		});
		const result = await response.json();
		if (result.error || result.result?.ok === false) {
			throw new Error(method + ': ' + JSON.stringify(result.error ?? result.result));
		}
		return result.result;
	}, { url, method, params });
}

async function makeTask(page: Page, userID: number, connection: string, actions = ['accept', 'reject']) {
	const graph = {
		name: TASK + ' ' + crypto.randomUUID(), run_as: 'owner', triggers: [{ id: 'start', event: 'automation.manual.v1' }],
		nodes: [
			{ id: 'ask', type: 'didox.sign', params: { connection, document_id: DOCUMENT, actions, assignees: [{ kind: 'user', user_id: userID }] } },
			{ id: 'end', type: 'end', params: {} },
		],
		edges: [{ from: { node: 'start', outcome: 'fired' }, to: 'ask' },
			...actions.map(action => ({ from: { node: 'ask', outcome: ({ send:'sent', accept:'accepted', reject:'rejected' } as Record<string, string>)[action] }, to: 'end' }))],
	};
	const created = await rpc(page, '/automations/rpc', 'automations.create', { graph, layout: {} });
	const review = await rpc(page, '/automations/rpc', 'automations.enable_review', { id: created.id, version: created.version });
	await rpc(page, '/automations/rpc', 'automations.enable', { id: created.id, version: created.version, code_digest: review.code_digest });
	const run = await rpc(page, '/automations/rpc', 'automations.run_manual', { id: created.id, trigger_id: 'start', input: {} });
	return taskIDOf(run.run_id);
}

async function fakeDesktop(page: Page, desktop: () => string, onLoad: () => void = () => {}, beforeReply?: (command: string) => Promise<void>) {
	await page.routeWebSocket('wss://127.0.0.1:64443/service/cryptapi', socket => {
		if (desktop() === 'missing') {
			socket.close();
			return;
		}
		socket.onMessage(async message => {
			const call = JSON.parse(String(message));
			await beforeReply?.(call.name);
			let answer: Record<string, unknown>;
			switch (call.name) {
				case 'version': answer = { version: '6.3.5' }; break;
				case 'list_all_certificates': answer = { success:true, certificates: desktop() === 'empty' ? [] : [
					{ disk:'fixture-disk',path:'fixture-key-path',name:'private-pfx-name',alias:CERTIFICATE },
					{ disk:'fixture-disk',path:'fixture-foreign-path',name:'foreign-pfx-name',alias:CERTIFICATE.replaceAll(TIN, '111111111') },
				] }; break;
				case 'load_key':
					onLoad();
					answer = desktop() === 'bad-password' ? { success:false } : { success:true, keyId:'local-key-handle' };
					break;
				case 'create_pkcs7':
					answer = { success:true, pkcs7_64:execFileSync('openssl', ['cms','-sign','-binary','-nodetach','-outform','DER',
						'-signer',join(keyDir,'cert.pem'),'-inkey',join(keyDir,'key.pem')],
						{input:Buffer.from(call.arguments[0],'base64')}).toString('base64') };
					break;
				default: answer = { success:true };
			}
			socket.send(JSON.stringify(answer));
		});
	});
}

async function stepOutcome(task: string): Promise<string> {
	return withDatabase(async db => {
		const { rows } = await db.query(`SELECT s.outcome FROM extruntime.human_tasks t
			JOIN automation.runs r ON r.instance_id = t.instance_id AND r.tenant_id = t.tenant_id
			JOIN automation.steps s ON s.run_id = r.id AND s.tenant_id = r.tenant_id AND s.node_id = 'ask'
			WHERE t.id = $1 AND s.outcome IS NOT NULL ORDER BY s.seq DESC LIMIT 1`, [task]);
		return rows[0]?.outcome ?? '';
	});
}

test('E-IMZO checks keys and records each Didox decision once', async ({ page, browser, baseURL }, info) => {
	const { members: [signer], outsider } = await people(['Signer']);
	await login(page, ADMIN, PASSWORD);
	const saved = await rpc(page, '/settings/integrations/rpc', 'automations.connections.create', {
		kind: 'didox', name: 'warehouse', display_name: 'Warehouse', credentials: { tin: TIN, auth: 'password', password: 'fixture-password', locale: 'ru' },
	});
	const connection = saved.connection.id;
	const id = await makeTask(page, signer.id, connection);
	const view = '/automations/tasks/' + id;
	const didox = '/automations/didox/tasks/' + id;
	const foreign = await sessionOf(browser, baseURL, outsider);
	await foreign.page.goto(view);
	const denied = await foreign.page.evaluate(url => fetch(url, {
		method:'POST', headers:{'Content-Type':'application/json'}, body: JSON.stringify({action:'accept',pkcs7:'untrusted',proof:'untrusted'}),
	}).then(response => response.status), didox + '/decide');
	expect(denied).toBe(404);
	expect(timestampCalls).toBe(0);
	await foreign.context.close();

	const mobile = await sessionOf(browser, baseURL, signer, { width:390, height:844 }, devices['Pixel 7']);
	await fakeDesktop(mobile.page, () => 'missing');
	await mobile.page.goto(view);
	const mobileWidget = mobile.page.getByTestId('didox-widget');
	await expect(mobileWidget.locator('[data-didox-status]')).toContainText('Sign on a computer');
	await expect(mobileWidget.locator('[data-copy]')).toBeVisible();
	expect(await mobile.page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(412);
	await expectNoA11yViolations(mobile.page, { include: ['[data-testid="didox-widget"]'] });
	await info.attach('Phone with E-IMZO unavailable', { body: await mobileWidget.screenshot(), contentType:'image/png' });
	await mobile.page.emulateMedia({colorScheme:'dark', reducedMotion:'reduce'});
	await expectNoA11yViolations(mobile.page, { include: ['[data-testid="didox-widget"]'] });
	await info.attach('Phone in dark mode', { body: await mobileWidget.screenshot(), contentType:'image/png' });
	await mobile.context.close();

	const s = await sessionOf(browser, baseURL, signer);
	const widget = s.page.getByTestId('didox-widget');
	const capture = async (name: string) => info.attach(name, {
		body: await widget.screenshot({ animations: 'disabled' }), contentType: 'image/png',
	});
	let desktop = 'missing';
	let keysLoaded = 0;
	let posted = '';
	let pausedCommand = '';
	let unblock: (() => void) | undefined;
	await fakeDesktop(s.page, () => desktop, () => { keysLoaded++; }, command => {
		if (command !== pausedCommand) return Promise.resolve();
		return new Promise<void>(resolve => { unblock = resolve; });
	});
	function releaseCommand() {
		pausedCommand = '';
		unblock?.();
		unblock = undefined;
	}
	let holdSubmission = false;
	let finishSubmission: (() => void) | undefined;
	await s.page.route('**/didox/tasks/*/decide', async route => {
		posted = route.request().postData() ?? '';
		if (holdSubmission) await new Promise<void>(resolve => { finishSubmission = resolve; });
		await route.continue();
	});
	await s.page.goto(view);
	await expect(widget.locator('[data-help]')).toBeVisible();
	await capture('E-IMZO unavailable');
	await expect(widget.locator('[data-partner]')).toContainText('Example Supplier');
	await expect(widget.locator('[data-amount]')).toHaveText('224000');
	await widget.locator('[data-view]').click();
	await expect(s.page.frameLocator('#didox-print').locator('h1')).toHaveText('Акт №12');
	await widget.locator('[data-view]').click();
	desktop = 'empty';
	pausedCommand = 'version';
	await widget.locator('[data-retry]').click();
	await expect.poll(() => Boolean(unblock)).toBe(true);
	await expect(widget.locator('[data-didox-status]')).toContainText('Checking E-IMZO');
	await capture('Checking E-IMZO');
	releaseCommand();
	await expect(widget.locator('[data-didox-status]')).toContainText(/нет|No .*keys/i);
	await capture('No matching keys');
	desktop = 'ready';
	await widget.locator('[data-retry]').click();
	await expect(widget.locator('option').filter({hasText:'111111111'})).toBeDisabled();
	await expect(widget.locator('#didox-key')).toHaveValue('0');
	const dom = await widget.innerHTML();
	for (const privateValue of ['fixture-key-path', 'private-pfx-name', 'local-key-handle', PARTNER, TOKEN, 'fixture-password']) {
		expect(dom).not.toContain(privateValue);
	}
	await expectNoA11yViolations(s.page, { include: ['[data-testid="didox-widget"]'] });
	await capture('Key selection');
	await s.page.emulateMedia({colorScheme:'dark', reducedMotion:'reduce'});
	await expectNoA11yViolations(s.page, { include: ['[data-testid="didox-widget"]'] });
	await capture('Key selection in dark mode');
	await s.page.emulateMedia({colorScheme:'light', reducedMotion:'no-preference'});
	if (process.env.DIDOX_AFTER_SCREENSHOT) {
		await s.page.evaluate(() => document.fonts.ready);
		await s.page.screenshot({path:process.env.DIDOX_AFTER_SCREENSHOT,animations:'disabled',fullPage:true});
	}

	amount = 225000;
	await widget.locator('[data-action="accept"]').click();
	await expect(widget.locator('[data-didox-error]')).toContainText('The document changed');
	await expect(widget.locator('[data-amount]')).toHaveText('225000');
	expect(keysLoaded).toBe(0);

	desktop = 'bad-password';
	pausedCommand = 'load_key';
	await widget.locator('[data-action="accept"]').click();
	await expect.poll(() => Boolean(unblock)).toBe(true);
	await expect(widget.locator('[data-didox-status]')).toContainText('Enter the key password');
	await capture('Entering the password in E-IMZO');
	releaseCommand();
	await expect(widget.locator('[data-didox-error]')).toContainText(/пароль|key password/i);
	await capture('Incorrect key password');
	expect(timestampCalls).toBe(0);
	desktop = 'ready';
	unavailable = true;
	pausedCommand = 'create_pkcs7';
	await widget.locator('[data-action="accept"]').click();
	await expect.poll(() => Boolean(unblock)).toBe(true);
	await expect(widget.locator('[data-didox-status]')).toContainText('Signing in E-IMZO');
	await capture('Signing in E-IMZO');
	releaseCommand();
	await expect(widget.locator('[data-didox-error]')).toContainText(/налоговой|tax service/i);
	await capture('Tax service unavailable');
	expect(await decisions(id)).toBe(0);
	unavailable = false;
	holdSubmission = true;
	await widget.locator('[data-retry-decision]').click();
	await expect.poll(() => Boolean(finishSubmission)).toBe(true);
	await expect(widget.locator('[data-didox-status]')).toContainText('Submitting to Didox');
	await capture('Submitting to Didox');
	await expect(widget.locator('[data-didox-status]')).toContainText('Still waiting for Didox');
	await capture('Waiting for Didox');
	holdSubmission = false;
	finishSubmission?.();
	await expect(widget.locator('[data-done]')).toBeVisible();
	await capture('Decision recorded');
	expect(keysLoaded).toBe(2);
	expect(signCalls).toBe(2); // 503 followed by a successful call with a lost response.
	expect(await decisions(id)).toBe(1);
	await expect.poll(() => stepOutcome(id)).toBe("accepted");
	const body = JSON.parse(posted);
	expect(Object.keys(body).sort()).toEqual(['action', 'comment', 'confirmed', 'pkcs7', 'proof']);
	for (const localOnly of ['private-pfx-name', 'fixture-key-path', 'local-key-handle', CERTIFICATE]) {
		expect(posted).not.toContain(localOnly);
	}
	expect(await s.page.evaluate(({ url, posted }) => fetch(url, {
		method:'POST',headers:{'Content-Type':'application/json'},body:posted,
	}).then(response => response.status), { url:didox+'/decide', posted })).toBe(200);
	expect(signCalls).toBe(2);
	expect(await decisions(id)).toBe(1);

	state = 2;
	const rejected = await makeTask(page, signer.id, connection);
	await s.page.goto('/automations/tasks/' + rejected);
	await widget.locator('[data-action="reject"]').click();
	await expect(widget.locator('textarea')).toBeFocused();
	await widget.locator('textarea').fill(rejectionReason);
	await widget.locator('[data-action="reject"]').click();
	await expect(widget.locator('[data-confirm]')).toBeVisible();
	await capture('Rejection confirmation');
	await widget.locator('[data-cancel]').press('Escape');
	await expect(widget.locator('[data-confirm]')).toBeHidden();
	await widget.locator('[data-action="reject"]').click();
	await widget.locator('[data-confirm-reject]').click();
	await expect(widget.locator('[data-done]')).toBeVisible();
	expect(rejectCalls).toBe(1);
	expect(await decisions(rejected)).toBe(1);
	await expect.poll(() => stepOutcome(rejected)).toBe("rejected");
	const reconciled = await makeTask(page, signer.id, connection);
	desktop = 'missing';
	await s.page.goto('/automations/tasks/' + reconciled);
	const recovery = widget.locator('[data-reconcile]');
	await expect(recovery).toBeVisible();
	await expect(widget.locator('textarea')).toBeHidden();
	await capture('Recover a completed Didox rejection');
	if (process.env.DIDOX_REVIEW_SCREENSHOT) {
		await s.page.evaluate(() => document.fonts.ready);
		await s.page.screenshot({path:process.env.DIDOX_REVIEW_SCREENSHOT,animations:'disabled',fullPage:true});
	}
	await recovery.click();
	await expect(widget.locator('[data-done]')).toBeVisible();
	await expect.poll(() => stepOutcome(reconciled)).toBe("rejected");
	expect(rejectCalls).toBe(1);
	expect(await decisions(reconciled)).toBe(1);
	const {rows:[row]} = await withDatabase(db => db.query(
		'SELECT decision FROM extruntime.human_task_decisions WHERE task_id = $1', [reconciled],
	));
	expect(row.decision.fields).toMatchObject({ reconciled: true, signer_cn: '', signer_tin: '' });
	expect(row.decision.fields).not.toHaveProperty('comment');
	await s.context.close();
});


test('an administrator signs in with E-IMZO and returns a receipt to the editor', async ({ page, context }) => {
	await login(page, ADMIN, PASSWORD);
	const saved = await rpc(page, '/settings/integrations/rpc', 'automations.connections.create', {
		kind:'didox', name:'eimzo_company', display_name:'E-IMZO company', credentials:{ tin:TIN, auth:'eimzo' },
	});
	expect(saved.connection.status).toBe('needs_reauth');
	const started = await rpc(page, '/settings/integrations/rpc', 'automations.connections.oauth_start', {
		kind:'didox', name:'eimzo_company', connection_id:saved.connection.id, popup:true,
	});
	const popup = await context.newPage();
	const connected = page.evaluate(receipt => new Promise<string>(resolve => {
		const channel = new BroadcastChannel('automations.oauth.' + receipt);
		channel.onmessage = event => {
			channel.close();
			resolve(event.data.connectedId);
		};
	}), started.popup_receipt);
	await fakeDesktop(popup, () => 'ready');
	await popup.goto(started.authorize_url);
	await popup.getByTestId('didox-widget').locator('[data-action="login"]').click();
	await expect(popup).toHaveURL(/\/settings\/integrations\?connected=/);
	expect(await connected).toBe(saved.connection.id);
	await popup.close();
	const checked = await rpc(page, '/settings/integrations/rpc', 'automations.connections.test', { id:saved.connection.id });
	expect(checked.ok).toBe(true);
	expect(checked.identity).toContain('Example Company');
});
