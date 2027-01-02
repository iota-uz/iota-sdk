/**
 * Switching the automation editor between Edit and Runs moves nothing on the page: the app nav, the header
 * avatar, the graph's title and the tabs keep their boxes (within 1 px), and nothing scrolls sideways.
 */
import { test, expect, type Page } from '../../fixtures/test';
import { login } from '../../fixtures/auth';
import { ADMIN, PASSWORD, createGraph } from './inbox';

const boxes = (page: Page) =>
	page.evaluate(() => {
		const box = (el: Element | null | undefined) => {
			if (!el) return null;
			const r = el.getBoundingClientRect();
			return [r.x, r.y, r.width, r.height];
		};
		const header = document.querySelector('section.h-16');
		const content = document.querySelector('.content');
		return {
			// The app nav column: the first column of the shell.
			nav: box(document.querySelector('.min-h-screen > div:first-child')),
			avatar: box(header?.lastElementChild),
			title: box(document.querySelector('.ae-toolbar__name')),
			tabs: box(document.querySelector('.ae-toolbar__tabs')),
			sideways: content ? content.scrollWidth - content.clientWidth : 0,
		};
	});

test.describe('automations: Edit and Runs share one layout', () => {
	for (const width of [1280, 1440, 1920]) {
		test(`nav, avatar, title and tabs stand still between the tabs (${width} px)`, async ({ page }) => {
			await page.setViewportSize({ width, height: 900 });
			await login(page, ADMIN, PASSWORD);
			// The Runs tab belongs to a saved automation: /automations/new has none.
			await page.goto('/automations');
			const id = await createGraph(page, `Layout ${width}`);
			await page.goto(`/automations/${id}`);
			await expect(page.locator('.ae-canvas')).toBeVisible();
			await expect(page.locator('.ae-toolbar__name')).toBeVisible();
			const edit = await boxes(page);
			await page.getByTestId('tab-runs').click();
			// The Suspense placeholder shares the class and carries aria-busy; the loaded view does not.
			await expect(page.locator('.ae-runs-tab:not([aria-busy])')).toBeVisible();
			const runs = await boxes(page);
			for (const key of ['nav', 'avatar', 'title', 'tabs'] as const) {
				const a = edit[key];
				const b = runs[key];
				expect(a, key).not.toBeNull();
				a!.forEach((v, i) => expect(Math.abs(v - b![i]!), `${key}: ${a} vs ${b}`).toBeLessThanOrEqual(1));
			}
			expect(edit.sideways).toBe(0);
			expect(runs.sideways).toBe(0);
			await expect(page.locator('.ae-save')).toBeHidden();
		});
	}
});

test('the automations list and task inbox share a content width at 1366px', async ({ page }) => {
	await page.setViewportSize({ width: 1366, height: 768 });
	await login(page, ADMIN, PASSWORD);

	const contentEdges = (testId: string) => page.getByTestId(testId).evaluate((element) => {
		const { left, right } = element.getBoundingClientRect();
		const { paddingLeft, paddingRight } = getComputedStyle(element);
		return [left + parseFloat(paddingLeft), right - parseFloat(paddingRight)];
	});

	await page.goto('/automations');
	const list = await contentEdges('automations-list');
	await page.goto('/automations/tasks');
	expect(await contentEdges('automations-tasks-list-screen')).toEqual(list);
	await page.goto('/automations/tasks/00000000-0000-0000-0000-000000000001');
	expect(await contentEdges('automations-task-missing')).toEqual(list);
});
