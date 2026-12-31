import { beforeEach, describe, expect, it } from 'vitest';
import { statusDrawer } from './statusDrawer.svelte';

const DRAWERS = ['errorOpen', 'warningOpen', 'buildOpen'] as const;
const open = () => DRAWERS.filter((drawer) => statusDrawer[drawer]);

describe('statusDrawer', () => {
	beforeEach(() => {
		for (const drawer of DRAWERS) statusDrawer[drawer] = false;
	});

	it('closes the open drawer when another one opens', () => {
		for (const drawer of DRAWERS) {
			statusDrawer[drawer] = true;
			expect(open()).toEqual([drawer]);
		}
	});

	it('leaves the open drawer alone when another one closes', () => {
		statusDrawer.buildOpen = true;
		statusDrawer.errorOpen = false;
		statusDrawer.warningOpen = false;
		expect(open()).toEqual(['buildOpen']);
		statusDrawer.buildOpen = false;
		expect(open()).toEqual([]);
	});
});
