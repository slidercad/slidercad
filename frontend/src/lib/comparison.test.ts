import { describe, expect, it } from 'vitest';
import { compareBlocked, isSameShape, shapesToShow, valuesAtCommit, type CurrentValues } from './comparison';
import { makeDetail, makeGitChange, makeModel } from './testing/studio';
import type { ModelDetailResponse, ParamsRecord, Preset, RenderedPart, RenderedShapes } from './types';

const part = (name: string, mesh: string, parts: Partial<RenderedPart> = {}): RenderedPart => ({
	id: `/box/${name}`,
	name,
	mesh,
	shape: { vertices: [] },
	loc: [
		[0, 0, 0],
		[0, 0, 0, 1],
	],
	color: '#55a0e3',
	alpha: 1,
	...parts,
});
const shapes = (...parts: RenderedPart[]): RenderedShapes => ({ id: '/box', name: 'box', parts });
const ids = (view: RenderedShapes) => view.parts!.map(({ id }) => id);

describe('shapesToShow', () => {
	const now = shapes(part('lid', 'new'), part('bolt', 'ref'));
	// Before a rename the root had another name.
	const before: RenderedShapes = {
		id: '/case',
		parts: [part('lid', 'old', { id: '/case/lid', color: '#e08b4f' }), part('foot', 'foot', { id: '/case/foot' })],
	};
	const references = ['/box/bolt'];

	it('adds the old parts in one see-through colour to the current model as it is', () => {
		const view = shapesToShow(now, references, before, 'both');
		expect(ids(view.shapes)).toEqual([
			'/box/lid',
			'/box/bolt',
			'/box/lid (last commit)',
			'/box/foot (last commit)',
		]);
		expect(view.shapes.parts!.slice(0, 2)).toEqual(now.parts);
		const [lid, foot] = view.shapes.parts!.slice(2);
		expect(lid).toMatchObject({ name: 'lid (last commit)', mesh: 'old' });
		expect(lid.alpha).toBeLessThan(1);
		expect([foot.color, foot.alpha]).toEqual([lid.color, lid.alpha]);
		expect(now.parts!.map(({ color }) => color)).not.toContain(lid.color);
		expect(view.referenceIds).toEqual(references);
	});

	it('takes another colour when a part has nearly the usual one', () => {
		const colorBeside = (color: string) =>
			shapesToShow(shapes(part('lid', 'new', { color })), [], before, 'both').shapes.parts![1].color!;
		const usual = colorBeside('#55a0e3');
		expect(colorBeside(usual)).not.toBe(usual);
	});

	it('shows only the old parts, in their own colours and without reference geometry', () => {
		const view = shapesToShow(now, references, before, 'before');
		expect(ids(view.shapes)).toEqual(['/box/lid (last commit)', '/box/foot (last commit)']);
		expect(view.shapes.id).toBe('/box');
		expect(view.shapes.parts![0]).toMatchObject({ color: '#e08b4f', alpha: 1 });
		expect(view.referenceIds).toEqual([]);
	});

	it('shows only the current model when that is asked for, or there is no other', () => {
		expect(shapesToShow(now, references, before, 'now')).toEqual({ shapes: now, referenceIds: references });
		expect(shapesToShow(now, references, null, 'before').shapes).toBe(now);
	});

	it('gives every part a name of its own', () => {
		const clashing = shapes(part('lid', 'a'), part('lid (last commit)', 'b'));
		const names = shapesToShow(clashing, [], clashing, 'both').shapes.parts!.map(({ name }) => name);
		expect(new Set(names).size).toBe(4);
		expect(names[2]).toBe('lid (last commit 2)');
	});
});

describe('isSameShape', () => {
	const before = shapes(part('lid', 'a'), part('foot', 'b'));
	it('goes by the geometry, place and name of the parts, and not by their order, colour or reference geometry', () => {
		const now = shapes(part('foot', 'b', { color: '#000000' }), part('lid', 'a'), part('bolt', 'ref'));
		expect(isSameShape(now, ['/box/bolt'], before)).toBe(true);
		expect(isSameShape(now, [], before)).toBe(false);
	});
	it.each([
		['geometry', part('foot', 'c')],
		['place', part('foot', 'b', { loc: [[1, 0, 0]] })],
		['name', part('heel', 'b')],
	])('tells another %s', (_, foot) => {
		expect(isSameShape(shapes(part('lid', 'a'), foot), [], before)).toBe(false);
	});
});

