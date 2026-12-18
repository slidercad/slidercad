import { expect, test } from './app';

test.use({ settings: { section_style: 'cards' } });

test('cards line up with the header above them', async ({ app }) => {
	await app.open('Gridfinity Bin');
	for (const pane of [app.explorer, app.parameters]) {
		const header = (await pane.locator('.nav-pane__header').boundingBox())!;
		const card = (await pane.locator('.nav-pane__section').first().boundingBox())!;
		expect([card.x, card.width]).toEqual([header.x, header.width]);
	}
});

test('a pane shows its scrollbar only while it is pointed at', async ({ app }) => {
	await app.open('Gridfinity Bin');
	const scroller = app.parameters.locator('.nav-pane__scroll');
	await app.page.locator('#cad-viewer-root').hover();
	await expect(scroller).toHaveCSS('--pane-scrollbar-color', 'rgba(0, 0, 0, 0)');
	await app.parameters.getByRole('tab', { name: 'Parameters' }).hover();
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
