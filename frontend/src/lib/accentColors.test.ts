import { describe, expect, it } from 'vitest';
import {
	accentVariables,
	fillAsText,
	hexToRgb,
	hslToRgb,
	normalizeHex,
	rgbToHex,
	rgbToHsl,
	textOnFill,
} from './accentColors';
import { blend, contrastRatio, TEXT_MIN_CONTRAST, type Rgb } from './contrast';

const DARK_PANES: Rgb[] = [
	[40, 42, 54],
	[35, 37, 47],
	[31, 32, 41],
];
const LIGHT_PANES: Rgb[] = [
	[247, 247, 247],
	[235, 235, 235],
	[224, 224, 224],
];

describe('normalizeHex', () => {
	it('reads the usual ways of writing a hex colour', () => {
		for (const text of ['#FF8800', 'ff8800', ' #f80 ']) expect(normalizeHex(text)).toBe('#ff8800');
	});

	it('refuses anything else', () => {
		for (const text of ['', '#ff88', 'orange', '#gg0000', 'url(x)']) expect(normalizeHex(text)).toBeNull();
	});
});

describe('HSL conversion', () => {
	it('gives back every colour it was given', () => {
		for (const hex of ['#000000', '#ffffff', '#808080', '#ff0000', '#12ab9f', '#5fb0ff', '#b4004e']) {
			expect(rgbToHex(hslToRgb(rgbToHsl(hexToRgb(hex)!)))).toBe(hex);
		}
	});
});

describe('readable text', () => {
	const FILLS = ['#000000', '#ffffff', '#ffff00', '#0000ff', '#808080', '#7a1f1f', '#5fb0ff'];

	it('reads on any fill', () => {
		for (const hex of FILLS) {
			const fill = hexToRgb(hex)!;
			expect(contrastRatio(textOnFill(fill), fill), hex).toBeGreaterThanOrEqual(TEXT_MIN_CONTRAST);
		}
	});

	it('reads on every pane, and on a soft wash of itself, in dark and light themes', () => {
		for (const panes of [DARK_PANES, LIGHT_PANES]) {
			for (const hex of FILLS) {
				const fill = hexToRgb(hex)!;
				const text = fillAsText(fill, panes);
				for (const pane of panes) {
					expect(contrastRatio(text, pane), hex).toBeGreaterThanOrEqual(TEXT_MIN_CONTRAST);
					expect(contrastRatio(text, blend(fill, pane, 0.18)), hex).toBeGreaterThanOrEqual(TEXT_MIN_CONTRAST);
				}
			}
		}
	});

	it('leaves a fill that already reads as it is', () => {
		expect(fillAsText(hexToRgb('#ffd27a')!, DARK_PANES)).toEqual(hexToRgb('#ffd27a'));
	});
});

describe('accentVariables', () => {
	it('sets the fill, the text on it and the text shade for each role chosen', () => {
		expect(Object.keys(accentVariables({ secondary: '#ff8800' }, DARK_PANES))).toEqual([
			'--color-secondary',
			'--color-secondary-content',
			'--secondary-text-color',
		]);
	});

	it('skips a colour it cannot read, as in a hand-edited config', () => {
		expect(accentVariables({ primary: 'red; }' }, DARK_PANES)).toEqual({});
	});
});
