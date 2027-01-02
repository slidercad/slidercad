import { describe, expect, it } from 'vitest';
import {
	applyBindings,
	collectComponentFields,
	componentPresetValues,
	deepClone,
	evaluateWhen,
	extractComponentPresetSelections,
	findUserComponentPresetWarnings,
	getParamByPath,
	mergeWithDefaults,
	significantComponentPresets,
	normalizeParamsWithFields,
	paramsEqual,
	prefixFieldPaths,
	presetValues,
	setParamByPath,
	splitFields,
	stepNumber,
	withComponentPick,
} from './params';
import type { ComponentPresetBundle, ParamField, ParamsRecord, Preset } from './types';

describe('params helpers', () => {
	it('mergeWithDefaults overlays nested objects, preserves nulls, and prunes removed keys', () => {
		const defaults: ParamsRecord = {
			width: 100,
			height: null,
			core: { shape: 'round', wall: 2.0 },
		};
		const overrides: ParamsRecord = {
			width: 120,
			height: null,
			removed_field: 999,
			core: { wall: 3.5, stale_nested: 'drop-me' },
		};

		const merged = mergeWithDefaults(defaults, overrides);
		expect(merged).toEqual({
			width: 120,
			height: null,
			core: { shape: 'round', wall: 3.5 },
		});
		expect('removed_field' in merged).toBe(false);
		expect('stale_nested' in (merged.core as ParamsRecord)).toBe(false);
	});

	it('mergeWithDefaults blocks __proto__, constructor, and prototype pollution', () => {
		const defaults: ParamsRecord = { width: 50, nested: { a: 1 } };
		const malicious = JSON.parse(
			'{"__proto__":{"polluted":true},"constructor":{"prototype":{"polluted2":true}},"prototype":{"polluted3":true},"nested":{"__proto__":{"nestedPolluted":true},"a":2}}',
		) as ParamsRecord;

		const merged = mergeWithDefaults(defaults, malicious);
		expect(merged).toEqual({ width: 50, nested: { a: 2 } });
		expect(({} as Record<string, unknown>).polluted).toBeUndefined();
		expect(({} as Record<string, unknown>).polluted2).toBeUndefined();
		expect(({} as Record<string, unknown>).polluted3).toBeUndefined();
		expect(({} as Record<string, unknown>).nestedPolluted).toBeUndefined();
	});

	it('setParamByPath and getParamByPath handle nested objects, arrays, and dangerous keys', () => {
		const initial: ParamsRecord = {
			core: { width: 40 },
			items: [{ x: 1 }, { x: 2 }],
		};

		const updated = setParamByPath(initial, 'items.1.x', 99);
		expect(getParamByPath(updated, 'items.1.x')).toBe(99);
		expect(getParamByPath(initial, 'items.1.x')).toBe(2); // immutable

		const withNewNested = setParamByPath(updated, 'extra.sub.0', 'hello');
		expect(getParamByPath(withNewNested, 'extra.sub.0')).toBe('hello');

		// Dangerous paths must be no-ops
		const blocked1 = setParamByPath(initial, '__proto__.polluted', true);
		const blocked2 = setParamByPath(initial, 'core.constructor.prototype.polluted', true);
		const blocked3 = setParamByPath(initial, 'prototype.polluted', true);
		expect(blocked1).toEqual(initial);
		expect(blocked2).toEqual(initial);
		expect(blocked3).toEqual(initial);
		expect(({} as Record<string, unknown>).polluted).toBeUndefined();
		expect(getParamByPath(initial, '__proto__')).toBeUndefined();
		expect(getParamByPath(initial, 'core.constructor')).toBeUndefined();
	});

	it('normalizeParamsWithFields fills missing keys in list-of-dataclass items and nested groups', () => {
		const fields: ParamField[] = [
			{
				name: 'core',
				path: 'core',
				label: 'Core',
				type: 'group',
				default: { wall: 2 },
				description: '',
				children: [
					{
						name: 'cutouts',
						path: 'core.cutouts',
						label: 'Cutouts',
						type: 'list',
						default: [],
						description: '',
						item: {
							name: 'item',
							path: '',
							label: 'Cutout',
							type: 'group',
							default: { x: 0, y: 0, diameter: 5 },
							description: '',
							children: [],
						},
					},
				],
			},
		];

		const normalized = normalizeParamsWithFields(
			{ core: { wall: 3, cutouts: [{ x: 10 }, { diameter: 8, obsolete: 1 }] } },
			fields,
		);
		expect(normalized).toEqual({
			core: {
				wall: 3,
				cutouts: [
					{ x: 10, y: 0, diameter: 5 },
					{ x: 0, y: 0, diameter: 8 },
				],
			},
		});
	});

	it('normalizeParamsWithFields leaves an item that is None alone where the list allows it', () => {
		const slots = (nullable: boolean): ParamField => ({
			name: 'slots',
			path: 'slots',
			label: 'Slots',
			type: 'list',
			default: [],
			description: '',
			item: {
				name: 'item',
				path: '',
				label: 'Slot',
				type: 'group',
				nullable,
				default: { width: 10 },
				description: '',
				children: [],
			},
		});
		const params = { slots: [null, {}] };
		expect(normalizeParamsWithFields(params, [slots(true)])).toEqual({ slots: [null, { width: 10 }] });
		expect(normalizeParamsWithFields(params, [slots(false)])).toEqual({ slots: [{ width: 10 }, { width: 10 }] });
	});

	it('evaluateWhen resolves dotted root paths, bare group keys, and array membership', () => {
		const root: ParamsRecord = { core: { shape: 'round' }, lid: { style: 'beaded', size: 20 } };
		const group = root.lid as ParamsRecord;

		expect(evaluateWhen(undefined, root, group)).toBe(true);
		expect(evaluateWhen({ 'core.shape': 'round', style: ['beaded', 'snap'] }, root, group)).toBe(true);
		expect(evaluateWhen({ 'core.shape': 'rect' }, root, group)).toBe(false);
		expect(evaluateWhen({ style: 'flat' }, root, group)).toBe(false);
		expect(evaluateWhen({ toString: 'nope' }, root, group)).toBe(false);
	});

	it('stepNumber avoids float drift, clamps bounds, and handles null start', () => {
		expect(stepNumber(0.1, 1, 0.2, false)).toBe(0.3);
		expect(stepNumber(9.8, 1, 0.5, false, 0, 10)).toBe(10);
		expect(stepNumber(0.2, -1, 0.5, false, 0, 10)).toBe(0);
		expect(stepNumber(null, 1, 1, true, 5, 20)).toBe(5);
		expect(stepNumber(null, 1, 2, true)).toBe(2);
		expect(stepNumber(null, -1, 2, true)).toBe(0);
		expect(stepNumber(3.4, 1, 1, true)).toBe(4);
	});

	it('paramsEqual, deepClone, prefixFieldPaths, and splitFields behave consistently', () => {
		expect(paramsEqual({ a: 1, b: null }, { a: 1, b: undefined })).toBe(true);
		expect(paramsEqual(Number.NaN, Number.NaN)).toBe(true);
		expect(paramsEqual({ a: 1 }, { a: 1, toString: 2 } as unknown as ParamsRecord)).toBe(false);

		const cloned = deepClone({ list: [{ v: 1 }] });
		cloned.list[0].v = 2;
		expect(cloned.list[0].v).toBe(2);

		const prefixed = prefixFieldPaths(
			{
				name: 'sub',
				path: 'sub',
				label: 'Sub',
				type: 'group',
				default: {},
				description: '',
				children: [{ name: 'w', path: 'sub.w', label: 'W', type: 'float', default: 1, description: '' }],
			},
			'items.0',
		);
		expect(prefixed.path).toBe('items.0.sub');
		expect(prefixed.children?.[0].path).toBe('items.0.sub.w');

		const { coreFields, nestedGroups } = splitFields([
			{ name: 'a', path: 'a', label: 'A', type: 'int', default: 1, description: '' },
			{ name: 'g', path: 'g', label: 'G', type: 'group', default: {}, description: '' },
		]);
		expect(coreFields.map((f) => f.name)).toEqual(['a']);
		expect(nestedGroups.map((f) => f.name)).toEqual(['g']);
	});

	it('splitFields keeps a spec among the core fields', () => {
		const { coreFields, nestedGroups } = splitFields([
			{ name: 's', path: 's', label: 'S', type: 'group', default: {}, description: '', component_role: 'spec' },
		]);
		expect(coreFields.map((f) => f.name)).toEqual(['s']);
		expect(nestedGroups).toEqual([]);
	});

	it('extracts component preset selections, normalizes them for save, and tests nullable groups', () => {
		const fields: ParamField[] = [
			{
				name: 'core',
				path: 'core',
				label: 'Core',
				type: 'group',
				default: { rim_diameter: 54 },
				description: '',
				children: [
					{
						name: 'rim_diameter',
						path: 'core.rim_diameter',
						label: 'Rim Diameter',
						type: 'float',
						default: 54,
						description: '',
					},
				],
			},
			{
				name: 'pull_tab',
				path: 'pull_tab',
				label: 'Pull Tab',
				type: 'group',
				nullable: true,
				component_id: 'lib/components/pull_tab',
				component_name: 'Pull Tab',
				default: { length: 6, width: 16, hanging_hole: false },
				group_defaults: { length: 6, width: 16, hanging_hole: false },
				description: '',
				children: [
					{
						name: 'length',
						path: 'pull_tab.length',
						label: 'Length',
						type: 'float',
						default: 6,
						description: '',
					},
					{
						name: 'width',
						path: 'pull_tab.width',
						label: 'Width',
						type: 'float',
						default: 16,
						description: '',
					},
					{
						name: 'hanging_hole',
						path: 'pull_tab.hanging_hole',
						label: 'Hanging Hole',
						type: 'bool',
						default: false,
						description: '',
					},
				],
			},
			{
				name: 'gridfinity',
				path: 'gridfinity',
				label: 'Gridfinity',
				type: 'group',
				nullable: true,
				component_id: 'lib/components/gridfinity_base',
				component_name: 'Gridfinity Base',
				default: null,
				group_defaults: { magnets: true, magnet_diameter: 6.1 },
				description: '',
				children: [
					{
						name: 'magnets',
						path: 'gridfinity.magnets',
						label: 'Magnets',
						type: 'bool',
						default: true,
						description: '',
					},
					{
						name: 'magnet_diameter',
						path: 'gridfinity.magnet_diameter',
						label: 'Magnet Diameter',
						type: 'float',
						default: 6.1,
						description: '',
					},
				],
			},
		];

		const defaults: ParamsRecord = {
			core: { rim_diameter: 54 },
			pull_tab: { length: 6, width: 16, hanging_hole: false },
			gridfinity: null,
		};

		const preset: Preset = {
			key: 'food_28oz',
			label: 'Food 28oz',
			description: '',
			source: 'library',
			component_presets: { pull_tab: 'heavy_duty', gridfinity: 'no_magnets' },
			params: { core: { rim_diameter: 101.5 }, pull_tab: { hanging_hole: true } },
		};

		expect(extractComponentPresetSelections(preset, fields, {})).toEqual({
			pull_tab: 'heavy_duty',
			gridfinity: 'no_magnets',
		});

		// Save normalization omits implicit default for enabled pull_tab, preserves explicit default for disabled-by-default gridfinity
		expect(
			significantComponentPresets(
				{ pull_tab: 'base', gridfinity: 'base' },
				{
					core: { rim_diameter: 54 },
					pull_tab: { length: 6, width: 16, hanging_hole: false },
					gridfinity: { magnets: true, magnet_diameter: 6.1 },
				},
				defaults,
				fields,
			),
		).toEqual({ gridfinity: 'base' });

		// Base model with component_preset set in Python defaults to that preset and omits it on save unless reverted to 'base'
		const fieldsWithBasePreset: ParamField[] = [
			fields[0],
			{ ...fields[1], component_preset: 'heavy_duty' },
			fields[2],
		];
		expect(extractComponentPresetSelections(null, fieldsWithBasePreset, {})).toEqual({
			pull_tab: 'heavy_duty',
			gridfinity: 'base',
		});
		expect(
			significantComponentPresets(
				{ pull_tab: 'heavy_duty' },
				{ pull_tab: { length: 8 } },
				defaults,
				fieldsWithBasePreset,
			),
		).toEqual({});
		expect(
			significantComponentPresets(
				{ pull_tab: 'base' },
				{ pull_tab: { length: 6 } },
				defaults,
				fieldsWithBasePreset,
			),
		).toEqual({ pull_tab: 'base' });

		// evaluateWhen supports checking top-level nullable groups from sibling groups (e.g. when={"gridfinity": null})
		expect(evaluateWhen({ gridfinity: null }, { gridfinity: null, structure: { wall: 3 } }, { wall: 3 })).toBe(
			true,
		);
		expect(
			evaluateWhen({ gridfinity: null }, { gridfinity: { magnets: true }, structure: { wall: 3 } }, { wall: 3 }),
		).toBe(false);
	});

	it('picking a component preset resets the picks inside it to what that preset uses', () => {
		const leaf = (path: string): ParamField => ({
			name: path.split('.').pop()!,
			path,
			label: path,
			type: 'float',
			default: 3,
			description: '',
		});
		const group = (path: string, componentId: string, children: ParamField[], preset?: string): ParamField => ({
			...leaf(path),
			type: 'group',
			component_id: componentId,
			component_preset: preset,
			children,
		});
		const preset = (key: string, picks?: Record<string, string>): Preset => ({
			key,
			label: key,
			description: '',
			source: 'library',
			params: {},
			component_presets: picks,
		});
		const latch = group('latch', 'latch', [group('latch.screw', 'screw', [leaf('latch.screw.d')], 'm3')]);
		const components = {
			latch: {
				id: 'latch',
				name: 'Latch',
				library_id: 'lib',
				defaults: {},
				fields: [group('screw', 'screw', [leaf('screw.d')], 'm3')],
				presets: [preset('plain'), preset('wide', { screw: 'm5' })],
			},
			screw: {
				id: 'screw',
				name: 'Screw',
				library_id: 'lib',
				defaults: {},
				fields: [leaf('d')],
				presets: [preset('m3')],
			},
		};

		const stale = { latch: 'base', 'latch.screw': 'm4' };
		expect(withComponentPick(stale, latch, 'plain', components)).toEqual({ latch: 'plain', 'latch.screw': 'm3' });
		expect(withComponentPick(stale, latch, 'wide', components)).toEqual({ latch: 'wide', 'latch.screw': 'm5' });

		const opened = (picks: Record<string, string>) =>
			extractComponentPresetSelections(preset('p', picks), [latch], components);
		expect(opened({ latch: 'wide' })).toEqual({ latch: 'wide', 'latch.screw': 'm5' });
		expect(opened({ 'latch.screw': 'm4', latch: 'wide' })).toEqual({ latch: 'wide', 'latch.screw': 'm4' });
	});

	it('skips hidden nested component links and keeps sibling spec selections independent', () => {
		const specChildren: ParamField[] = [
			{
				name: 'slot_width',
				path: 'slot_width',
				label: 'Slot Width',
				type: 'float',
				default: 6,
				description: '',
				hidden: true,
			},
			{
				name: 'profile_width',
				path: 'profile_width',
				label: 'Profile Width',
				type: 'float',
				default: 20,
				description: '',
				hidden: true,
			},
		];
		const fields: ParamField[] = [
			{
				name: 'rail_a',
				path: 'rail_a',
				label: 'Primary Rail',
				type: 'group',
				component_id: 'lib/specs/extrusion',
				component_name: 'Extrusion',
				component_role: 'spec',
				component_preset: 's15',
				default: { slot_width: 8.1, profile_width: 38.1 },
				group_defaults: { slot_width: 6, profile_width: 20 },
				description: '',
				children: specChildren.map((c) => ({ ...c, path: `rail_a.${c.name}` })),
			},
			{
				name: 'rail_b',
				path: 'rail_b',
				label: 'Secondary Rail',
				type: 'group',
				component_id: 'lib/specs/extrusion',
				component_name: 'Extrusion',
				component_role: 'spec',
				component_preset: 's10',
				default: { slot_width: 6.5, profile_width: 25.4 },
				group_defaults: { slot_width: 6, profile_width: 20 },
				description: '',
				children: specChildren.map((c) => ({ ...c, path: `rail_b.${c.name}` })),
			},
			{
				name: 'lug',
				path: 'lug',
				label: 'Lug',
				type: 'group',
				component_id: 'lib/components/lug',
				component_name: 'Lug',
				component_role: 'component',
				default: { clearance: 0.2, profile: { slot_width: 6, profile_width: 20 } },
				description: '',
				children: [
					{
						name: 'clearance',
						path: 'lug.clearance',
						label: 'Clearance',
						type: 'float',
						default: 0.2,
						description: '',
					},
					{
						name: 'profile',
						path: 'lug.profile',
						label: 'Profile',
						type: 'group',
						hidden: true,
						component_id: 'lib/specs/extrusion',
						component_name: 'Extrusion',
						component_role: 'spec',
						default: { slot_width: 6, profile_width: 20 },
						description: '',
					},
				],
			},
		];

		// Hidden nested lug.profile is excluded from active component links
		expect(collectComponentFields(fields).map((f) => f.path)).toEqual(['rail_a', 'rail_b', 'lug']);

		// Both sibling spec fields keep independent preset selections and resolve independently
		expect(extractComponentPresetSelections(null, fields, {})).toEqual({
			rail_a: 's15',
			rail_b: 's10',
			lug: 'base',
		});
	});

	it("lays the group's pinned_params over a component preset's resolved values", () => {
		const fields: ParamField[] = [
			{
				name: 'fastener',
				path: 'fastener',
				label: 'Fastener',
				type: 'group',
				component_id: 'lib/components/fastener',
				component_name: 'Fastener',
				default: { head_style: 'through', elongation: 0 },
				group_defaults: { head_style: 'counterbore', elongation: 0 },
				pinned_params: { head_style: 'through' },
				description: '',
				children: [
					{
						name: 'head_style',
						path: 'fastener.head_style',
						label: 'Head Style',
						type: 'str',
						default: 'counterbore',
						hidden: true,
						description: '',
					},
					{
						name: 'elongation',
						path: 'fastener.elongation',
						label: 'Elongation',
						type: 'float',
						default: 0,
						description: '',
					},
				],
			},
		];
		const components: Record<string, ComponentPresetBundle> = {
			'lib/components/fastener': {
				id: 'lib/components/fastener',
				name: 'Fastener',
				library_id: 'lib',
				defaults: { head_style: 'counterbore', elongation: 0 },
				fields: fields[0].children,
				presets: [
					{ key: 'base', label: 'Base', description: '', source: 'base', params: {} },
					{
						key: 'heavy',
						label: 'Heavy',
						description: '',
						source: 'library',
						params: { head_style: 'countersunk', elongation: 6 },
						resolved_params: { head_style: 'countersunk', elongation: 6 },
					},
				],
			},
		};

		expect(componentPresetValues(fields[0], 'heavy', components)).toEqual({ head_style: 'through', elongation: 6 });
		// A key the bundle lacks falls back to the component's defaults, still pinned.
		expect(componentPresetValues(fields[0], 'gone', components)).toEqual({ head_style: 'through', elongation: 0 });
	});
});

