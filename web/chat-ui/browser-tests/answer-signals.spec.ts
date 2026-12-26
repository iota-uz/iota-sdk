import { expect, test, type BrowserContext, type Page } from '@playwright/test';

const TITLE = 'chat-ui gallery';
const NOTES = 'fixture.notifications';
declare global {
 interface Window { answers: { subscriptions: number; active(): Record<string, string>; finish(id: string, status?: string): void; colleague(id: string): void }; setHidden(hidden: boolean): void }
}

/** Headless pages are always visible and have no notifications, so both are replaced. Every tab records into one list. */
async function prepare(context: BrowserContext, answer: NotificationPermission | 'missing' = 'granted') {
 await context.addInitScript(([key, reply]) => {
  let hidden = false;
  Object.defineProperty(document, 'visibilityState', { get: () => hidden ? 'hidden' : 'visible' });
  window.setHidden = value => { hidden = value; document.dispatchEvent(new Event('visibilitychange')); };
  if (reply === 'missing') { Reflect.deleteProperty(window, 'Notification'); return; }
  const record = (entry: object) => localStorage.setItem(key, JSON.stringify([...JSON.parse(localStorage.getItem(key) ?? '[]'), entry]));
  class FakeNotification {
   static last: FakeNotification;
   static get permission() { return localStorage.getItem('fixture.permission') ?? 'default'; }
   static async requestPermission() { record({ asked: true }); if (reply !== 'default') localStorage.setItem('fixture.permission', reply); return reply; }
   onclick?: () => void;
   constructor(title: string, options: { body: string }) { FakeNotification.last = this; record({ title, body: options.body }); }
   close() { record({ closed: true }); }
  }
  Object.defineProperty(window, 'Notification', { value: FakeNotification, configurable: true });
 }, [NOTES, answer] as const);
}
const notes = (page: Page): Promise<Array<Record<string, unknown>>> => page.evaluate(key => JSON.parse(localStorage.getItem(key) ?? '[]'), NOTES);
const finish = (page: Page, id: string, status?: string) => page.evaluate(([session, value]) => window.answers.finish(session!, value), [id, status] as const);
const hide = (page: Page, hidden: boolean) => page.evaluate(value => window.setHidden(value), hidden);
const row = (page: Page, id: string) => page.getByTestId(`sidebar-session-${id}`);
const mark = (page: Page, id: string) => page.getByTestId(`sidebar-session-unread-${id}`);
const marks = (page: Page) => page.locator('[data-testid^=sidebar-session-unread-]');
async function open(page: Page, query = 'screen=chat&signals=1') {
 await page.goto(`/gallery.html?${query}`);
 await expect(page.getByTestId('bichat-session')).toBeVisible();
}
async function ask(page: Page, id = 's1') {
 await page.locator('.bichat-composer-input').fill('Сколько премий собрали?');
 await page.keyboard.press('Enter');
 await expect.poll(() => page.evaluate(session => Boolean(window.answers.active()[session]), id)).toBe(true);
}

test('an answer that ends in another chat marks its row and the tab title until it is opened', async ({ page, context }) => {
 await prepare(context);
 await open(page);
 await ask(page);
 await row(page, 's2').click();
 // Falsely green without this: a mark that is there before the answer says nothing about it.
 await expect(marks(page)).toHaveCount(0);
 await expect(page).toHaveTitle(TITLE);
 await finish(page, 's1');
 await expect(mark(page, 's1')).toHaveAttribute('aria-label', 'Новый ответ');
 await expect(marks(page)).toHaveCount(1);
 await expect(page).toHaveTitle(`● ${TITLE}`);
 // The live connection is held only while an answer is on its way.
 expect(await page.evaluate(() => window.answers.subscriptions)).toBe(0);
 await row(page, 's1').click();
 await expect(marks(page)).toHaveCount(0);
 expect(await page.evaluate(() => document.querySelector('title')!.textContent)).toBe(TITLE);
});

test('the title mark follows the host title in a hidden tab and leaves it exact', async ({ page, context }) => {
 await prepare(context);
 await open(page);
 await ask(page);
 await hide(page, true);
 await finish(page, 's1');
 await expect(page).toHaveTitle(`● ${TITLE}`);
 // Falsely green if the host title never changes: restoring a stored copy would then look right too.
 await page.evaluate(() => { document.title = 'Премии по филиалам'; });
 await expect(page).toHaveTitle('● Премии по филиалам');
 await hide(page, false);
 await expect(page).toHaveTitle('Премии по филиалам');
 await expect(marks(page)).toHaveCount(0);
});

