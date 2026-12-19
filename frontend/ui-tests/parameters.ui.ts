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
