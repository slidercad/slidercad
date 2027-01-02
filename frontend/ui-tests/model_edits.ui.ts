import { mkdirSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import { expect, test } from './app';

const SHELF_ARM = `import time
from dataclasses import dataclass

import build123d as b3d
from slidercad import param


@dataclass
class ShelfArmParams:
    reach: float = param(30.0, unit="mm", min=20.0, max=40.0)
    size: float = param(10.0, unit="mm", min=5.0, max=300.0)
    cap: bool = param(False)


def create(params: ShelfArmParams):
    print(f"arm of {params.reach:g}, lug of {params.size:g}")
    parts = {"Lug": b3d.Box(params.size, params.size, params.size)}
    if params.cap:
        parts["Cap"] = b3d.Pos(0, 0, 10) * b3d.Box(params.size, params.size, 1)
    return parts | {"Arm": b3d.Pos(25, 0, 0) * b3d.Box(params.reach, 4, 4)}


def reference(params: ShelfArmParams):
    time.sleep(1)
    return b3d.Pos(0, 0, -20) * b3d.Box(100, 100, 2)
`;

/** Hangs in its first build. */
const PEG_BOARD = `from dataclasses import dataclass

import build123d as b3d


@dataclass
class PegBoardParams:
    pegs: int = 3


def create(params: PegBoardParams):
    print(f"placing {params.pegs} pegs")
    while params.pegs == 3:
        pass
    return b3d.Box(params.pegs, 10, 10)
`;

test('an edit replaces only what changed, and leaves the view as it was', async ({ app }) => {
	const dir = path.join(app.libraryDir, 'shelf_arm');
	mkdirSync(dir, { recursive: true });
	writeFileSync(path.join(dir, 'shelf_arm.py'), SHELF_ARM);
	await expect(app.row('Shelf Arm')).toBeVisible({ timeout: 30_000 });
	await app.row('Shelf Arm').click();

	// The parts are on screen while the reference geometry is still being built.
	const { page } = app;
	const view = page.locator('#cad-viewer-root');
	const exportButton = page.getByRole('button', { name: 'Export model' });
	const names = view.locator('.tv-node-label');
	await view.getByText('Tools', { exact: true }).click();
	await expect(page.getByText(/^Building reference…/)).toBeVisible({ timeout: 45_000 });
	await expect(names).toHaveText([/Shelf Arm/, /Lug/, /Arm/]);
	await expect(exportButton).toBeEnabled();
	await expect(names).toHaveCount(4);

	const lugFaces = view.locator('[data-path$="/Lug"] .tv-icon0');
	await lugFaces.click();
	await expect(lugFaces).toHaveClass(/tcv_button_shape_no/);
	await view.locator('.tcv_tab_clip').click();
	const clip = view.locator('.tcv_inp_value_plane1');
	await clip.fill('5');
	await clip.press('Enter');

	const reach = app.parameters.getByRole('textbox', { name: 'Reach' });
	await reach.fill('36');
	await reach.press('Enter');
	await page.getByRole('button', { name: 'Toggle build details' }).click();
	const details = page.locator('.status-drawer');
	await expect(details).toContainText('Parts left on screen 2 of 3');
	await details.getByText('Show build output').click();
	await expect(details).toContainText('arm of 36');
	await expect(clip).toHaveValue(/^5(\.0*)?$/);
	await view.locator('.tcv_tab_tree').click();
	await expect(lugFaces).toHaveClass(/tcv_button_shape_no/);

	// A hidden part stays hidden when it changes itself, also when a larger grid has everything drawn again.
	const size = app.parameters.getByRole('textbox', { name: 'Size' });
	await size.fill('12');
	await size.press('Enter');
	await expect(details).toContainText('lug of 12');
	await expect(lugFaces).toHaveClass(/tcv_button_shape_no/);
	await size.fill('240');
	await size.press('Enter');
	await expect(details).toContainText('Parts left on screen 0 of 3');
	await expect(lugFaces).toHaveClass(/tcv_button_shape_no/);

	// The search shortcut is for the pane that was used last.
	const search = app.parameters.getByRole('searchbox', { name: 'Search parameters' });
	await expect(search).toBeHidden();
	await page.keyboard.press('Control+f');
	await expect(search).toBeFocused();
	await search.fill('cap');
	await expect(reach).toBeHidden();
	await app.parameters.getByRole('checkbox', { name: 'Cap' }).check();
	await expect(names).toHaveText([/Shelf Arm/, /Lug/, /Cap/, /Arm/, /Reference/]);
	// The arm is third now, and takes the third colour.
	await expect(details).toContainText('Parts left on screen 2 of 4');

	await page.getByRole('button', { name: 'Close model' }).click();
	await expect(page.getByText('No model selected', { exact: true })).toBeVisible();
	await expect(exportButton).toBeHidden();
});

test('what a build that hangs has printed can be read, before and after it is cancelled', async ({ app }) => {
	const dir = path.join(app.libraryDir, 'peg_board');
	mkdirSync(dir, { recursive: true });
	writeFileSync(path.join(dir, 'peg_board.py'), PEG_BOARD);
	await expect(app.row('Peg Board')).toBeVisible({ timeout: 30_000 });
	await app.row('Peg Board').click();

	const { page } = app;
	const toggle = page.getByRole('button', { name: 'Toggle build details' });
	const details = page.locator('.status-drawer');
	const output = details.getByText(/^placing \d pegs/);
	await toggle.click({ timeout: 45_000 });
	await details.getByText('Show build output').click({ timeout: 45_000 });
	await expect(output).toHaveText(/placing 3 pegs/);

	await page.getByRole('button', { name: 'Cancel', exact: true }).click();
	await expect(details).toContainText('Build cancelled');
	await expect(output).toBeVisible();
	await expect(output).toHaveText(/placing 3 pegs/);

	const pegs = app.parameters.getByRole('textbox', { name: 'Pegs' });
	await pegs.fill('4');
	await pegs.press('Enter');
	await expect(details).toContainText('Last build', { timeout: 45_000 });
	await expect(output).toHaveText(/^placing 4 pegs\s*$/);
});
