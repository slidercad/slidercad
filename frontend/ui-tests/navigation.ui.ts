import { writeFileSync } from 'node:fs';
import path from 'node:path';
import { expect, test } from './app';

const filler = 'A line of text.\n\n'.repeat(80);

test("a component's README opens beside the model, and back returns to the same line", async ({ app }) => {
	const write = (dir: string, text: string) => writeFileSync(path.join(app.libraryDir, dir, 'README.md'), text);
	write('gridfinity_bin', `# Bin\n\n${filler}[The magnets](../specs/magnet_disc/)\n\n${filler}`);
	write('specs/magnet_disc', `# Disc\n\n${filler}`);
	// The spec had no README. A link to it opens the spec itself until the app has noticed the new file.
	await app.page.reload();
	await app.open('Gridfinity Bin');
	const { page } = app;
	const back = page.getByRole('button', { name: 'Back', exact: true });
	await expect(back).toBeDisabled();

	await page.getByRole('tab', { name: 'README' }).click();
	const link = page.getByRole('link', { name: 'The magnets' });
	await link.click();
	await expect(page.getByRole('heading', { name: 'Disc' })).toBeInViewport();
	await expect(page.getByText('README of Magnet Disc')).toBeVisible();

	await page.keyboard.press('Alt+ArrowLeft');
	await expect(link).toBeInViewport();
	await page.keyboard.press('Alt+ArrowRight');
	await expect(page.getByRole('heading', { name: 'Disc' })).toBeInViewport();

	await back.click();
	await back.click();
	await expect(page.getByRole('tab', { name: 'Parameters' })).toHaveAttribute('aria-selected', 'true');
	await expect(back).toBeDisabled();
});

test("a mouse's back button returns the parameters to where they were scrolled", async ({ app }) => {
	await app.page.setViewportSize({ width: 1400, height: 500 });
	await app.open('Gridfinity Bin');
	const book = app.parameters.getByRole('button', { name: 'Open the README at Overhang' });
	await book.click();
	await expect(book).toBeHidden();
	await app.page.evaluate(() => {
		for (const type of ['mousedown', 'mouseup']) {
			document.body.dispatchEvent(new MouseEvent(type, { button: 3, bubbles: true, cancelable: true }));
		}
	});
	await expect(book).toBeInViewport();
});