test('an answer read as it arrives, a stopped one and a colleague\'s one leave no mark', async ({ page, context }) => {
 await prepare(context);
 await open(page);
 await ask(page);
 await finish(page, 's1');
 await row(page, 's2').click();
 await ask(page, 's2');
 await page.evaluate(() => window.answers.colleague('s4'));
 await page.getByRole('button', { name: 'Остановить' }).click();
 await row(page, 's1').click();
 await finish(page, 's2', 'cancelled');
 // Falsely green if s2 or s4 is opened later in this test, or if marks do not work at all: the count at the end covers both.
 await ask(page);
 await row(page, 's3').click();
 await finish(page, 's1');
 await expect(mark(page, 's1')).toBeVisible();
 await expect(marks(page)).toHaveCount(1);
});

test('a reload keeps the mark, finds an answer that ended meanwhile and marks nothing else', async ({ page, context }) => {
 await prepare(context);
 await open(page);
 await expect(marks(page)).toHaveCount(0);
 await ask(page);
 await row(page, 's2').click();
 await ask(page, 's2');
 await row(page, 's3').click();
 await finish(page, 's1');
 await expect(mark(page, 's1')).toBeVisible();
 await page.goto('about:blank');
 // The second answer ends while no page is open, so no event reports it.
 const other = await context.newPage();
 await other.goto('/erp.html');
 await other.evaluate(() => localStorage.setItem('fixture.active-runs', '{}'));
 await other.close();
 await open(page, 'screen=chat&session=s3&signals=1');
 await expect(mark(page, 's1')).toBeVisible();
 await expect(mark(page, 's2')).toBeVisible();
 // Falsely green without the exact count: marking every chat on load would pass the two lines above.
 await expect(marks(page)).toHaveCount(2);
});

test('answers are found without the live channel', async ({ page, context }) => {
 await prepare(context);
 await page.clock.install();
 await open(page, 'screen=chat&signals=down');
 await ask(page);
 await row(page, 's2').click();
 await page.clock.runFor(25_000);
 // Falsely green if the check reports running answers as finished.
 await expect(marks(page)).toHaveCount(0);
 await finish(page, 's1');
 await page.clock.runFor(25_000);
 await expect(mark(page, 's1')).toBeVisible();
});

test('a failure found without the live channel is not called an answer', async ({ page, context }) => {
 await prepare(context);
 await page.clock.install();
 await open(page, 'screen=chat&signals=down&lost=1');
 await ask(page);
 await row(page, 's2').click();
 await finish(page, 's1', 'cancelled');
 await page.clock.runFor(25_000);
 // Falsely green if only the dot is checked: the status endpoint alone would call this run ready.
 await expect(mark(page, 's1')).toHaveAttribute('aria-label', 'Ответ прервался');
});

test('a chat that fails to load keeps its mark', async ({ page, context }) => {
 await prepare(context);
 await open(page, 'screen=chat&signals=1&broken=s1');
 await page.evaluate(() => localStorage.setItem('bichat.answer.t.1.s1', JSON.stringify({ state: 'unread', runId: 'r', at: Date.now(), outcome: 'ready' })));
 await open(page, 'screen=chat&session=s2&signals=1&broken=s1');
 await expect(mark(page, 's1')).toBeVisible();
 await row(page, 's1').click();
 await expect(page.getByRole('alert').first()).toBeVisible();
 // Falsely green if a click never clears marks: the first test of this file opens a chat that loads.
 await expect(mark(page, 's1')).toBeVisible();
});

test('a failed answer says that it was interrupted', async ({ page, context }) => {
 await prepare(context);
 await open(page);
 await ask(page);
 await row(page, 's2').click();
 await finish(page, 's1', 'cancelled');
 // Falsely green if only the presence of the dot is checked: a ready answer has one too.
 await expect(mark(page, 's1')).toHaveAttribute('aria-label', 'Ответ прервался');
});

test('two hidden tabs send one notification, without the chat title, and a click opens the chat', async ({ page, context }) => {
 await prepare(context);
 await page.clock.install();
 await open(page);
 await ask(page);
 await expect(page.getByTestId('bichat-notify-offer')).toHaveCount(0);
 await page.clock.runFor(9_000);
 // Falsely green if permission is asked earlier and granted silently: nothing may be recorded before the click.
 expect(await notes(page)).toEqual([]);
 await page.getByTestId('bichat-notify-enable').click();
 await expect(page.getByTestId('bichat-notify-disable')).toBeVisible();
 await page.clock.resume();
 // Falsely green if a tab still shows s1: the click would then prove nothing.
 await row(page, 's3').click();
 const second = await context.newPage();
 await open(second, 'screen=chat&session=s2&signals=1');
 await hide(page, true);
 await hide(second, true);
 await finish(page, 's1');
 await expect.poll(async () => (await notes(page)).filter(note => note.title)).toEqual([{ title: 'Новый ответ в чате', body: 'Нажмите, чтобы открыть чат.' }]);
 // Falsely green without the wait: the second tab would notify a moment later.
 await page.waitForTimeout(2_500);
 expect((await notes(page)).filter(note => note.title)).toHaveLength(1);
 await expect(mark(second, 's1')).toBeVisible();
 const sent = await page.evaluate(() => Boolean((window.Notification as unknown as { last?: unknown }).last)) ? page : second;
 await hide(sent, false);
 await expect(row(sent, 's1')).not.toHaveAttribute('aria-current', 'page');
 await sent.evaluate(() => (window.Notification as unknown as { last: { onclick(): void } }).last.onclick());
 await expect(row(sent, 's1')).toHaveAttribute('aria-current', 'page');
 await expect(marks(page)).toHaveCount(0);
 await expect(marks(second)).toHaveCount(0);
});

