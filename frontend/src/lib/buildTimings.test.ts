import { describe, expect, it } from 'vitest';
import { addTimings, formatMs, reuseRows, timingRows, timingsOf, totalMs } from './buildTimings';
import type { RenderResponse } from './types';

const parts: RenderResponse = {
	ok: true,
	stages: { parts_ms: 40, reference_ms: 0, layout_ms: 0 },
	reuse: { components_reused: 1, components_built: 1, meshes_reused: 1, meshes_built: 1 },
	tessellate_time_ms: 20,
	waited_ms: 0,
	worker_ms: 65,
};
const reference: RenderResponse = {
	ok: true,
	stages: { parts_ms: 0, reference_ms: 1500, layout_ms: 0 },
	reuse: { components_reused: 0, components_built: 2, meshes_reused: 3, meshes_built: 1 },
	tessellate_time_ms: 100,
	waited_ms: 0,
	worker_ms: 1610,
};

describe('build timings', () => {
	it('tells the transfer from the work, and leaves out stages there were not', () => {
		const timings = timingsOf(parts, 75, { ms: 5, kept: 1, drawn: 1 });
		expect(timings.transfer).toBe(10);
		expect(totalMs(timings)).toBe(75);
		expect(timingRows(timings).map(({ label }) => label)).toEqual(['Parts', 'Meshing', 'Transfer', '3D view']);
		expect(reuseRows(timings)).toEqual([
			{ label: 'Components reused', value: '1 of 2' },
			{ label: 'Meshes reused', value: '1 of 2' },
			{ label: 'Parts left on screen', value: '1 of 2' },
		]);
	});

	it('adds up a build that came in two answers without counting its parts twice', () => {
		const first = timingsOf(parts, 75, { ms: 5, kept: 1, drawn: 1 });
		const both = addTimings(first, timingsOf(reference, 1620, { ms: 8, kept: 2, drawn: 2 }));
		expect(both).toMatchObject({ parts: 40, reference: 1500, mesh: 120, transfer: 20, view: 13 });
		expect(both).toMatchObject({ meshesReused: 2, meshesBuilt: 2, partsKept: 1, partsDrawn: 3 });
	});

	it('has nothing but the transfer for an answer that says no more', () => {
		expect(totalMs(timingsOf({ ok: true, cached: true, worker_ms: 2 }, 5, null))).toBe(3);
		expect(reuseRows(timingsOf({ ok: true }, 5, null))).toEqual([]);
	});

	it('writes seconds from one second on', () => {
		expect([formatMs(0.4), formatMs(384.6), formatMs(1450)]).toEqual(['0 ms', '385 ms', '1.45 s']);
	});
});
