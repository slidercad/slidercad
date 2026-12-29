import { expect, test } from './app';

test.use({ settings: { section_style: 'cards' } });

test('cards have the same room on both sides under the header of their pane', async ({ app }) => {
	await app.open('Gridfinity Bin');
	for (const pane of [app.explorer, app.parameters]) {
		const header = (await pane.locator('.nav-pane__header').boundingBox())!;
		const card = (await pane.locator('.nav-pane__section').first().boundingBox())!;
		const before = card.x - header.x;
		expect(before).toBeGreaterThan(0);
		expect(header.x + header.width - (card.x + card.width)).toBe(before);
	}
});

test('a pane shows its scrollbar only while it is pointed at', async ({ app }) => {
	await app.open('Gridfinity Bin');
	const scroller = app.parameters.locator('.nav-pane__scroll');
	await app.page.locator('#cad-viewer-root').hover();
	await expect(scroller).toHaveCSS('--pane-scrollbar-color', 'rgba(0, 0, 0, 0)');
	await app.parameters.getByTitle('Parameters', { exact: true }).hover();
	await expect(scroller).not.toHaveCSS('--pane-scrollbar-color', 'rgba(0, 0, 0, 0)');
});

test('a pane can be resized from anywhere in the gap beside it', async ({ app }) => {
	const { page } = app;
	const splitter = page.getByTitle('Drag to resize the Explorer');
	const width = async () => (await app.explorer.boundingBox())!.width;
	// The gap runs from the splitter to the viewer's toolbar.
	for (const x of [0, 7]) {
		const before = await width();
		await splitter.hover({ position: { x, y: 200 } });
		const { x: left, y: top } = (await splitter.boundingBox())!;
		await page.mouse.down();
		await page.mouse.move(left + x + 40, top + 200);
		await page.mouse.up();
		expect(await width(), `dragged from ${x}px into the gap`).toBeCloseTo(before + 40, 0);
	}
});

test("the viewer's toolbar fits a narrower window while no model is drawn", async ({ app }) => {
	const { page } = app;
	const width = async (selector: string) => (await page.locator(selector).boundingBox())!.width;
	await app.open('Gridfinity Bin');
	// A spec has nothing to draw.
	await app.row('Magnet Disc').click();
	await expect(page.getByRole('button', { name: 'Export model' })).toBeDisabled();
	const before = await width('#cad-viewer-root');
	await page.setViewportSize({ width: 1100, height: 900 });
	await expect.poll(() => width('#cad-viewer-root')).toBeLessThan(before);
	await expect.poll(() => width('.tcv_cad_toolbar')).toBe(await width('#cad-viewer-root'));
});
