import { beforeEach, describe, expect, it } from 'vitest';
import { timingsOf } from './buildTimings';
import { statusDrawer } from './statusDrawer.svelte';
import { studio } from './studioState.svelte';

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

	it('folds the output again once the details close, and not between builds', () => {
		statusDrawer.buildOpen = true;
		statusDrawer.outputOpen = true;
		studio.buildStartedAt = 1;
		studio.buildStartedAt = null;
		expect(statusDrawer.outputOpen).toBe(true);
		statusDrawer.errorOpen = false;
		expect(statusDrawer.outputOpen).toBe(true);
		statusDrawer.buildOpen = false;
		expect(statusDrawer.outputOpen).toBe(false);
	});

	describe('the build details', () => {
		beforeEach(() => {
			studio.status = { kind: 'idle' };
			studio.buildStartedAt = null;
			studio.liveOutput = null;
		});

		it('are there from the first build on, and after it was cancelled', () => {
			expect(statusDrawer.build).toBeNull();
			studio.buildStartedAt = 1;
			expect(statusDrawer.build).toMatchObject({ title: 'Building', output: '' });
			studio.liveOutput = 'cutting';
			expect(statusDrawer.build).toMatchObject({ title: 'Building', output: 'cutting' });
			studio.buildStartedAt = null;
			studio.liveOutput = null;
			studio.status = { kind: 'cancelled', output: 'cutting' };
			expect(statusDrawer.build).toMatchObject({ title: 'Build cancelled', output: 'cutting' });
		});

		it('stay on the last build until the output of the next is known', () => {
			studio.status = { kind: 'ok', bbox: null, timings: timingsOf({ ok: true }, 0, null), output: 'first' };
			studio.buildStartedAt = 1;
			expect(statusDrawer.build).toMatchObject({ title: 'Last build', output: 'first' });
			studio.liveOutput = '';
			expect(statusDrawer.build).toMatchObject({ title: 'Building', output: '' });
		});
	});
});
