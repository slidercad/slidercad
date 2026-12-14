import { describe, expect, it } from 'vitest';
import { DEFAULT_THEME, LIGHT_THEMES, normalizeTheme, THEME_OPTIONS } from './themes';

describe('normalizeTheme', () => {
	it('keeps every shipped theme', () => {
		for (const option of THEME_OPTIONS) {
			expect(normalizeTheme(option.id)).toBe(option.id);
		}
	});

	it('falls back to the default for removed or unknown themes', () => {
		for (const saved of ['dracula', 'emerald', 'system', '', null, undefined]) {
			expect(normalizeTheme(saved)).toBe(DEFAULT_THEME);
		}
	});
});

describe('LIGHT_THEMES', () => {
	it('lists only the light theme', () => {
		expect([...LIGHT_THEMES]).toEqual(['slider-light']);
		expect(THEME_OPTIONS.map((o) => o.id)).toEqual(expect.arrayContaining([...LIGHT_THEMES]));
	});
});
