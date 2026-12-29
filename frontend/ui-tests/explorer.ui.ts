import { existsSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import { expect, test } from './app';

test('a model row takes a right-click anywhere on it', async ({ app }) => {
	const row = app.row('Gridfinity Bin');
	const { height } = (await row.boundingBox())!;
	for (const y of [1, height / 2, height - 1]) {
		await row.click({ button: 'right', position: { x: 60, y } });
		await expect(app.menu, `right-click ${y}px down the row`).toHaveAccessibleName('Actions for Gridfinity Bin');
		await app.page.keyboard.press('Escape');
		await expect(app.menu).toBeHidden();
	}
});

test('a README heading link scrolls the README, not the app', async ({ app }) => {
	const filler = 'A line of text.\n\n'.repeat(80);
	writeFileSync(
		path.join(app.libraryDir, 'gridfinity_bin', 'README.md'),
		`# Bin\n\n[Jump to the end](#the-end)\n\n${filler}## The End\n\n${filler}`,
	);
	// Short enough that the Explorer's list is taller than the window.
	await app.page.setViewportSize({ width: 1400, height: 300 });
	await app.open('Gridfinity Bin');
	await app.page.getByRole('tab', { name: 'README' }).click();
	await app.page.getByRole('link', { name: 'Jump to the end' }).click();
	await expect(app.page.getByRole('heading', { name: 'The End' })).toBeInViewport();
	expect(await app.page.evaluate(() => document.documentElement.scrollTop)).toBe(0);
});

test('a parameter the README explains opens it at that section', async ({ app }) => {
	const filler = 'A line of text.\n\n'.repeat(80);
	writeFileSync(
		path.join(app.libraryDir, 'gridfinity_bin', 'README.md'),
		`# Bin\n\n${filler}## Parameters\n\n### Overhang\n\n${filler}`,
	);
	await app.open('Gridfinity Bin');
	await app.page.getByRole('button', { name: 'Open the README at Overhang' }).click();
	await expect(app.page.getByRole('tab', { name: 'README' })).toHaveAttribute('aria-selected', 'true');
	const heading = app.page.getByRole('heading', { name: 'Overhang' });
	await expect(heading).toBeInViewport();
	await expect(heading).toHaveAttribute('aria-current', 'true');
});

test('the presets arrow says what it opens, and whether it is open', async ({ app }) => {
	const arrow = app.explorer.getByRole('button', { name: /^\d+ presets? of Gridfinity Bin$/ });
	await expect(arrow).toHaveAttribute('aria-expanded', 'false');
	await arrow.click();
	await expect(arrow).toHaveAttribute('aria-expanded', 'true');
});

test('a folder has a menu of its own, and a new model can go in it', async ({ app }) => {
	await app.row('Components').click({ button: 'right' });
	await expect(app.menu).toHaveAccessibleName('Actions for folder Components');
	await app.menu.getByRole('menuitem', { name: 'Create New' }).click();

	const dialog = app.page.getByRole('dialog', { name: 'Create New' });
	await dialog.getByLabel('Name').fill('test_clip');
	await expect(dialog).toContainText('components/test_clip/test_clip.py');
	await dialog.getByRole('button', { name: 'Create Model' }).click();
	await expect(app.row('Test Clip')).toBeVisible();
	expect(existsSync(path.join(app.libraryDir, 'components', 'test_clip', 'test_clip.py'))).toBe(true);
});

test('a model dragged onto a folder moves directly when no imports change, and confirms when imports do', async ({
	app,
}) => {
	// Gridfinity Bin has no importers, so dropping it onto Components moves it straight there.
	await app.row('Gridfinity Bin').dragTo(app.row('Components'));
	const moved = path.join(app.libraryDir, 'components', 'gridfinity_bin', 'gridfinity_bin.py');
	await expect.poll(() => existsSync(moved)).toBe(true);
	await expect(app.page.getByRole('dialog', { name: 'Move Model' })).toHaveCount(0);
	await expect(app.explorer.locator('button[data-model-id="demo/components/gridfinity_bin"]')).toBeVisible();
	await expect(app.page.getByText('Moving…')).toHaveCount(0);

	// Dragging back onto the library header moves it directly back to the library root.
	await app.row('Gridfinity Bin').dragTo(app.row('Demo Library'));
	const restored = path.join(app.libraryDir, 'gridfinity_bin', 'gridfinity_bin.py');
	await expect.poll(() => existsSync(restored)).toBe(true);
	await expect(app.explorer.locator('button[data-model-id="demo/gridfinity_bin"]')).toBeVisible();
	await expect(app.page.getByText('Moving…')).toHaveCount(0);

	// Gridfinity Base is imported by Gridfinity Bin, so dragging it asks to confirm the import update.
	await expect(app.row('Gridfinity Base')).toBeVisible();
	await app.row('Gridfinity Base').dragTo(app.row('Specs'));
	const dialog = app.page.getByRole('dialog', { name: 'Move Model' });
	await expect(dialog.getByRole('radio', { name: 'specs/', exact: true })).toBeChecked();
	await dialog.getByRole('button', { name: 'Move & Update Imports' }).click();
	await expect(dialog).toBeHidden();
	const movedBase = path.join(app.libraryDir, 'specs', 'gridfinity_base', 'gridfinity_base.py');
	expect(existsSync(movedBase)).toBe(true);
});
