import { describe, expect, it } from 'vitest';
import type { SelectedElement } from './types';
import { formatSelectionChip, formatSelectionDetails, parsePickedComponentPath } from './viewportSelection';

describe('parsePickedComponentPath', () => {
	it('parses face and edge paths with 0-based indices', () => {
		expect(parsePickedComponentPath('/Bracket/Base/faces/faces_4', 'face', false)).toEqual({
			partId: '/Bracket/Base',
			part: 'Base',
			kind: 'face',
			index: 4,
		});
		expect(parsePickedComponentPath('/My Model/Part 1/edges/edges_12', 'edge', false)).toEqual({
			partId: '/My Model/Part 1',
			part: 'Part 1',
			kind: 'edge',
			index: 12,
		});
		expect(parsePickedComponentPath('/Box/Box/faces/faces_0')).toEqual({
			partId: '/Box/Box',
			part: 'Box',
			kind: 'face',
			index: 0,
		});
	});

	it('rejects vertices, solid-mode picks, and malformed paths', () => {
		expect(parsePickedComponentPath('/Box/Box/faces/faces_0', 'face', true)).toBeNull();
		expect(parsePickedComponentPath('/Box/Box/vertices/vertices_0', 'vertex', false)).toBeNull();
		expect(parsePickedComponentPath('/Box/Box/faces/faces_0', 'solid', false)).toBeNull();
		expect(parsePickedComponentPath('/Box/Box/faces/edges_0', 'face', false)).toBeNull();
		expect(parsePickedComponentPath('/Box/Box/faces/faces_0', 'edge', false)).toBeNull();
		expect(parsePickedComponentPath('/Box/Box')).toBeNull();
	});
});

describe('formatSelectionChip', () => {
	const planarFace: SelectedElement = {
		part: 'Bracket',
		part_id: '/Bracket/Bracket',
		kind: 'face',
		index: 4,
		geometry: 'plane',
		area: 480,
		center: [0, 12, 20],
		normal: [0, 0, 1],
	};

	const holeFace: SelectedElement = {
		part: 'Bracket',
		part_id: '/Bracket/Bracket',
		kind: 'face',
		index: 7,
		geometry: 'cylinder',
		curvature: 'concave',
		radius: 2.1,
		diameter: 4.2,
		arc_degrees: 360,
		area: 131.95,
	};

	const circleEdge: SelectedElement = {
		part: 'Bracket',
		part_id: '/Bracket/Bracket',
		kind: 'edge',
		index: 12,
		geometry: 'circle',
		radius: 2.1,
		diameter: 4.2,
		length: 13.19,
	};

	const lineEdge: SelectedElement = {
		part: 'Bracket',
		part_id: '/Bracket/Bracket',
		kind: 'edge',
		index: 3,
		geometry: 'line',
		length: 40,
	};

	it('formats concise labels with and without part names', () => {
		expect(formatSelectionChip(planarFace, false)).toBe('Planar face · 480 mm²');
		expect(formatSelectionChip(planarFace, true)).toBe('Bracket · Planar face · 480 mm²');
		expect(formatSelectionChip(holeFace, false)).toBe('Cylindrical face · Ø4.2 mm');
		const { radius: _radius, diameter: _diameter, ...rest } = holeFace;
		const sink = { ...rest, geometry: 'cone', min_diameter: 4, max_diameter: 8 };
		expect(formatSelectionChip(sink, false)).toBe('Conical face · Ø4–8 mm');
		expect(formatSelectionDetails(sink)).toContain('conical face, diameter 4 to 8 mm');
		expect(formatSelectionChip(circleEdge, false)).toBe('Circular edge · Ø4.2 mm');
		expect(formatSelectionChip(lineEdge, false)).toBe('Line edge · 40 mm');
	});

	it('marks reference parts explicitly even on single-part models', () => {
		expect(formatSelectionChip({ ...planarFace, part: 'Extrusion', reference: true }, false)).toBe(
			'Extrusion (ref) · Planar face · 480 mm²',
		);
	});
});

describe('formatSelectionDetails', () => {
	it('formats planar faces with center, normal, area, and bounds', () => {
		const text = formatSelectionDetails({
			part: 'Bracket',
			part_id: '/Bracket/Bracket',
			kind: 'face',
			index: 4,
			geometry: 'plane',
			area: 480,
			center: [0, 12, 20],
			normal: [0, 0, 1],
			bounds: { min: [-12, 0, 20], max: [12, 24, 20], size: [24, 24, 0] },
		});
		expect(text).toContain('face #4 on "Bracket" — planar face, area 480 mm²');
		expect(text).toContain('center (0, 12, 20) mm, normal (0, 0, 1)');
		expect(text).toContain('bounds X -12 to 12 (24 mm), Y 0 to 24 (24 mm), Z 20 to 20 (0 mm)');
	});

	it('formats concave cylindrical holes and open line edges', () => {
		const holeText = formatSelectionDetails({
			part: 'Plate',
			part_id: '/M/Plate',
			reference: true,
			kind: 'face',
			index: 2,
			geometry: 'cylinder',
			curvature: 'concave',
			radius: 2.1,
			diameter: 4.2,
			arc_degrees: 360,
			area: 131.9469,
			center: [10, 0, 5],
			axis: [0, 0, 1],
		});
		expect(holeText).toContain(
			'face #2 on "Plate" (reference) — concave cylindrical face, diameter 4.2 mm (radius 2.1 mm), arc 360°, area 131.95 mm²',
		);
		expect(holeText).toContain('center (10, 0, 5) mm, axis (0, 0, 1)');

		const edgeText = formatSelectionDetails({
			part: 'Plate',
			part_id: '/M/Plate',
			kind: 'edge',
			index: 5,
			geometry: 'line',
			length: 40,
			center: [0, 12, 20],
			direction: [1, 0, 0],
			start: [-20, 12, 20],
			end: [20, 12, 20],
		});
		expect(edgeText).toContain('edge #5 on "Plate" — line edge, length 40 mm');
		expect(edgeText).toContain('center (0, 12, 20) mm, direction (1, 0, 0)');
		expect(edgeText).toContain('start (-20, 12, 20) to end (20, 12, 20) mm');
	});
});
