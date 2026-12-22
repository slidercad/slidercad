import { expect, test } from './app';

test('a pane moves from its menu and is still there after a reload', async ({ app }) => {
	const { page } = app;
	const boxes = async () => {
		const [explorer, parameters] = await Promise.all([app.explorer.boundingBox(), app.parameters.boundingBox()]);
		return { explorer: explorer!, parameters: parameters! };
	};
	const expectBelowExplorer = async () => {
		const { explorer, parameters } = await boxes();
		expect([parameters.x, parameters.width]).toEqual([explorer.x, explorer.width]);
		expect(parameters.y).toBe(explorer.y + explorer.height + 1);
	};
	await app.open('Gridfinity Bin');
	const viewer = await page.locator('#cad-viewer-root canvas').first().elementHandle();

	await app.parameters.getByRole('button', { name: 'Move Parameters' }).click();
	await app.menu.getByRole('menuitem', { name: 'Move Below Explorer' }).click();
	await expectBelowExplorer();
	expect(await viewer!.evaluate((el) => el.isConnected), 'the 3D view was not drawn anew').toBe(true);

	const before = (await boxes()).explorer.height;
	await page.getByTitle('Drag to resize the Explorer. ').hover();
	await page.mouse.down();
	const { x, y } = (await boxes()).parameters;
	await page.mouse.move(x + 50, y + 60);
	await page.mouse.up();
	expect((await boxes()).explorer.height).toBeGreaterThan(before + 40);

	await page.reload();
	await expect(app.row('Gridfinity Bin')).toBeVisible();
	await expectBelowExplorer();
});

test('the Explorer can share its slot, and the search shortcut brings it forward', async ({ app }) => {
	const { page } = app;
	await app.open('Gridfinity Bin');
	await app.explorer.getByRole('button', { name: 'Move Explorer' }).click();
	await app.menu.getByRole('menuitem', { name: 'Tab with Parameters and README' }).click();
	await expect(app.explorer).toBeVisible();
	await expect(app.parameters).toBeHidden();

	await page.getByRole('tab', { name: 'Parameters' }).click();
	await expect(app.explorer).toBeHidden();
	await app.parameters.getByRole('button', { name: 'Open the README at Overhang' }).click();
	await expect(page.getByRole('tab', { name: 'README' })).toHaveAttribute('aria-selected', 'true');

	await page.keyboard.press('Control+f');
	await expect(page.locator('#model-search-input')).toBeFocused();
});
