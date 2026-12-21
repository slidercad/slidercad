import { mkdirSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import { expect, test } from './app';

const SPEC = `__role__ = "spec"

from dataclasses import dataclass

from slidercad import group, param


@dataclass
class ScrewHead:
    diameter: float = param(unit="mm", min=1.0, max=30.0)
    height: float = param(unit="mm", min=0.5, max=20.0)


@dataclass
class MachineScrewParams:
    major_diameter: float = param(unit="mm", min=1.0, max=20.0)
    pitch: float | None = param(None, unit="mm", min=0.1, max=5.0)
    socket: ScrewHead | None = group(ScrewHead, enabled=False)
    flat: ScrewHead | None = group(ScrewHead, enabled=False)
`;

const SPEC_PRESETS = {
	preferred: 'm3',
	presets: {
		m2: {
			label: 'M2',
			params: { major_diameter: 2.0, socket: { diameter: 3.8, height: 2.0 } },
		},
		m3: {
			label: 'M3',
			params: { major_diameter: 3.0, socket: { diameter: 5.5, height: 3.0 } },
		},
		m4: {
			label: 'M4',
			params: {
				major_diameter: 4.0,
				pitch: 0.7,
				socket: { diameter: 7.0, height: 4.0 },
				flat: { diameter: 8.4, height: 2.7 },
			},
		},
	},
};

const MODEL = `from dataclasses import dataclass
from typing import Literal

import build123d as b3d
from slidercad import group, param
from specs.machine_screw.machine_screw import MachineScrewParams


@dataclass
class LatchParams:
    head: Literal["socket", "flat"] = param("flat")
    screw: MachineScrewParams = group(
        MachineScrewParams,
        preset="m4",
        compatible=lambda s, p: getattr(s, p.head) is not None or f"No {p.head} head listed",
    )


def create_latch(params: LatchParams):
    return b3d.Box(20, 20, 5)
`;

function addFixtures(libraryDir: string): void {
	const specDir = path.join(libraryDir, 'specs', 'machine_screw');
	mkdirSync(specDir, { recursive: true });
	writeFileSync(path.join(specDir, 'machine_screw.py'), SPEC);
	writeFileSync(path.join(specDir, 'presets.json'), JSON.stringify(SPEC_PRESETS, null, 2));
	const modelDir = path.join(libraryDir, 'latch');
	mkdirSync(modelDir, { recursive: true });
	writeFileSync(path.join(modelDir, 'latch.py'), MODEL);
}

test('spec groups show Not set, reject incomplete saves, save variants, and filter in models', async ({ app }) => {
	addFixtures(app.libraryDir);
	await expect(app.row('Machine Screw')).toBeVisible({ timeout: 30_000 });
	await expect(app.row('Latch')).toBeVisible({ timeout: 30_000 });

	// Open the spec and check optional plain field placeholder is "Not set", never "Auto".
	await app.row('Machine Screw').click();
	const params = app.parameters;
	const pitch = params.getByRole('spinbutton', { name: /^Pitch/ });
	await expect(pitch).toHaveAttribute('placeholder', 'Not set');
	await expect(pitch).toHaveValue('');

	// Toggle Flat ON on M3 and try to save before filling in its required fields.
	const flatToggle = params.getByRole('checkbox', { name: 'Enable Flat' });
	await flatToggle.check();
	await expect(params.getByRole('spinbutton', { name: /^Diameter/ }).last()).toHaveAttribute(
		'placeholder',
		'Required',
	);
	await params.getByRole('button', { name: 'Update preset' }).click();
	const dialog = app.page.getByRole('dialog');
	await expect(dialog).toBeVisible();
	await dialog.getByRole('radio', { name: /Library/ }).check();
	await dialog.getByRole('button', { name: /Update Library Preset/ }).click();
	await expect(dialog.getByText(/Flat · Diameter/)).toBeVisible();

	// Fill Flat's required fields, save to library, switch presets and back, and verify persistence.
	await dialog.getByRole('button', { name: 'Cancel' }).click();
	const diameterInputs = params.getByRole('spinbutton', { name: /^Diameter/ });
	const heightInputs = params.getByRole('spinbutton', { name: /^Height/ });
	await diameterInputs.last().fill('6.7');
	await diameterInputs.last().press('Enter');
	await heightInputs.last().fill('2.0');
	await heightInputs.last().press('Enter');

	await params.getByRole('button', { name: 'Update preset' }).click();
	await expect(dialog).toBeVisible();
	await dialog.getByRole('radio', { name: /Library/ }).check();
	await dialog.getByRole('button', { name: /Update Library Preset/ }).click();
	await expect(dialog).toBeHidden();

	await params.getByRole('button', { name: /^Preset/ }).click();
	await app.page.getByRole('listbox').getByRole('option', { name: /^M4/ }).click();
	await expect(pitch).toHaveValue('0.7');
	await params.getByRole('button', { name: /^Preset/ }).click();
	await app.page.getByRole('listbox').getByRole('option', { name: /^M3/ }).click();
	await expect(diameterInputs.last()).toHaveValue('6.7');
	await expect(heightInputs.last()).toHaveValue('2');

	// Verify model compatibility filtering and tooltip summary of nested variant groups.
	await app.open('Latch');
	const screwButton = params.getByRole('button', { name: /^Screw preset/ });
	await screwButton.click();
	const m2Option = app.page.getByRole('listbox').getByRole('option', { name: /^M2/ });
	const m3Option = app.page.getByRole('listbox').getByRole('option', { name: /^M3/ });
	const m4Option = app.page.getByRole('listbox').getByRole('option', { name: /^M4/ });
	await expect(m3Option).not.toHaveAttribute('aria-disabled', 'true');
	await expect(m4Option).not.toHaveAttribute('aria-disabled', 'true');
	await expect(m2Option).toHaveCount(0);
	await app.page.getByRole('button', { name: 'Show 1 incompatible' }).click();
	await expect(m2Option).toHaveAttribute('aria-disabled', 'true');
	await expect(m2Option).toContainText('No flat head listed');
	await app.page.keyboard.press('Escape');

	// Hover the Spec link to verify nested variant values render in the summary tooltip.
	await params.getByRole('button', { name: /Open Machine Screw spec/ }).hover();
	await expect(app.page.getByText('Flat · Diameter')).toBeVisible();
	await expect(app.page.getByText('8.4 mm')).toBeVisible();

	// Switch Head to socket: M2 becomes selectable, and its tooltip shows Flat as "Not set".
	await params.getByRole('combobox', { name: /^Head/ }).selectOption('socket');
	await screwButton.click();
	await expect(app.page.getByRole('button', { name: /incompatible/ })).toHaveCount(0);
	await expect(app.page.getByRole('listbox').getByRole('option', { name: /^M2/ })).not.toHaveAttribute(
		'aria-disabled',
		'true',
	);
	await app.page.getByRole('listbox').getByRole('option', { name: /^M2/ }).click();
	await params.getByRole('button', { name: /Open Machine Screw spec/ }).hover();
	await expect(app.page.getByText('Flat', { exact: true })).toBeVisible();
	await expect(app.page.getByText('Not set').first()).toBeVisible();
});
