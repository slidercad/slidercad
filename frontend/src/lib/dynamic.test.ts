import { describe, expect, it } from 'vitest';
import {
	activePickerKey,
	AUTO_PRESET_KEY,
	autoPresetWarnings,
	buildSpecPresets,
	isAutoSpec,
	pickerPresets,
	dynamicErrorNotices,
	effectiveBounds,
	effectiveCallout,
	hasDynamicFields,
	isFieldShown,
	limitNotice,
	selectedPresetMismatch,
	unavailablePresets,
	widenToValue,
} from './dynamic';
import type { ComponentPresetBundle, ParamField } from './types';

function field(extra: Partial<ParamField>): ParamField {
	return { name: 'width', path: 'width', label: 'Width', type: 'float', description: '', ...extra };
}

describe('hasDynamicFields', () => {
	it('finds a dynamic field nested in a group', () => {
		const group = field({ type: 'group', children: [field({ path: 'g.width', dynamic: ['max'] })] });
		expect(hasDynamicFields([group])).toBe(true);
		expect(hasDynamicFields([field({ min: 1 })])).toBe(false);
	});

	it('does not look inside a linked spec, whose fields only the spec edits', () => {
		const spec = field({
			type: 'group',
			component_role: 'spec',
			children: [field({ path: 'screw.length', dynamic: ['max'] })],
		});
		expect(hasDynamicFields([spec])).toBe(false);
		expect(hasDynamicFields([{ ...spec, dynamic: ['compatible'] }])).toBe(true);
	});
});

describe('effectiveBounds', () => {
	it('keeps static bounds and takes dynamic ones from the state', () => {
		const f = field({ min: 1, dynamic: ['max'] });
		expect(effectiveBounds(f, { max: 9.1 })).toEqual({ min: 1, max: 9.1 });
		expect(effectiveBounds(f, undefined)).toEqual({ min: 1 });
	});

	it('rounds dynamic bounds inward for an int', () => {
		const f = field({ type: 'int', dynamic: ['min', 'max'] });
		expect(effectiveBounds(f, { min: 2.2, max: 9.8 })).toEqual({ min: 3, max: 9 });
		expect(effectiveBounds(field({ type: 'int', min: 2, max: 9 }), undefined)).toEqual({ min: 2, max: 9 });
	});
});

describe('widenToValue', () => {
	it('includes a value past a limit and leaves the rest alone', () => {
		expect(widenToValue({ min: 3, max: 9 }, 12)).toEqual({ min: 3, max: 12 });
		expect(widenToValue({ min: 3, max: 9 }, 1)).toEqual({ min: 1, max: 9 });
		expect(widenToValue({ min: 3, max: 9 }, 5)).toEqual({ min: 3, max: 9 });
		expect(widenToValue({ max: 9 }, null)).toEqual({ max: 9 });
	});
});

describe('isFieldShown', () => {
	it('uses the model answer for a dynamic when, shown until it says otherwise', () => {
		const f = field({ dynamic: ['when'] });
		expect(isFieldShown(f, { when: false }, {}, {})).toBe(false);
		expect(isFieldShown(f, { when: true }, {}, {})).toBe(true);
		expect(isFieldShown(f, undefined, {}, {})).toBe(true);
	});

	it('uses the static condition otherwise', () => {
		const f = field({ when: { shape: 'round' } });
		expect(isFieldShown(f, undefined, { shape: 'square' }, { shape: 'square' })).toBe(false);
		expect(isFieldShown(f, undefined, { shape: 'round' }, { shape: 'round' })).toBe(true);
	});
});

describe('effectiveCallout', () => {
	const fixed = { severity: 'warning', text: 'Check the bed' } as const;
	const answered = { severity: 'critical', text: 'Too hot' } as const;

	it('uses the fixed callout of a field without a dynamic one', () => {
		expect(effectiveCallout(field({ callout: fixed }), undefined)).toEqual(fixed);
		expect(effectiveCallout(field({ callout: fixed }), { callout: answered })).toEqual(fixed);
		expect(effectiveCallout(field({}), undefined)).toBeNull();
	});

	it('uses the model answer for a dynamic one, hidden until there is one', () => {
		const f = field({ dynamic: ['callout'] });
		expect(effectiveCallout(f, { callout: answered })).toEqual(answered);
		expect(effectiveCallout(f, {})).toBeNull();
		expect(effectiveCallout(f, undefined)).toBeNull();
	});

	it('shows nothing for blank text', () => {
		const blank = { severity: 'info', text: '  ' } as const;
		expect(effectiveCallout(field({ callout: blank }), undefined)).toBeNull();
		expect(effectiveCallout(field({ dynamic: ['callout'] }), { callout: blank })).toBeNull();
	});
});

describe('limitNotice', () => {
	it.each([
		['fixed', field({ unit: 'mm', min: 3, max: 9.1 })],
		['dynamic', field({ unit: 'mm', dynamic: ['min', 'max'] })],
	])('warns when a value is past a %s limit', (_, f) => {
		const bounds = { min: 3, max: 9.1 };
		expect(limitNotice(f, bounds, 12)).toBe('Above the set max of 9.1 mm');
		expect(limitNotice(f, bounds, 1)).toBe('Below the set min of 3 mm');
		for (const within of [3, 5, 9.1, null]) expect(limitNotice(f, bounds, within)).toBeNull();
	});

	it('leaves out the unit of a field without one', () => {
		expect(limitNotice(field({}), { max: 5 }, 8)).toBe('Above the set max of 5');
	});

	it('takes rounding noise at a limit as within it', () => {
		expect(limitNotice(field({}), { max: 0.3 }, 0.1 + 0.2)).toBeNull();
		expect(limitNotice(field({}), { min: 0.1 + 0.2 }, 0.3)).toBeNull();
		expect(limitNotice(field({}), { max: 1e6 }, 1e6 + 1e-4)).toBeNull();
		expect(limitNotice(field({}), { max: 0.3 }, 0.30001)).not.toBeNull();
	});
});

