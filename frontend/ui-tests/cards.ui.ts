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
