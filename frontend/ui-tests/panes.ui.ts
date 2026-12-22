import type { Locator, Page } from '@playwright/test';
import { expect, test } from './app';

const boxOf = async (element: Locator) => (await element.boundingBox())!;

/** Drags a pane by its title or tab to a point given as a share of another element's width and height. */
async function drag(page: Page, handle: Locator, onto: Locator, across: number, down: number): Promise<void> {
	await handle.hover();
	await page.mouse.down();
	const { x, y, width, height } = await boxOf(onto);
	await page.mouse.move(x + width * across, y + height * down, { steps: 5 });
	await page.mouse.up();
}

test('a pane is dragged to a new place and is still there after a reload', async ({ app }) => {
	const { page } = app;
	const expectBelowExplorer = async () => {
		const [explorer, parameters] = [await boxOf(app.explorer), await boxOf(app.parameters)];
		expect([parameters.x, parameters.width]).toEqual([explorer.x, explorer.width]);
		expect(parameters.y).toBe(explorer.y + explorer.height + 1);
	};
	await app.open('Gridfinity Bin');
	const viewer = await page.locator('#cad-viewer-root canvas').first().elementHandle();
	const parametersTab = page.getByRole('tab', { name: 'Parameters' });

	// Escape puts it back.
	const before = await boxOf(app.parameters);
	await parametersTab.hover();
	await page.mouse.down();
	await page.mouse.move(400, 400, { steps: 5 });
	await page.keyboard.press('Escape');
	await page.mouse.up();
	expect(await boxOf(app.parameters)).toEqual(before);

	await drag(page, parametersTab, app.explorer, 0.5, 0.95);
	await expectBelowExplorer();
	expect(await page.evaluate(() => getSelection()?.toString()), 'dragging selected no text').toBe('');
	expect(await viewer!.evaluate((el) => el.isConnected), 'the 3D view was not drawn anew').toBe(true);

	const { height } = await boxOf(app.explorer);
	await page.getByTitle('Drag to resize the Explorer. ').hover();
	await page.mouse.down();
	const { x, y } = await boxOf(app.parameters);
	await page.mouse.move(x + 50, y + 60);
	await page.mouse.up();
	expect((await boxOf(app.explorer)).height).toBeGreaterThan(height + 40);

	await page.reload();
	await expect(app.row('Gridfinity Bin')).toBeVisible();
	await expectBelowExplorer();
});

test('tabs are dragged into another order', async ({ app }) => {
	const { page } = app;
	await app.open('Gridfinity Bin');
	const tabs = page.getByRole('tablist', { name: 'Panes' }).getByRole('tab');
	const [parametersTab, readmeTab] = ['Parameters', 'README'].map((name) => page.getByRole('tab', { name }));
	await expect(tabs).toHaveText(['Parameters', 'README']);
	const before = await boxOf(app.parameters);

	await drag(page, readmeTab, parametersTab, 0.2, 0.5);
	await expect(tabs).toHaveText(['README', 'Parameters']);
	await expect(app.parameters).toBeVisible();
	expect(await boxOf(app.parameters)).toEqual(before);

	await drag(page, readmeTab, parametersTab, 0.8, 0.5);
	await expect(tabs).toHaveText(['Parameters', 'README']);
});

test('tabs stay on one line, and those without room are in a menu', async ({ app }) => {
	const { page } = app;
	await app.open('Gridfinity Bin');
	await app.explorer.getByText('Explorer', { exact: true }).click({ button: 'right' });
	await app.menu.getByRole('menuitem', { name: 'Tab with Parameters and README' }).click();
	await expect(app.parameters).toBeHidden();

	const row = page.getByRole('tablist', { name: 'Panes' });
	const splitter = page.getByTitle('Drag to resize the parameters. ');
	for (const pixels of [0, 60, 200]) {
		await splitter.hover();
		await page.mouse.down();
		await page.mouse.move((await boxOf(splitter)).x + pixels, 400);
		await page.mouse.up();
		const { y, height } = await boxOf(row);
		for (const tab of await row.getByRole('tab').all()) {
			const box = await boxOf(tab);
			expect(box.y, `with the column ${pixels}px narrower`).toBeGreaterThanOrEqual(y);
			expect(box.y + box.height).toBeLessThanOrEqual(y + height);
		}
	}
	await page.getByRole('button', { name: 'More panes' }).click();
	await app.menu.getByRole('menuitem', { name: 'Parameters' }).click();
	await expect(app.explorer).toBeHidden();
	await expect(app.parameters).toBeVisible();

	// The search shortcut brings the Explorer forward.
	await page.keyboard.press('Control+f');
	await expect(page.locator('#model-search-input')).toBeFocused();
});
