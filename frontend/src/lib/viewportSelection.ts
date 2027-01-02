import type { SelectedElement, SelectedKind } from './types';

/** A face or edge picked in the 3D viewport, before B-Rep inspection enriches it. */
export interface PickedTarget {
	partId: string;
	part: string;
	kind: SelectedKind;
	index: number;
}

const PICKED_PATH_RE = /^(.+)\/(faces|edges)\/(faces|edges)_(\d+)$/;

/**
 * Parses a `three-cad-viewer` component path such as `/Bracket/Base/faces/faces_4` or
 * `/Bracket/Base/edges/edges_12` into a part ID, clean part name, topology kind, and 0-based index.
 * Returns `null` for solid-mode picks, vertices, or unrecognised paths.
 */
export function parsePickedComponentPath(path: string, topo?: string, fromSolid?: boolean): PickedTarget | null {
	if (fromSolid || topo === 'vertex' || topo === 'solid') return null;
	const match = PICKED_PATH_RE.exec(path);
	if (!match) return null;
	const [, partId, groupDir, itemPrefix, rawIndex] = match;
	if (groupDir !== itemPrefix) return null;
	const kind: SelectedKind = groupDir === 'faces' ? 'face' : 'edge';
	if (topo && topo !== kind) return null;
	const part = partId.split('/').pop() ?? '';
	if (!part) return null;
	const index = Number(rawIndex);
	if (!Number.isInteger(index) || index < 0) return null;
	return { partId, part, kind, index };
}

const FACE_CHIP_LABELS: Record<string, string> = {
	plane: 'Planar face',
	cylinder: 'Cylindrical face',
	cone: 'Conical face',
	sphere: 'Spherical face',
	torus: 'Toroidal face',
	bezier: 'Bezier face',
	bspline: 'B-spline face',
	revolution: 'Revolved face',
	extrusion: 'Extruded face',
	offset: 'Offset face',
};

const EDGE_CHIP_LABELS: Record<string, string> = {
	line: 'Line edge',
	circle: 'Circular edge',
	ellipse: 'Elliptical edge',
	hyperbola: 'Hyperbolic edge',
	parabola: 'Parabolic edge',
	bezier: 'Bezier edge',
	bspline: 'B-spline edge',
	offset: 'Offset edge',
};

function fmtNum(val: number, decimals = 2): string {
	const rounded = Number((Math.round(val * 10 ** decimals) / 10 ** decimals).toFixed(decimals));
	return Object.is(rounded, -0) ? '0' : String(rounded);
}

function fmtVec(vec: number[], decimals = 3): string {
	return `(${vec.map((v) => fmtNum(v, decimals)).join(', ')})`;
}

function chipGeometryLabel(el: SelectedElement): string {
	if (el.kind === 'face') {
		return FACE_CHIP_LABELS[el.geometry] ?? 'Face';
	}
	return EDGE_CHIP_LABELS[el.geometry] ?? 'Edge';
}

function detailGeometryLabel(el: SelectedElement): string {
	const base = chipGeometryLabel(el)
		.toLowerCase()
		.replace(/^b-spline/, 'B-spline');
	return el.curvature ? `${el.curvature} ${base}` : base;
}

/** Short one-line summary for the viewport selection pill and Ask dialog badge. */
export function formatSelectionChip(el: SelectedElement, showPartName: boolean): string {
	const parts: string[] = [];
	if (el.reference) {
		parts.push(`${el.part} (ref)`);
	} else if (showPartName) {
		parts.push(el.part);
	}
	parts.push(chipGeometryLabel(el));

	if (el.diameter !== undefined) {
		parts.push(`Ø${fmtNum(el.diameter)} mm`);
	} else if (el.min_diameter !== undefined && el.max_diameter !== undefined) {
		parts.push(`Ø${fmtNum(el.min_diameter)}–${fmtNum(el.max_diameter)} mm`);
	} else if (el.major_radius !== undefined && (el.minor_radius !== undefined || el.radius !== undefined)) {
		parts.push(`R${fmtNum(el.major_radius)}/${fmtNum(el.minor_radius ?? el.radius!)} mm`);
	} else if (el.radius !== undefined) {
		parts.push(`R${fmtNum(el.radius)} mm`);
	} else if (el.area !== undefined) {
		parts.push(`${fmtNum(el.area)} mm²`);
	} else if (el.length !== undefined) {
		parts.push(`${fmtNum(el.length)} mm`);
	}

	return parts.join(' · ');
}

/** Rich plain-text description of a selected face or edge, for tooltips and AI agent prompts. */
export function formatSelectionDetails(el: SelectedElement): string {
	const refTag = el.reference ? ' (reference)' : '';
	const metrics: string[] = [detailGeometryLabel(el)];

	if (el.major_radius !== undefined && (el.minor_radius !== undefined || el.radius !== undefined)) {
		metrics.push(
			`major radius ${fmtNum(el.major_radius)} mm, minor radius ${fmtNum(el.minor_radius ?? el.radius!)} mm`,
		);
	} else if (el.min_diameter !== undefined && el.max_diameter !== undefined) {
		metrics.push(`diameter ${fmtNum(el.min_diameter)} to ${fmtNum(el.max_diameter)} mm`);
	} else if (el.diameter !== undefined && el.radius !== undefined) {
		metrics.push(`diameter ${fmtNum(el.diameter)} mm (radius ${fmtNum(el.radius)} mm)`);
	} else if (el.diameter !== undefined) {
		metrics.push(`diameter ${fmtNum(el.diameter)} mm`);
	} else if (el.radius !== undefined) {
		metrics.push(`radius ${fmtNum(el.radius)} mm`);
	}

	if (
		el.arc_degrees !== undefined
		&& (el.arc_degrees < 359.5 || el.geometry === 'cylinder' || el.geometry === 'circle')
	) {
		metrics.push(`arc ${fmtNum(el.arc_degrees, 1)}°`);
	}
	if (el.area !== undefined) {
		metrics.push(`area ${fmtNum(el.area)} mm²`);
	}
	if (el.length !== undefined) {
		metrics.push(`length ${fmtNum(el.length)} mm`);
	}

	const segments: string[] = [`${el.kind} #${el.index} on "${el.part}"${refTag} — ${metrics.join(', ')}`];

	const pose: string[] = [];
	if (el.center?.length === 3) pose.push(`center ${fmtVec(el.center, 2)} mm`);
	if (el.normal?.length === 3) pose.push(`normal ${fmtVec(el.normal, 4)}`);
	if (el.axis?.length === 3) pose.push(`axis ${fmtVec(el.axis, 4)}`);
	if (el.direction?.length === 3) pose.push(`direction ${fmtVec(el.direction, 4)}`);
	if (pose.length > 0) segments.push(pose.join(', '));

	if (el.start?.length === 3 && el.end?.length === 3) {
		segments.push(`start ${fmtVec(el.start, 2)} to end ${fmtVec(el.end, 2)} mm`);
	}

	if (el.bounds && el.bounds.min.length === 3 && el.bounds.max.length === 3 && el.bounds.size.length === 3) {
		const axes = (['X', 'Y', 'Z'] as const)
			.map(
				(axis, i) =>
					`${axis} ${fmtNum(el.bounds!.min[i], 2)} to ${fmtNum(el.bounds!.max[i], 2)} (${fmtNum(el.bounds!.size[i], 2)} mm)`,
			)
			.join(', ');
		segments.push(`bounds ${axes}`);
	}

	return segments.join('; ');
}
