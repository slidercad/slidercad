import { expect, test } from './app';

test("a parameter's description shows while the pointer rests on its name", async ({ app }) => {
	await app.open('Gridfinity Bin');
	const tooltip = app.page.getByRole('tooltip');
	const control = app.parameters.locator('input[type="number"][aria-describedby]').first();
	const label = app.parameters.locator(`label[for="${await control.getAttribute('id')}"]`);
	const description = await app.page
		.locator(`[id="${await control.getAttribute('aria-describedby')}"]`)
		.evaluate((el) => el.textContent ?? '');

	await label.hover();
	await expect(tooltip).toHaveText(description);
	await control.hover();
	await expect(tooltip).toBeHidden();

	// Clicking a name still goes to its control, without the description in the way.
	await label.click();
	await expect(control).toBeFocused();
	await expect(tooltip).toBeHidden();
});

test('Alt and an arrow steps through the presets, also right after picking one', async ({ app }) => {
	await app.open('Gridfinity Bin');
	const picker = app.parameters.getByRole('button', { name: /^Preset / }).first();
	const list = app.page.getByRole('listbox');

	await picker.click();
	const names = list.getByRole('option');
	expect(await names.count()).toBeGreaterThan(1);
	await names.first().click();
	const first = await picker.textContent();

	await app.page.keyboard.press('Alt+ArrowDown');
	await expect(list).toBeHidden();
	await expect(picker).not.toHaveText(first ?? '');
	await app.page.keyboard.press('Alt+ArrowUp');
	await expect(picker).toHaveText(first ?? '');
});
