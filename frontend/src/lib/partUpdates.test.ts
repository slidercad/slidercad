import { describe, expect, it } from 'vitest';
import { partSignatures, planPartUpdate, withShownReferences } from './partUpdates';
import type { RenderedPart, RenderedShapes } from './types';

const part = (name: string, more: Partial<RenderedPart> = {}): RenderedPart => ({
	id: `/m/${name}`,
	name,
	mesh: 'k',
	loc: [
		[0, 0, 0],
		[0, 0, 0, 1],
	],
	color: '#fff',
	...more,
});
const model = (...parts: RenderedPart[]): RenderedShapes => ({ id: '/m', parts });
const plan = (before: RenderedShapes, after: RenderedShapes, references: string[] = []) =>
	planPartUpdate(partSignatures(before, []), partSignatures(after, references));

describe('planPartUpdate', () => {
	it('leaves parts that look the same, whatever the user hid', () => {
		expect(plan(model(part('a')), model(part('a', { state: [0, 0] })))).toEqual({ remove: [], add: [] });
	});

	it.each([
		['geometry', { mesh: 'k2' }],
		['placement', { loc: [[1, 0, 0]] }],
		['colour', { color: '#000' }],
		['opacity', { alpha: 0.5 }],
	])('replaces a part whose %s changed', (_, change) => {
		const update = plan(model(part('a'), part('b')), model(part('a'), part('b', change)));
		expect(update).toEqual({ remove: ['/m/b'], add: ['/m/b'] });
	});

	it('adds and removes parts, and replaces one that became reference geometry', () => {
		const update = plan(model(part('a'), part('b')), model(part('b'), part('c')), ['/m/b']);
		expect(update).toEqual({ remove: ['/m/a', '/m/b'], add: ['/m/b', '/m/c'] });
	});
});

describe('withShownReferences', () => {
	it('keeps the reference geometry on screen, but not the parts', () => {
		const shown = model(part('a'), part('rail'), part('screw'));
		const { shapes, referenceIds } = withShownReferences(model(part('a', { mesh: 'new' }), part('screw')), shown, [
			'/m/rail',
			'/m/screw',
		]);
		expect(shapes.parts!.map(({ id }) => id)).toEqual(['/m/a', '/m/screw', '/m/rail']);
		expect(referenceIds).toEqual(['/m/rail']); // the new parts have a screw of their own
	});

	it('takes nothing from an empty screen or from another model', () => {
		const next = model(part('a'));
		expect(withShownReferences(next, null, []).shapes).toBe(next);
		const other = { id: '/other', parts: [part('rail')] };
		expect(withShownReferences(next, other, ['/m/rail'])).toEqual({ shapes: next, referenceIds: [] });
	});
});