describe('applyBindings', () => {
	const group = (name: string, path: string, children: ParamField[], bind?: Record<string, string>): ParamField => ({
		name,
		path,
		label: name,
		type: 'group',
		description: '',
		children,
		...(bind ? { bind } : {}),
	});
	const value = (name: string, path: string): ParamField => ({
		name,
		path,
		label: name,
		type: 'float',
		description: '',
	});
	const fields: ParamField[] = [
		value('size', 'size'),
		group(
			'mid',
			'mid',
			[value('size', 'mid.size'), group('leaf', 'mid.leaf', [value('size', 'mid.leaf.size')], { size: 'size' })],
			{ size: 'size' },
		),
		group('off', 'off', [value('size', 'off.size')], { size: 'size' }),
	];

	it('sets bound fields from their sources, outer groups first, and skips a disabled group', () => {
		const params = { size: 9, mid: { size: 2, leaf: { size: 1 } }, off: null };
		expect(applyBindings(params, fields)).toEqual({ size: 9, mid: { size: 9, leaf: { size: 9 } }, off: null });
		expect(params.mid.size).toBe(2);
	});

	it('sets a bound field to null when its source is in a disabled group', () => {
		const optional: ParamField[] = [
			group('grid', 'grid', [value('pitch', 'grid.pitch')]),
			group('lid', 'lid', [value('pitch', 'lid.pitch')], { pitch: 'grid.pitch' }),
		];
		const bound = applyBindings({ grid: null, lid: { pitch: 7 } }, optional);
		expect(bound).toEqual({ grid: null, lid: { pitch: null } });
		// `when={"pitch": None}` holds, as it does for the model.
		expect(evaluateWhen({ pitch: null }, bound, bound.lid as ParamsRecord)).toBe(true);
	});

	it('copies a group source rather than sharing it', () => {
		const shared: ParamField[] = [
			group('profile', 'profile', [value('width', 'profile.width')]),
			group('lug', 'lug', [group('profile', 'lug.profile', [value('width', 'lug.profile.width')])], {
				profile: 'profile',
			}),
		];
		const bound = applyBindings({ profile: { width: 40 }, lug: { profile: { width: 15 } } }, shared);
		expect(bound.lug).toEqual({ profile: { width: 40 } });
		expect((bound.lug as ParamsRecord).profile).not.toBe(bound.profile);
	});
});