test('a chat page on the screen keeps the hidden tabs silent', async ({ page, context }) => {
 await prepare(context);
 await context.addInitScript(() => { localStorage.setItem('fixture.permission', 'granted'); localStorage.setItem('bichat.answer-notifications.t.1', 'on'); });
 await open(page);
 await ask(page);
 const second = await context.newPage();
 await open(second, 'screen=chat&session=s2&signals=1');
 await hide(page, true);
 await finish(page, 's1');
 await expect(mark(second, 's1')).toBeVisible();
 await page.waitForTimeout(2_500);
 expect((await notes(page)).filter(note => note.title)).toHaveLength(0);
 // Falsely green if notifications are simply off here: with both tabs hidden the next answer sends one.
 await second.getByTestId('sidebar-session-s3').click();
 await ask(second, 's3');
 await hide(second, true);
 await finish(second, 's3');
 await expect.poll(async () => (await notes(page)).filter(note => note.title).length).toBe(1);
});

for (const [name, answer] of [['refuses in the chat', 'granted'], ['refuses in the browser', 'denied'], ['closes the browser prompt', 'default']] as const) {
 test(`a reader who ${name} is not asked again`, async ({ page, context }) => {
  await prepare(context, answer);
  await page.clock.install();
  await open(page);
  await ask(page);
  await page.clock.runFor(9_000);
  // Falsely green without this: an offer that never appears is not a remembered refusal.
  await expect(page.getByTestId('bichat-notify-offer')).toBeVisible();
  await page.getByTestId(answer === 'granted' ? 'bichat-notify-decline' : 'bichat-notify-enable').click();
  await expect(page.getByTestId('bichat-notify-offer')).toHaveCount(0);
  await finish(page, 's1');
  await open(page);
  await ask(page);
  await page.clock.runFor(30_000);
  await expect(page.getByTestId('bichat-notify-offer')).toHaveCount(0);
 });
}

test('a browser without notifications gets no offer but keeps the marks', async ({ page, context }) => {
 await prepare(context, 'missing');
 await page.clock.install();
 await open(page);
 await ask(page);
 await page.clock.runFor(30_000);
 await expect(page.getByTestId('bichat-notify-offer')).toHaveCount(0);
 await row(page, 's2').click();
 await finish(page, 's1');
 // Falsely green if the page broke without the API: the mark proves the rest still works.
 await expect(mark(page, 's1')).toBeVisible();
});

test('the folded list and the phone menu button carry the mark', async ({ page, context }) => {
 await prepare(context);
 await open(page);
 await ask(page);
 await row(page, 's2').click();
 await page.keyboard.press('Control+b');
 // Falsely green if the dot is always drawn.
 await expect(page.getByTestId('sidebar-rail-unread')).toHaveCount(0);
 await finish(page, 's1');
 await expect(page.getByTestId('sidebar-rail-unread')).toBeVisible();
 await expect(page.getByRole('button', { name: 'Новый ответ' })).toHaveCount(1);
 await page.setViewportSize({ width: 390, height: 844 });
 await expect(page.getByTestId('bichat-menu-unread')).toBeVisible();
 await page.locator('.bichat-layout-menu').click();
 await expect(mark(page, 's1')).toBeVisible();
});

test('the welcome screen takes the host\'s greeting and questions and still fills the composer', async ({ page }) => {
 await open(page, 'screen=welcome&welcome=1');
 const welcome = page.getByTestId('bichat-welcome');
 await expect(welcome.getByRole('heading', { level: 1 })).toHaveText('Добрый день, Дилноза');
 // Falsely green if the default questions are appended: the count is exact.
 await expect(welcome.locator('.bichat-prompt')).toHaveCount(2);
 await welcome.locator('.bichat-prompt').first().click();
 await expect(page.locator('.bichat-composer-input')).toHaveValue('Какая начисленная премия по ОСАГО за ноябрь 2026 года?');
 await expect(page.locator('.bichat-composer-input')).toBeFocused();
});
