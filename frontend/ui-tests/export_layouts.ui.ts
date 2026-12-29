import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import type { Download, Locator } from '@playwright/test';
import { expect, test } from './app';

const MODEL = `from dataclasses import dataclass

import build123d as b3d
from slidercad import export_layout, param


@dataclass
class ClipPairParams:
    size: float = param(10.0, unit="mm", min=5.0, max=30.0)


def create(params: ClipPairParams):
    base = b3d.Box(params.size, params.size, 2)
    return {"Base": base, "Cover": b3d.Pos(0, 0, 10) * b3d.Box(params.size, params.size, 3)}


def reference(params: ClipPairParams):
    return b3d.Pos(0, 0, -10) * b3d.Box(40, 40, 1)


@export_layout("3D print")
def print_flat(parts):
    """Side by side on the bed."""
    return parts
`;

const BROKEN_LAYOUT = `

@export_layout("Mill, side 2", arrange=False)
def mill_back(parts):
    raise ValueError("no such side")
`;

function writeModel(libraryDir: string, source: string): void {
	const dir = path.join(libraryDir, 'clip_pair');
	mkdirSync(dir, { recursive: true });
	writeFileSync(path.join(dir, 'clip_pair.py'), source);
}

async function savedFile(download: Download): Promise<string> {
	return readFileSync(await download.path(), 'latin1');
}

/** Exports from the open dialog, and returns the browser's download. */
async function exportFrom(dialog: Locator): Promise<Download> {
	const [download] = await Promise.all([
		dialog.page().waitForEvent('download'),
		dialog.getByRole('button', { name: /^Export \./ }).click(),
	]);
	return download;
}

test('export layouts switch in the 3D view, fail alone, and follow the file', async ({ app }) => {
	writeModel(app.libraryDir, MODEL + BROKEN_LAYOUT);
	await expect(app.row('Clip Pair')).toBeVisible({ timeout: 30_000 });
	const switcher = app.page.getByRole('group', { name: 'Export Layout' });
	const layout = (name: string) => switcher.getByRole('button', { name, exact: true });
	const referenceMenu = app.page.getByRole('group', { name: 'Reference geometry' });
	const exportButton = app.page.getByRole('button', { name: 'Export model' });

	await app.open('Gridfinity Bin');
	await expect(switcher).toHaveCount(0);

	await app.open('Clip Pair');
	await expect(switcher.getByRole('button')).toHaveText(['Assembled', '3D print', 'Mill, side 2']);
	await expect(layout('Assembled')).toHaveAttribute('aria-pressed', 'true');
	await expect(referenceMenu).toBeVisible();

	await layout('3D print').click();
	await expect(layout('3D print')).toHaveAttribute('aria-pressed', 'true');
	await expect(referenceMenu).toHaveCount(0);
	await expect(exportButton).toBeEnabled();

	// The error opens its details, which leave the way back in reach.
	await layout('Mill, side 2').click();
	await expect(app.page.getByText('no such side').first()).toBeVisible();
	await expect(app.page.getByText('Export layout failed').first()).toBeVisible();
	await expect(exportButton).toBeDisabled();
	await layout('Assembled').click();
	await expect(app.page.getByText('no such side')).toHaveCount(0);
	await expect(exportButton).toBeEnabled();
	await expect(referenceMenu).toBeVisible();

	// The layout on screen goes from the file.
	await layout('Mill, side 2').click();
	await expect(exportButton).toBeDisabled();
	writeModel(app.libraryDir, MODEL);
	await expect(layout('Mill, side 2')).toHaveCount(0);
	await expect(layout('Assembled')).toHaveAttribute('aria-pressed', 'true');
	await expect(exportButton).toBeEnabled();
});

test('the Export dialog exports a layout, some of its parts, and one file per part', async ({ app }) => {
	writeModel(app.libraryDir, MODEL);
	await expect(app.row('Clip Pair')).toBeVisible({ timeout: 30_000 });
	await app.open('Clip Pair');
	await app.page.getByRole('button', { name: 'Export model' }).click();

	const dialog = app.page.getByRole('dialog');
	const layouts = dialog.getByRole('group', { name: 'Export Layout' });
	const filename = dialog.getByRole('textbox', { name: 'Filename' });
	await expect(layouts.getByRole('radio', { name: /^3D print/ })).toBeChecked();
	await expect(dialog.getByText('Using "3D print" (switched from Assembled)')).toBeVisible();
	await expect(filename).toHaveValue('clip_pair');

	await layouts.getByText('Assembled', { exact: true }).click();
	await expect(layouts.getByRole('radio', { name: 'Assembled' })).toBeChecked();
	await expect(filename).toHaveValue('clip_pair_assembled');
	await expect(dialog.getByText('switched from Assembled')).toHaveCount(0);
	expect((await exportFrom(dialog)).suggestedFilename()).toBe('clip_pair_assembled.3mf');

	await layouts.getByText('3D print', { exact: true }).click();
	await expect(filename).toHaveValue('clip_pair');
	await dialog.getByText('One file per part', { exact: true }).click();
	await expect(dialog.getByRole('radio', { name: 'One file per part' })).toBeChecked();
	const all = await exportFrom(dialog);
	expect(all.suggestedFilename()).toBe('clip_pair.zip');
	const both = await savedFile(all);
	expect(both).toContain('clip_pair_base.3mf');
	expect(both).toContain('clip_pair_cover.3mf');
	await expect(dialog.getByText('clip_pair.zip')).toBeVisible();

	const exportFile = dialog.getByRole('button', { name: /^Export \./ });
	await dialog.getByRole('checkbox', { name: 'Base' }).uncheck();
	await expect(dialog.getByText('1 of 2 selected')).toBeVisible();
	const one = await savedFile(await exportFrom(dialog));
	expect(one).toContain('clip_pair_cover.3mf');
	expect(one).not.toContain('clip_pair_base.3mf');
	await dialog.getByRole('checkbox', { name: 'Cover' }).uncheck();
	await expect(exportFile).toBeDisabled();
	await dialog.getByRole('button', { name: 'Select all' }).click();
	await expect(exportFile).toBeEnabled();
});