describe('a spec has no defaults', () => {
	const fields: ParamField[] = [
		{ name: 'diameter', path: 'diameter', label: 'Diameter', type: 'float', description: '' },
		{ name: 'thickness', path: 'thickness', label: 'Thickness', type: 'float', description: '' },
	];

	it("takes a preset's resolved values, with no defaults to start from", () => {
		const preset: Preset = {
			key: 'disc_6x2',
			label: '6 x 2',
			description: '',
			source: 'library',
			params: { diameter: 6, thickness: 2 },
			resolved_params: { diameter: 6, thickness: 2 },
		};
		const values = presetValues(preset, {});
		expect(values).toEqual({ diameter: 6, thickness: 2 });
		expect(values).not.toBe(preset.resolved_params);
	});

	it('keeps remembered values for declared fields although defaults has no key for them', () => {
		expect(mergeWithDefaults({}, { diameter: 8, stray: 1 }, fields)).toEqual({ diameter: 8 });
	});
});

describe('user-layer component presets and warnings', () => {
	const fields: ParamField[] = [
		{
			name: 'tab',
			path: 'tab',
			label: 'Pull Tab',
			type: 'group',
			component_id: 'lib/components/tab',
			component_role: 'component',
			component_preset: 'standard',
			default: {},
			description: '',
		},
		{
			name: 'magnet',
			path: 'magnet',
			label: 'Magnet',
			type: 'group',
			component_id: 'lib/specs/magnet',
			component_role: 'spec',
			default: {},
			description: '',
		},
		{
			name: 'hidden_link',
			path: 'hidden_link',
			label: 'Hidden Link',
			type: 'group',
			hidden: true,
			component_id: 'lib/specs/magnet',
			component_role: 'spec',
			default: {},
			description: '',
		},
	];

	const components: Record<string, ComponentPresetBundle> = {
		'lib/components/tab': {
			id: 'lib/components/tab',
			name: 'Tab',
			library_id: 'lib',
			defaults: {},
			presets: [
				{ key: 'base', label: 'Base', description: '', source: 'base', params: {} },
				{ key: 'standard', label: 'Standard', description: '', source: 'library', params: {} },
				{ key: 'custom_tab', label: 'Custom Tab', description: '', source: 'user', params: {} },
			],
		},
		'lib/specs/magnet': {
			id: 'lib/specs/magnet',
			name: 'Magnet',
			library_id: 'lib',
			defaults: {},
			presets: [
				{ key: 'm6x2', label: '6x2', description: '', source: 'library', params: {} },
				{ key: 'm6x3_local', label: '6x3 Local', description: '', source: 'user', params: {} },
			],
		},
	};

	it('layers user_layer.component_presets over preset.component_presets and field defaults', () => {
		const preset: Preset = {
			key: 'wide',
			label: 'Wide',
			description: '',
			source: 'library',
			component_presets: { tab: 'standard', magnet: 'm6x2' },
			user_layer: { component_presets: { tab: 'custom_tab', magnet: '   ' } },
			params: {},
		};
		expect(extractComponentPresetSelections(preset, fields, {})).toEqual({
			tab: 'custom_tab',
			magnet: 'm6x2',
		});

		const baseFallback: Preset = {
			key: 'other',
			label: 'Other',
			description: '',
			source: 'library',
			user_layer: { component_presets: { magnet: 'm6x3_local' } },
			params: {},
		};
		expect(extractComponentPresetSelections(baseFallback, fields, {})).toEqual({
			tab: 'standard',
			magnet: 'm6x3_local',
		});
	});

	it('reports warnings only for visible user-scoped component and spec presets', () => {
		expect(
			findUserComponentPresetWarnings(fields, components, {
				tab: 'custom_tab',
				magnet: 'm6x3_local',
				hidden_link: 'm6x3_local',
			}),
		).toEqual([
			'Pull Tab references a user-only component preset ("Custom Tab") that isn\'t part of the library.',
			'Magnet references a user-only spec preset ("6x3 Local") that isn\'t part of the library.',
		]);

		expect(
			findUserComponentPresetWarnings(fields, components, {
				tab: 'base',
				magnet: 'm6x2',
			}),
		).toEqual([]);

		expect(
			findUserComponentPresetWarnings(fields, components, {
				tab: 'missing',
			}),
		).toEqual([]);
	});
});
