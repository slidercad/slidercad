import type { Locator, Page } from '@playwright/test';
import { expect, test } from './app';

type Box = NonNullable<Awaited<ReturnType<Locator['boundingBox']>>>;

const boxOf = async (element: Locator): Promise<Box> => (await element.boundingBox())!;

/** The bar that lights up when a pane would go above or below the one with this box. */
const barAlong = (box: Box, edge: 'top' | 'bottom'): Box => {
	const height = 6;
	return { ...box, height, y: edge === 'top' ? box.y : box.y + box.height - height };
};

/** Takes a pane by its title or tab to a point given as a share of another element's width and height. */
async function hold(page: Page, handle: Locator, onto: Locator, across: number, down: number): Promise<void> {
	await handle.hover();
	await page.mouse.down();
	const { x, y, width, height } = await boxOf(onto);
	await page.mouse.move(x + width * across, y + height * down, { steps: 5 });
}

/** The same, and lets go of it there. */
async function drag(...to: Parameters<typeof hold>): Promise<void> {
	await hold(...to);
	await to[0].mouse.up();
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
	const parametersTitle = app.parameters.getByTitle('Parameters', { exact: true });

	// Escape puts it back.
	const before = await boxOf(app.parameters);
	await parametersTitle.hover();
	await page.mouse.down();
	await page.mouse.move(400, 400, { steps: 5 });
	await page.keyboard.press('Escape');
	await page.mouse.up();
	expect(await boxOf(app.parameters)).toEqual(before);

	await drag(page, parametersTitle, app.explorer, 0.5, 0.95);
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

test('panes stay where they are during a drag, which lights up where the dragged one would go', async ({ app }) => {
	const { page } = app;
	await app.open('Gridfinity Bin');
	const panes = [app.explorer, app.parameters, page.locator('#cad-viewer-root')];
	const boxes = () => Promise.all(panes.map(boxOf));
	const dropArea = page.locator('.pane-drop-area');
	const title = app.explorer.getByText('Explorer', { exact: true });
	const before = await boxes();
	const [explorer, parameters] = before;

	await hold(page, title, app.parameters, 0.5, 0.95);
	await expect(dropArea).toBeVisible();
	expect(await boxOf(dropArea)).toEqual(barAlong(parameters, 'bottom'));
	await expect(page.getByText('Explorer · Below Parameters')).toBeVisible();
	expect(await boxes()).toEqual(before);
	await expect(app.explorer).toHaveCSS('opacity', '0.45');
	await expect(app.parameters).toHaveCSS('opacity', '1');

	// Back where it came from, a drop would do nothing.
	await page.mouse.move(explorer.x + explorer.width / 2, explorer.y + explorer.height / 2, { steps: 5 });
	await expect(dropArea).toHaveCSS('opacity', '0');
	await page.keyboard.press('Escape');
	await page.mouse.up();
	await expect(dropArea).toHaveCount(0);
	await expect(app.explorer).toHaveCSS('opacity', '1');
	expect(await boxes()).toEqual(before);

	await drag(page, title, app.parameters, 0.5, 0.95);
	await expect.poll(async () => (await boxOf(app.explorer)).x).toBe(parameters.x);
	const above = await boxOf(app.parameters);
	expect((await boxOf(app.explorer)).y).toBe(above.y + above.height + 1);
	await expect(app.explorer).toHaveCSS('opacity', '1');
});

for (const section_style of ['full-width', 'cards']) {
	test.describe(`with sections drawn as ${section_style}`, () => {
		test.use({ settings: { section_style } });

		test('two stacked panes swap places by dragging either past the other', async ({ app }) => {
			const { page } = app;
			await app.open('Gridfinity Bin');
			const title = (pane: Locator, name: string) => pane.getByTitle(name, { exact: true });
			const explorerTitle = title(app.explorer, 'Explorer');
			const parametersTitle = title(app.parameters, 'Parameters');
			await drag(page, parametersTitle, app.explorer, 0.5, 0.95);
			const boxes = async () => [await boxOf(app.explorer), await boxOf(app.parameters)];
			const before = await boxes();
			const [upper, lower] = before;
			expect(upper.y).toBeLessThan(lower.y);

			// The one below to the top of the other.
			await hold(page, parametersTitle, app.explorer, 0.5, 0.1);
			expect(await boxOf(page.locator('.pane-drop-area'))).toEqual(barAlong(upper, 'top'));
			expect(await boxes()).toEqual(before);
			await page.mouse.up();
			await expect.poll(boxes).toEqual([lower, upper]);

			// And the one above, now the parameters, to the bottom of the other.
			await hold(page, parametersTitle, app.explorer, 0.5, 0.9);
			expect(await boxOf(page.locator('.pane-drop-area'))).toEqual(barAlong(lower, 'bottom'));
			expect(await boxes()).toEqual([lower, upper]);
			await page.mouse.up();
			await expect.poll(boxes).toEqual(before);
			await expect(explorerTitle).toBeVisible();
		});
	});
}

test('tabs are dragged into another order, or all together by their header', async ({ app }) => {
	const { page } = app;
	await app.open('Gridfinity Bin');
	await app.pickFromLayoutMenu('Left Sidebar');
	const tabs = page.getByRole('tablist', { name: 'Panes' }).getByRole('tab');
	const [parametersTab, readmeTab] = ['Parameters', 'README'].map((name) => page.getByRole('tab', { name }));
	await expect(tabs).toHaveText(['Parameters', 'README']);
	const before = await boxOf(app.parameters);

	// They change places before the tab is let go of.
	await hold(page, readmeTab, parametersTab, 0.2, 0.5);
	await expect(tabs).toHaveText(['README', 'Parameters']);
	await expect(page.locator('.pane-drop-area')).toHaveCount(0);
	await page.mouse.up();
	await expect(tabs).toHaveText(['README', 'Parameters']);
	await expect(app.parameters).toBeVisible();
	expect(await boxOf(app.parameters)).toEqual(before);

	await drag(page, readmeTab, parametersTab, 0.8, 0.5);
	await expect(tabs).toHaveText(['Parameters', 'README']);

	// The header beside them moves them all.
	const row = await boxOf(page.getByRole('tablist', { name: 'Panes' }));
	const view = await boxOf(page.locator('#cad-viewer-root'));
	await page.mouse.move(row.x + row.width - 4, row.y + row.height / 2);
	await page.mouse.down();
	await page.mouse.move(view.x + view.width * 0.9, view.y + view.height / 2, { steps: 5 });
	await page.mouse.up();
	await expect(tabs).toHaveText(['Parameters', 'README']);
	const explorer = await boxOf(app.explorer);
	expect((await boxOf(app.parameters)).x).toBeGreaterThan(explorer.x + explorer.width);
});

test('a collapsed pane leaves its room to the others, and comes back where it was', async ({ app }) => {
	const { page } = app;
	await app.open('Gridfinity Bin');
	const view = page.locator('#cad-viewer-root');
	const [explorer, viewBefore] = [await boxOf(app.explorer), await boxOf(view)];

	await app.explorer.getByRole('button', { name: 'Collapse Column' }).click();
	await expect(app.explorer).toBeHidden();
	await expect.poll(async () => (await boxOf(view)).width).toBeGreaterThan(viewBefore.width + 200);

	await page.reload();
	await expect(app.parameters).toBeVisible();
	await expect(app.explorer).toBeHidden();
	await app.dock.getByRole('button', { name: 'Explorer' }).click();
	await expect(app.explorer).toBeVisible();
	await expect.poll(() => boxOf(app.explorer)).toEqual(explorer);

	// In a stack the room goes to the pane that is left.
	await drag(page, app.explorer.getByText('Explorer', { exact: true }), app.parameters, 0.5, 0.05);
	const [above, below] = [await boxOf(app.explorer), await boxOf(app.parameters)];
	expect(above.y).toBeLessThan(below.y);
	await app.explorer.getByRole('button', { name: 'Hide Section' }).click();
	await expect(app.explorer).toBeHidden();
	await expect.poll(async () => (await boxOf(app.parameters)).y).toBe(above.y);
	await app.dock.getByRole('button', { name: 'Explorer' }).click();
	await expect.poll(() => boxOf(app.explorer)).toEqual(above);
	expect(await boxOf(app.parameters)).toEqual(below);
});

test('the dock collapses what is dropped on it, and its icons can be put in another order', async ({ app }) => {
	const { page, dock } = app;
	await app.open('Gridfinity Bin');
	const icon = (name: string) => dock.getByRole('button', { name });
	const names = () => dock.getByRole('button').evaluateAll((icons) => icons.map((each) => each.ariaLabel));

	await drag(page, app.explorer.getByText('Explorer', { exact: true }), dock, 0.5, 0.5);
	await expect(app.explorer).toBeHidden();
	await expect(icon('Explorer')).toHaveAttribute('aria-pressed', 'false');

	await drag(page, icon('README'), icon('Explorer'), 0.5, 0.1);
	expect(await names()).toEqual(['README', 'Explorer', 'Parameters']);
	await page.reload();
	await expect(app.parameters).toBeVisible();
	expect(await names()).toEqual(['README', 'Explorer', 'Parameters']);

	// Collapsing the parameters and README together moves neither icon, and either opens both.
	await app.parameters.getByRole('button', { name: 'Collapse Column' }).click();
	await expect(app.parameters).toBeHidden();
	await expect(dock.getByTitle('Drag to reorder group')).toHaveCount(0);
	expect(await names()).toEqual(['README', 'Explorer', 'Parameters']);
	await icon('README').click();
	await expect(app.parameters).toBeVisible();
	expect(await names()).toEqual(['README', 'Explorer', 'Parameters']);

	// Onto the screen, where it takes its place among the panes.
	await drag(page, icon('Explorer'), page.locator('#cad-viewer-root'), 0.1, 0.5);
	await expect(app.explorer).toBeVisible();
	expect((await boxOf(app.explorer)).x).toBeLessThan((await boxOf(page.locator('#cad-viewer-root'))).x);
});

test('a group of dock icons is moved by its handle, and its icons can be put in another order', async ({ app }) => {
	const { page, dock } = app;
	await app.open('Gridfinity Bin');
	await app.pickFromLayoutMenu('Left Sidebar');
	const icon = (name: string) => dock.getByRole('button', { name });
	const names = () => dock.getByRole('button').evaluateAll((icons) => icons.map((each) => each.ariaLabel));
	const handle = dock.getByTitle('Drag to reorder group');
	await expect(handle).toHaveCount(1);
	await expect.poll(names).toEqual(['Explorer', 'Parameters', 'README']);

	await drag(page, handle, icon('Explorer'), 0.5, 0.1);
	await expect.poll(names).toEqual(['Parameters', 'README', 'Explorer']);
	await drag(page, handle, icon('Explorer'), 0.5, 0.9);
	await expect.poll(names).toEqual(['Explorer', 'Parameters', 'README']);

	await drag(page, icon('README'), icon('Explorer'), 0.5, 0.1);
	await expect.poll(names).toEqual(['Explorer', 'README', 'Parameters']);
	await drag(page, handle, icon('Explorer'), 0.5, 0.1);
	await expect.poll(names).toEqual(['README', 'Parameters', 'Explorer']);
	await page.reload();
	await expect(app.parameters).toBeVisible();
	await expect.poll(names).toEqual(['README', 'Parameters', 'Explorer']);
});

test('a layout is saved, picked again, renamed and deleted', async ({ app }) => {
	const { page } = app;
	await app.open('Gridfinity Bin');
	await drag(page, app.parameters.getByTitle('Parameters', { exact: true }), app.explorer, 0.5, 0.95);
	await app.dock.getByRole('button', { name: 'Explorer' }).click();
	const saved = await boxOf(app.parameters);

	await app.pickFromLayoutMenu('Save Current Layout');
	await page.getByRole('dialog', { name: 'Save Layout' }).getByLabel('Name').fill('Mine');
	await page.keyboard.press('Enter');
	await expect(page.getByRole('dialog')).toBeHidden();

	await app.pickFromLayoutMenu('Default');
	await expect(app.explorer).toBeVisible();
	await page.reload();
	await expect(app.row('Gridfinity Bin')).toBeVisible();
	await app.pickFromLayoutMenu('Mine');
	await expect(app.explorer).toBeHidden();
	await expect.poll(() => boxOf(app.parameters)).toEqual(saved);

	await app.pickFromLayoutMenu('Manage Layouts');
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
	await app.pickFromLayoutMenu('Left Sidebar');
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
		await page.mouse.move((await boxOf(splitter)).x + wider, 400);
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
	await expect(app.explorer.getByRole('searchbox')).toBeFocused();
});
