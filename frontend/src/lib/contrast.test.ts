import { describe, expect, it } from 'vitest';
import { blend, contrastRatio, relativeLuminance, type Rgb } from './contrast';

const BLACK: Rgb = [0, 0, 0];
const WHITE: Rgb = [255, 255, 255];

describe('relativeLuminance', () => {
	it('is 0 for black and 1 for white', () => {
		expect(relativeLuminance(BLACK)).toBe(0);
		expect(relativeLuminance(WHITE)).toBeCloseTo(1, 10);
	});
});

describe('contrastRatio', () => {
	it('is 21 for black on white, either way round', () => {
		expect(contrastRatio(BLACK, WHITE)).toBeCloseTo(21, 5);
		expect(contrastRatio(WHITE, BLACK)).toBeCloseTo(21, 5);
	});

	it('is 1 for identical colours', () => {
		expect(contrastRatio([120, 130, 140], [120, 130, 140])).toBe(1);
	});

	it('matches the published ratio for #767676 on white (4.54:1)', () => {
		expect(contrastRatio([0x76, 0x76, 0x76], WHITE)).toBeCloseTo(4.54, 2);
	});
});

describe('blend', () => {
	it('returns the foreground at full alpha and the background at none', () => {
		expect(blend(BLACK, WHITE, 1)).toEqual(BLACK);
		expect(blend(BLACK, WHITE, 0)).toEqual(WHITE);
	});

	it('mixes the channels linearly in between', () => {
		expect(blend(BLACK, WHITE, 0.5)).toEqual([127.5, 127.5, 127.5]);
	});

	it('clamps alpha to 0..1', () => {
		expect(blend(BLACK, WHITE, 2)).toEqual(BLACK);
		expect(blend(BLACK, WHITE, -1)).toEqual(WHITE);
	});
});
