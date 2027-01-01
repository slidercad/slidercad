import { mkdirSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import { expect, test } from './app';

// A model whose limits, visibility and spec presets follow its other values.
const MODEL = `from dataclasses import dataclass

import build123d as b3d
from slidercad import group, param
from specs.hinge_screw.hinge_screw import HingeScrewParams


@dataclass
class DynamicDemoParams:
    depth: float = param(20.0, unit="mm", min=2.0, max=100.0)
    width: float = param(8.0, unit="mm", min=1.0, max=lambda p: p.depth / 2)
    solid: bool = param(False)
    count: int = param(3, min=1, max=10, when=lambda p: not p.solid)
    ear_width: float = param(6.0, unit="mm", min=2.0, max=30.0)
    screw: HingeScrewParams = group(
        HingeScrewParams,
        preset="small",
        compatible=lambda s, p: s.head_diameter <= p.ear_width or "Head too wide for the hinge ear",
    )
    auto_screw: HingeScrewParams | None = group(
        HingeScrewParams,
        preset=lambda p: "wide" if p.depth > 10 else "small",
        enabled=False,
    )


def create(params: DynamicDemoParams):
    return b3d.Box(min(params.width, params.depth / 2), params.depth, 5)
`;

const SPEC = `__role__ = "spec"

from dataclasses import dataclass

from slidercad import param


@dataclass
class HingeScrewParams:
    head_diameter: float = param(unit="mm", min=1.0, max=20.0)
    length: float = param(unit="mm", min=2.0, max=40.0)
`;

const SPEC_PRESETS = {
	presets: {
		small: { label: 'Small', params: { head_diameter: 4.0, length: 8.0 } },
		wide: { label: 'Wide', params: { head_diameter: 9.0, length: 12.0 } },
	},
};

function addModel(libraryDir: string): void {
	const specDir = path.join(libraryDir, 'specs', 'hinge_screw');
	mkdirSync(specDir, { recursive: true });
	writeFileSync(path.join(specDir, 'hinge_screw.py'), SPEC);
	writeFileSync(path.join(specDir, 'presets.json'), JSON.stringify(SPEC_PRESETS, null, 2));
	const modelDir = path.join(libraryDir, 'dynamic_demo');
	mkdirSync(modelDir, { recursive: true });
	writeFileSync(path.join(modelDir, 'dynamic_demo.py'), MODEL);
}

test('limits, visibility and spec presets follow the other values', async ({ app }) => {
	addModel(app.libraryDir);
	// Tall enough to show every parameter: clicking one that is cut off scrolls the pane, which closes its menu.
	await app.page.setViewportSize({ width: 1400, height: 1200 });
	await expect(app.row('Dynamic Demo')).toBeVisible({ timeout: 30_000 });
	await app.open('Dynamic Demo');
	const params = app.parameters;

	// The width slider stops at half the depth; a width already past it stays, with a notice.
	const widthSlider = params.getByRole('slider', { name: 'Width', exact: true });
	await expect(widthSlider).toHaveAttribute('max', '10');
	const depth = params.getByRole('textbox', { name: /^Depth/ });
	await depth.fill('30');
	await depth.press('Enter');
	await expect(widthSlider).toHaveAttribute('max', '15');
	await depth.fill('10');
	await depth.press('Enter');
	await expect(params.getByText('Above the set max of 5 mm')).toBeVisible();
	await expect(params.getByRole('textbox', { name: /^Width/ })).toHaveValue('8');
	await expect(widthSlider).toHaveAttribute('max', '8');

	// A condition a dict cannot say.
	const count = params.getByRole('textbox', { name: /^Count/ });
	await expect(count).toBeVisible();
	await params.getByRole('checkbox', { name: /^Solid/ }).check();
	await expect(count).toBeHidden();

	// A preset that does not fit is collapsed behind the footer toggle and stays unselectable with its reason.
	await params.getByRole('button', { name: /^Screw preset/ }).click();
	const wide = app.page.getByRole('listbox').getByRole('option', { name: /Wide/ });
	await expect(wide).toHaveCount(0);
	await app.page.getByRole('button', { name: 'Show 1 incompatible' }).click();
	await expect(wide).toHaveAttribute('aria-disabled', 'true');
	await expect(wide).toContainText('Head too wide for the hinge ear');
	await wide.click({ force: true });
	await app.page.keyboard.press('Escape');
	await expect(params.getByRole('button', { name: /^Screw preset/ })).toContainText('Small');

	// Auto names the preset the model picks for the current values.
	const auto = params.getByRole('button', { name: /^Auto Screw preset/ });
	await expect(auto).toContainText('Auto (Small)');
	await depth.fill('20');
	await depth.press('Enter');
	await expect(auto).toContainText('Auto (Wide)');
});