describe('dynamicErrorNotices', () => {
	it('names what failed', () => {
		expect(
			dynamicErrorNotices({
				errors: { max: 'ZeroDivisionError: division by zero', when: 'KeyError: x', compatible: 'bad' },
			}),
		).toEqual([
			'Could not work out the limit: ZeroDivisionError: division by zero',
			'Could not work out whether to show this: KeyError: x',
			'Could not check which presets fit: bad',
		]);
		expect(dynamicErrorNotices(undefined)).toEqual([]);
		expect(dynamicErrorNotices({ errors: { callout: 'KeyError: x' } })).toEqual([
			'Could not work out the callout: KeyError: x',
		]);
	});
});

describe('spec presets', () => {
	const state = { compatible: { m5: 'Head too wide', m6: '' } };

	it('lists the others as unavailable and never the selected one', () => {
		expect(unavailablePresets(state, 'm6')).toEqual({ m5: 'Head too wide' });
	});

	it('words the mismatch of the selected preset', () => {
		expect(selectedPresetMismatch(state, 'm5', 'M5')).toBe('M5 does not fit: Head too wide');
		expect(selectedPresetMismatch(state, 'm6', 'M6')).toBe('M6 does not fit these settings');
		expect(selectedPresetMismatch(state, 'm3', 'M3')).toBeNull();
	});

	it('builds the candidates from the usable presets of each spec with compatible', () => {
		const bundle = {
			id: 'lib/screw',
			name: 'Screw',
			library_id: 'lib',
			defaults: {},
			presets: [
				{
					key: 'm3',
					label: 'M3',
					description: '',
					source: 'library',
					params: { d: 3 },
					resolved_params: { d: 3, h: 1 },
				},
				{ key: 'm4', label: 'M4', description: '', source: 'library', params: { d: 4 } },
				{ key: 'bad', label: 'Bad', description: '', source: 'user', params: {}, error: 'missing' },
			],
		} satisfies ComponentPresetBundle;
		const spec = field({
			type: 'group',
			path: 'screw',
			component_id: 'lib/screw',
			component_role: 'spec',
			dynamic: ['compatible'],
		});
		const plain = field({ type: 'group', path: 'other', component_id: 'lib/screw', component_role: 'spec' });
		expect(buildSpecPresets([spec, plain], { 'lib/screw': bundle })).toEqual({
			screw: { m3: { d: 3, h: 1 }, m4: { d: 4 } },
		});
	});
});

describe('auto spec presets', () => {
	const presets = [
		{ key: 'm4', label: 'M4', description: '', source: 'library', params: { d: 4 } },
		{ key: 'm5', label: 'M5', description: '', source: 'library', params: { d: 5 } },
	];
	const auto = field({
		type: 'group',
		path: 'screw',
		component_id: 'lib/screw',
		component_name: 'Screw',
		component_role: 'spec',
		nullable: true,
		dynamic: ['preset'],
	});

	it('recognises an Auto spec and keys the picker by null', () => {
		expect(isAutoSpec(auto)).toBe(true);
		expect(activePickerKey(auto, null, 'base')).toBe(AUTO_PRESET_KEY);
		expect(activePickerKey(auto, { d: 5 }, 'm5')).toBe('m5');
		expect(activePickerKey(field({ type: 'group', nullable: true }), null, 'm5')).toBe('m5');
	});

	it('lists Auto first, labelled with what it stands for', () => {
		expect(pickerPresets(auto, { preset: 'm5' }, presets).map((p) => p.label)).toEqual(['Auto (M5)', 'M4', 'M5']);
		expect(pickerPresets(auto, undefined, presets)[0]!.label).toBe('Auto');
		expect(pickerPresets(field({}), undefined, presets)).toBe(presets);
	});

	it('asks for the spec presets of an Auto spec', () => {
		const bundle = { id: 'lib/screw', name: 'Screw', library_id: 'lib', defaults: {}, presets };
		expect(Object.keys(buildSpecPresets([auto], { 'lib/screw': bundle }).screw!)).toEqual(['m4', 'm5']);
	});

	it('warns about a missing preset or one that does not fit, only while Auto is selected', () => {
		expect(autoPresetWarnings(auto, { preset: 'm9' }, presets, AUTO_PRESET_KEY)).toEqual([
			'Auto could not pick a preset: "m9" is not a preset of Screw',
		]);
		expect(
			autoPresetWarnings(auto, { preset: 'm5', compatible: { m5: 'Too wide' } }, presets, AUTO_PRESET_KEY),
		).toEqual(['Auto (M5) does not fit: Too wide']);
		expect(autoPresetWarnings(auto, { preset: 'm5', compatible: { m5: 'Too wide' } }, presets, 'm4')).toEqual([]);
		expect(dynamicErrorNotices({ errors: { preset: 'returned 5, not a preset key' } })).toEqual([
			'Auto could not pick a preset: returned 5, not a preset key',
		]);
	});
});
