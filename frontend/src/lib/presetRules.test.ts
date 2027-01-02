/** The cases in preset_rules.json, which pytest runs too against the preset engine in Python. */
import { describe, expect, it } from 'vitest';
import { componentPresetLinks } from './variables';
import cases from '../../../python/tests/testdata/preset_rules.json';
import { applyBindings, componentPresetValues, extractComponentPresetSelections } from './params';
import type { ComponentPresetBundle, ParamField, ParamsRecord, Preset } from './types';

/** The JSON holds only what the rules read, not the whole of a field or preset. */
const read = <T>(value: unknown): T => value as T;
type Components = Record<string, ComponentPresetBundle>;

describe('preset rules shared with Python', () => {
	it.each(cases.bind)('bind: $name', ({ fields, values, want }) => {
		expect(applyBindings(read<ParamsRecord>(values), read<ParamField[]>(fields))).toStrictEqual(want);
	});

	it.each(cases.picks)('picks: $name', ({ fields, components, preset, want }) => {
		const picks = extractComponentPresetSelections(
			read<Preset | null>(preset),
			read<ParamField[]>(fields),
			read<Components>(components),
		);
		expect(picks).toStrictEqual(want);
	});

	it.each(cases.group_links)('group links: $name', ({ field, key, components, want }) => {
		expect(componentPresetLinks(read<ParamField>(field), key, read<Components>(components))).toStrictEqual(want);
	});
	it.each(cases.group_values)('group values: $name', ({ field, key, components, want }) => {
		const group = read<ParamField>(field);
		const values = componentPresetValues(group, key, read<Components>(components));
		// As the app does: setting the values applies bind=.
		expect(applyBindings({ [group.name]: values }, [group])[group.name]).toStrictEqual(want);
	});
});