describe('valuesAtCommit', () => {
	const preset = (key: string, params: ParamsRecord): Preset => ({
		key,
		label: key,
		description: '',
		source: 'library',
		params,
		resolved_params: params,
	});
	/** A model of the last commit that had a width of 10, and 20 in its preset. */
	const detail: ModelDetailResponse = {
		...makeDetail(makeModel('lib/box'), 10),
		presets: [preset('base', { width: 10 }), preset('wide', { width: 20 })],
	};
	const current = (presetKey: string, gives: ParamsRecord, params: ParamsRecord): CurrentValues => ({
		presetKey,
		isUserPreset: false,
		values: { params, componentPresets: {} },
		preset: { params: gives, componentPresets: {} },
		base: { params: { width: 15 }, componentPresets: {} },
	});

	it('keeps the values of that commit, so that a changed default or preset shows', () => {
		expect(valuesAtCommit(detail, current('base', { width: 15 }, { width: 15 }))).toEqual({ width: 10 });
		expect(valuesAtCommit(detail, current('wide', { width: 25 }, { width: 25 }))).toEqual({ width: 20 });
	});

	it('puts unsaved edits on top, without fields that the commit does not have', () => {
		const edited = current('wide', { width: 25, depth: 1 }, { width: 30, depth: 2 });
		expect(valuesAtCommit(detail, edited)).toEqual({ width: 30 });
	});

	it('takes the defaults for a preset the commit does not have', () => {
		expect(valuesAtCommit(detail, current('huge', { width: 90 }, { width: 90 }))).toEqual({ width: 10 });
	});

	it('takes the values of a preset that the user saved for themselves meanwhile', () => {
		const own = { ...current('mine', { width: 90 }, { width: 90 }), isUserPreset: true };
		expect(valuesAtCommit(detail, own)).toEqual({ width: 90 });
	});

	it('applies the bindings that the model had then', () => {
		const lid = {
			name: 'lid',
			path: 'lid',
			label: 'Lid',
			type: 'group',
			description: '',
			bind: { width: 'width' },
		};
		const bound = {
			...detail,
			fields: [...detail.fields, { ...lid, children: [] }],
			defaults: { width: 10, lid: { width: 10 } },
			presets: [],
		} as ModelDetailResponse;
		expect(valuesAtCommit(bound, current('base', { width: 15 }, { width: 30 }))).toEqual({
			width: 30,
			lid: { width: 30 },
		});
	});
});

describe('compareBlocked', () => {
	const box = makeModel('lib/box');
	const own = 'box/box.py';
	it.each([
		['a changed model', box, [makeGitChange(own)], ''],
		['a changed presets file', box, [makeGitChange('box/presets.json', 'untracked')], ''],
		['a renamed model', box, [{ ...makeGitChange(own, 'renamed'), orig_path: 'old.py' }], ''],
		['a model moved without git', box, [{ ...makeGitChange(own, 'untracked'), moved_from: 'old.py' }], ''],
		['a new model', box, [makeGitChange(own, 'untracked')], 'does not have this model yet'],
		['one from outside the library', box, [makeGitChange(own, 'renamed')], 'does not have this model yet'],
		['a conflict', box, [makeGitChange(own, 'conflicted')], 'Resolve the conflict'],
		['a spec', { ...box, role: 'spec' as const }, [makeGitChange(own)], 'no shape'],
		['a model that does not parse', { ...box, parse_error: 'SyntaxError' }, [makeGitChange(own)], 'does not load'],
	])('knows about %s', (_, model, changes, reason) => {
		const blocked = compareBlocked(model, changes);
		if (reason) expect(blocked).toContain(reason);
		else expect(blocked).toBe('');
	});
});
