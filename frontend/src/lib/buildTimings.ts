import type { DrawResult, RenderResponse } from './types';

/** Where the time of a build went, in milliseconds, and how much of it was reused. */
export interface BuildTimings {
	/** Before the worker could start, while it finished something else. */
	waited: number;
	parts: number;
	reference: number;
	layout: number;
	mesh: number;
	/** Worker overhead outside build and meshing (imports, GC, encoding). */
	other: number;
	/** From the worker to the page, reading what it sent included. */
	transfer: number;
	/** Decoding base64 mesh buffers into typed arrays in the page. */
	decode: number;
	view: number;
	componentsReused: number;
	componentsBuilt: number;
	meshesReused: number;
	meshesBuilt: number;
	/** Parts that stayed on screen as they were, and parts that were drawn. */
	partsKept: number;
	partsDrawn: number;
}

/** The timings of one answer, which took `roundTripMs` to come, `decodeMs` to decode and was drawn as `drawn` says. */
export function timingsOf(
	build: RenderResponse,
	roundTripMs: number,
	drawn: DrawResult | null,
	decodeMs = 0,
): BuildTimings {
	const { stages, reuse } = build;
	const waited = build.waited_ms ?? 0;
	const parts = stages?.parts_ms ?? 0;
	const reference = stages?.reference_ms ?? 0;
	const layout = stages?.layout_ms ?? 0;
	const mesh = build.tessellate_time_ms ?? 0;
	const workerStages = waited + parts + reference + layout + mesh;
	const other = Math.max(0, (build.worker_ms ?? workerStages) - workerStages);
	return {
		waited,
		parts,
		reference,
		layout,
		mesh,
		other,
		transfer: Math.max(0, roundTripMs - (build.worker_ms ?? roundTripMs)),
		decode: Math.max(0, decodeMs),
		view: drawn?.ms ?? 0,
		componentsReused: reuse?.components_reused ?? 0,
		componentsBuilt: reuse?.components_built ?? 0,
		meshesReused: reuse?.meshes_reused ?? 0,
		meshesBuilt: reuse?.meshes_built ?? 0,
		partsKept: drawn?.kept ?? 0,
		partsDrawn: drawn?.drawn ?? 0,
	};
}

/**
 * The timings of a build that came in two answers, its parts and then its reference geometry. The second
 * answer has every part in it again, so what was reused for it is what it did not share with the first.
 */
export function addTimings(first: BuildTimings, second: BuildTimings): BuildTimings {
	const sum = Object.fromEntries(
		Object.entries(first).map(([key, value]) => [key, value + second[key as keyof BuildTimings]]),
	) as unknown as BuildTimings;
	const repeated = first.meshesReused + first.meshesBuilt;
	const partsKept = Math.max(0, second.partsKept - first.partsDrawn);
	return {
		...sum,
		meshesReused: first.meshesReused + Math.max(0, second.meshesReused - repeated),
		partsKept,
		partsDrawn: second.partsKept + second.partsDrawn - partsKept,
	};
}

export function totalMs(timings: BuildTimings): number {
	const { waited, parts, reference, layout, mesh, other, transfer, decode, view } = timings;
	return waited + parts + reference + layout + mesh + other + transfer + decode + view;
}

export function formatMs(ms: number): string {
	return ms < 1000 ? `${Math.round(ms)} ms` : `${(ms / 1000).toFixed(2)} s`;
}

export interface TimingRow {
	label: string;
	value: string;
}

/** The stages as they are listed, without those that a build did not have. */
export function timingRows(timings: BuildTimings): TimingRow[] {
	const stages: [string, number, boolean][] = [
		['Waiting', timings.waited, timings.waited >= 1],
		['Parts', timings.parts, true],
		['Reference', timings.reference, timings.reference > 0],
		['Export layout', timings.layout, timings.layout > 0],
		['Meshing', timings.mesh, true],
		['Other', timings.other, timings.other >= 1],
		['Transfer', timings.transfer, true],
		['Decode', timings.decode, timings.decode >= 1],
		['3D view', timings.view, true],
	];
	return stages.filter(([, , there]) => there).map(([label, ms]) => ({ label, value: formatMs(ms) }));
}

/** What a build reused, such as `2 of 3`, for what there was any of. */
export function reuseRows(timings: BuildTimings): TimingRow[] {
	const counts: [string, number, number][] = [
		['Components reused', timings.componentsReused, timings.componentsBuilt],
		['Meshes reused', timings.meshesReused, timings.meshesBuilt],
		['Parts left on screen', timings.partsKept, timings.partsDrawn],
	];
	return counts
		.filter(([, reused, made]) => reused + made > 0)
		.map(([label, reused, made]) => ({ label, value: `${reused} of ${reused + made}` }));
}
