import { describe, expect, it } from 'vitest';
import { toneTextClass } from './toneText';

describe('toneTextClass', () => {
	it('maps every coloured tone to its text role token', () => {
		for (const tone of ['primary', 'secondary', 'accent', 'neutral', 'info', 'success', 'warning', 'error']) {
			expect(toneTextClass(tone, true)).toBe(`text-(--${tone}-text-color)!`);
		}
	});

	it('adds nothing for a fill drawn in its own content colour, or for the base tone', () => {
		expect(toneTextClass('error', false)).toBe('');
		expect(toneTextClass('base', true)).toBe('');
	});
});
