import { mkdirSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import { expect, test } from './app';

// Round and tall, so that the middle of the 3D view is on its side and away from its edges.
const MODEL = `from dataclasses import dataclass

import build123d as b3d
from slidercad import param


@dataclass
class RoundPostParams:
    diameter: float = param(20.0, unit="mm", min=10.0, max=40.0)


def create(params: RoundPostParams):
    return b3d.Cylinder(params.diameter / 2, 60)
`;

test('a face clicked in the 3D view is measured and told to the agent', async ({ app }) => {
	const dir = path.join(app.libraryDir, 'round_post');
	mkdirSync(dir, { recursive: true });
	writeFileSync(path.join(dir, 'round_post.py'), MODEL);
	await expect(app.row('Round Post')).toBeVisible({ timeout: 30_000 });
	await app.open('Round Post');

	const { page } = app;
	const canvas = page.locator('#cad-viewer-root canvas').first();
	const selection = page.getByRole('group', { name: 'Viewport selection' });
	await canvas.click();
	await expect(selection).toContainText('Cylindrical face · Ø20 mm');

	// The dialog keeps Escape for itself, and then it clears the selection.
	await selection.getByRole('button', { name: 'Ask' }).click();
	const dialog = page.getByRole('dialog', { name: /^Ask/ });
	await expect(dialog).toContainText('convex cylindrical face, diameter 20 mm');
	await page.keyboard.press('Escape');
	await expect(dialog).toBeHidden();
	await expect(selection).toBeVisible();
	await page.keyboard.press('Escape');
	await expect(selection).toHaveCount(0);

	// Other values make other faces, which can be picked in turn.
	await canvas.click();
	await expect(selection).toBeVisible();
	const diameter = app.parameters.getByRole('textbox', { name: 'Diameter' });
	await diameter.fill('30');
	await diameter.press('Enter');
	await expect(selection).toHaveCount(0);
	await expect(page.getByRole('button', { name: 'Export model' })).toBeEnabled();
	await expect(async () => {
		await canvas.click();
		await expect(selection).toContainText('Ø30 mm', { timeout: 2_000 });
	}).toPass();
});
