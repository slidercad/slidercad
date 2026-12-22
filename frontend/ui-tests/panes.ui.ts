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

test('tabs are dragged into another order, or all together by their header', async ({ app }) => {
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

	// The header beside them moves them all.
	const row = await boxOf(page.getByRole('tablist', { name: 'Panes' }));
	const explorer = await boxOf(app.explorer);
	await page.mouse.move(row.x + row.width - 4, row.y + row.height / 2);
	await page.mouse.down();
	await page.mouse.move(explorer.x + explorer.width / 2, explorer.y + explorer.height * 0.95, { steps: 5 });
	await page.mouse.up();
	await expect(tabs).toHaveText(['Parameters', 'README']);
	expect((await boxOf(app.parameters)).x).toBe(explorer.x);
});

test('a collapsed pane leaves its room to the others, and comes back where it was', async ({ app }) => {
	const { page } = app;
	await app.open('Gridfinity Bin');
	const view = page.locator('#cad-viewer-root');
	const [explorer, viewBefore] = [await boxOf(app.explorer), await boxOf(view)];

	await page.getByRole('button', { name: 'Collapse Explorer' }).click();
	await expect(app.explorer).toBeHidden();
	await expect.poll(async () => (await boxOf(view)).width).toBeGreaterThan(viewBefore.width + 200);

	await page.reload();
	await expect(page.getByRole('button', { name: 'Collapse Parameters' })).toBeVisible();
	await expect(app.explorer).toBeHidden();
	await page.getByRole('button', { name: 'Show Explorer' }).click();
	await expect(app.explorer).toBeVisible();
	await expect.poll(() => boxOf(app.explorer)).toEqual(explorer);

	// In a stack the room goes to the pane that is left.
	await drag(page, app.explorer.getByText('Explorer', { exact: true }), app.parameters, 0.5, 0.2);
	const [above, below] = [await boxOf(app.explorer), await boxOf(app.parameters)];
	expect(above.y).toBeLessThan(below.y);
	await app.explorer.getByText('Explorer', { exact: true }).dblclick();
	await expect(app.explorer).toBeHidden();
	await expect.poll(async () => (await boxOf(app.parameters)).y).toBe(above.y);
	await page.getByRole('button', { name: 'Show Explorer' }).click();
	await expect.poll(() => boxOf(app.explorer)).toEqual(above);
	expect(await boxOf(app.parameters)).toEqual(below);
});

test('tabs collapse to one box of icons, which can be moved and opened together', async ({ app }) => {
	const { page } = app;
	await app.open('Gridfinity Bin');
	const icon = (name: string) => page.getByRole('button', { name: `Show ${name}` });
	const docks = page.getByRole('group', { name: 'Collapsed panes' });
	const view = page.locator('#cad-viewer-root');
	await page.getByRole('button', { name: 'Collapse Parameters and README' }).click();
	await expect(app.parameters).toBeHidden();

	// Across to a side that has no icons yet, together.
	const grip = page.locator('.pane-rail__grip');
	await drag(page, grip, app.explorer, 0.05, 0.5);
	await expect(docks).toHaveCount(1);
	expect((await boxOf(docks)).x).toBeLessThan((await boxOf(app.explorer)).x);

	// Out of the box, below the other.
	await drag(page, icon('Parameters'), docks, 0.5, 0.5);
	await expect(grip).toBeHidden();
	expect((await boxOf(icon('Parameters'))).y).toBeGreaterThan((await boxOf(icon('README'))).y);

	// And into it again, then all back on screen.
	await drag(page, icon('Parameters'), icon('README'), 0.5, 0.5);
	await expect(grip).toBeVisible();
	await drag(page, grip, view, 0.9, 0.5);
	await expect(docks).toHaveCount(0);
	await expect(page.getByRole('tablist', { name: 'Panes' }).getByRole('tab')).toHaveText(['README', 'Parameters']);
	await expect(app.parameters).toBeVisible();
});

test('a layout is saved, picked again, renamed and deleted', async ({ app }) => {
	const { page } = app;
	const menuEntry = async (name: string) => {
		await page.getByRole('button', { name: 'Layout view' }).click();
		// Dialogs stay in the page when they are closed, and one of them lists the layouts too.
		await page.getByText(name, { exact: true }).filter({ visible: true }).click();
	};
	await app.open('Gridfinity Bin');
	await drag(page, page.getByRole('tab', { name: 'Parameters' }), app.explorer, 0.5, 0.95);
	await page.getByRole('button', { name: 'Collapse Explorer' }).click();
	const saved = await boxOf(app.parameters);

	await menuEntry('Save Current Layout…');
	await page.getByRole('dialog', { name: 'Save Layout' }).getByLabel('Name').fill('Mine');
	await page.keyboard.press('Enter');
	await expect(page.getByRole('dialog')).toBeHidden();

	await menuEntry('Left and Right');
	await expect(app.explorer).toBeVisible();
	await page.reload();
	await expect(app.row('Gridfinity Bin')).toBeVisible();
	await menuEntry('Mine');
	await expect(app.explorer).toBeHidden();
	await expect.poll(() => boxOf(app.parameters)).toEqual(saved);

	await menuEntry('Manage Layouts…');
	await page.getByRole('button', { name: 'Rename Mine' }).click();
	await page.getByLabel('New name for Mine').fill('Tall');
	await page.keyboard.press('Enter');
	await page.getByRole('button', { name: 'Delete Tall' }).click();
	await page.getByRole('button', { name: 'Delete', exact: true }).click();
	await expect(page.getByText('No saved layouts.')).toBeVisible();
});

test('tabs are all names or all icons, whichever is in front', async ({ app }) => {
	const { page } = app;
	await app.open('Gridfinity Bin');
	await drag(page, app.explorer.getByText('Explorer', { exact: true }), app.parameters, 0.5, 0.5);
	await expect(app.parameters).toBeHidden();

	const row = page.getByRole('tablist', { name: 'Panes' });
	const names = ['Parameters', 'README', 'Explorer'];
	const tabBoxes = () => Promise.all(names.map((name) => boxOf(row.getByRole('tab', { name }))));
	const splitter = page.getByTitle('Drag to resize the parameters. ');
	for (const { wider, asNames } of [
		{ wider: 200, asNames: true },
		{ wider: -400, asNames: false },
	]) {
		await splitter.hover();
		await page.mouse.down();
		await page.mouse.move((await boxOf(splitter)).x - wider, 400);
		await page.mouse.up();
		const before = await tabBoxes();
		for (const name of names) {
			await row.getByRole('tab', { name }).click();
			await expect(row.getByRole('tab', { selected: true })).toHaveText(name);
			for (const each of names) await expect(row.getByText(each)).toBeVisible({ visible: asNames });
			expect(await tabBoxes(), `with ${name} in front`).toEqual(before);
		}
		const { x, y, width, height } = await boxOf(row);
		for (const box of before) {
			expect(box.y).toBeGreaterThanOrEqual(y);
			expect(box.y + box.height).toBeLessThanOrEqual(y + height);
			expect(box.x + box.width).toBeLessThanOrEqual(x + width + 1);
		}
	}

	// The search shortcut brings the Explorer forward.
	await row.getByRole('tab', { name: 'README' }).click();
	await expect(app.explorer).toBeHidden();
	await page.keyboard.press('Control+f');
	await expect(page.locator('#model-search-input')).toBeFocused();
});
