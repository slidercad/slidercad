import { describe, expect, it } from 'vitest';
import { parseCssColor } from './cssColor';

function expectRgba(css: string, rgb: [number, number, number], alpha = 1, digits = 0) {
	const parsed = parseCssColor(css);
	expect(parsed, css).not.toBeNull();
	parsed!.rgb.forEach((channel, index) => expect(channel, `${css} channel ${index}`).toBeCloseTo(rgb[index], digits));
	expect(parsed!.alpha).toBeCloseTo(alpha, 5);
}

describe('parseCssColor', () => {
	it('reads rgb() and rgba() in comma and space syntax', () => {
		expectRgba('rgb(255, 0, 0)', [255, 0, 0]);
		expectRgba('rgba(10, 20, 30, 0.5)', [10, 20, 30], 0.5);
		expectRgba('rgb(10 20 30 / 50%)', [10, 20, 30], 0.5);
		expectRgba('rgb(100% 0% 50%)', [255, 0, 127.5], 1, 1);
	});

	it('reads transparent as fully transparent', () => {
		expectRgba('transparent', [0, 0, 0], 0);
	});

	it('reads oklch() with a fraction, a percentage or none, and hue units', () => {
		expectRgba('oklch(62.8% 0.2577 29.23)', [255, 0, 0]);
		expectRgba('oklch(0.628 0.2577 29.23)', [255, 0, 0]);
		expectRgba('oklch(0.628 0.2577 0.0812turn)', [255, 0, 0]);
		expectRgba('oklch(1 0 0)', [255, 255, 255]);
		expectRgba('oklch(0 0 0)', [0, 0, 0]);
		expectRgba('oklch(1 none none)', [255, 255, 255]);
	});

	it('reads oklch() alpha as a fraction or a percentage', () => {
		expectRgba('oklch(1 0 0 / 0.5)', [255, 255, 255], 0.5);
		expectRgba('oklch(1 0 0 / 25%)', [255, 255, 255], 0.25);
	});

	it('reads oklab(), including alpha', () => {
		expectRgba('oklab(1 0 0)', [255, 255, 255]);
		expectRgba('oklab(0.62796 0.22486 0.12585)', [255, 0, 0]);
		expectRgba('oklab(0.5 -0.0939693 -0.034202 / 0.7)', [0, 115.5, 121.6], 0.7, 1);
	});

	it('reads color(srgb) and color(srgb-linear)', () => {
		expectRgba('color(srgb 1 0 0)', [255, 0, 0]);
		expectRgba('color(srgb 0.1 0.2 0.3 / 0.5)', [25.5, 51, 76.5], 0.5, 1);
		expectRgba('color(srgb-linear 1 1 1)', [255, 255, 255]);
		expectRgba('color(srgb-linear 0.2140 0.2140 0.2140)', [127.5, 127.5, 127.5], 1, 0);
	});

	it('clamps colours outside the sRGB gamut', () => {
		const parsed = parseCssColor('oklch(0.7 0.4 150)');
		expect(parsed).not.toBeNull();
		for (const channel of parsed!.rgb) {
			expect(channel).toBeGreaterThanOrEqual(0);
			expect(channel).toBeLessThanOrEqual(255);
		}
	});

	it('returns null for forms it does not understand, so they show as unmeasured', () => {
		expect(parseCssColor('color(display-p3 1 0 0)')).toBeNull();
		expect(parseCssColor('currentcolor')).toBeNull();
		expect(parseCssColor('oklch(banana 0 0)')).toBeNull();
		expect(parseCssColor('')).toBeNull();
	});
});
