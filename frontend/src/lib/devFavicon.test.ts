import { describe, expect, it } from 'vitest';
import favicon from '../../public/favicon.svg?raw';
import { tintDevFavicon } from './devFavicon';

describe('tintDevFavicon', () => {
	it('recolours the favicon and keeps its background and border', () => {
		const tinted = tintDevFavicon(favicon);
		expect(favicon).toContain('#6eb5ff');
		expect(tinted).not.toContain('#6eb5ff');
		expect(tinted).toContain('#fb8d34');
		for (const slate of ['#3b3f54', '#191b24', '#575c78']) expect(tinted).toContain(slate);
	});

	it('matches the blue in any case', () => {
		expect(tintDevFavicon('<g stroke="#6EB5FF" fill="#6eb5ff" />')).toBe('<g stroke="#fb8d34" fill="#fb8d34" />');
	});
});
