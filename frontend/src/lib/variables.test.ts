import { describe, expect, it } from 'vitest';
import type { ParamField, ParamsRecord, Preset, VariableEntry } from './types';
import {
	applyVariableValuesToParams,
	collectBoundFieldPaths,
	extractPresetLinks,
	findLiveIntConflicts,
	formatVariableValue,
	isLinkableField,
	isVariableCompatibleWithField,
	MAX_VARIABLE_NAME_LENGTH,
	parseVariableLinkInput,
	removeLinksUnderPrefix,
	validateVariableName,
} from './variables';

const FIELDS: ParamField[] = [
	{ name: 'clearance', path: 'clearance', label: 'Clearance', type: 'float', default: 0.2, description: '' },
	{ name: 'count', path: 'count', label: 'Count', type: 'int', default: 4, description: '' },
	{ name: 'label', path: 'label', label: 'Label', type: 'str', default: 'hi', description: '' },
	{
		name: 'hidden_num',
		path: 'hidden_num',
		label: 'Hidden',
		type: 'float',
		hidden: true,
		default: 1,
		description: '',
	},
	{
		name: 'spec_group',
		path: 'spec_group',
		label: 'Spec',
		type: 'group',
		component_id: 'lib/spec',
		component_role: 'spec',
		children: [{ name: 'd', path: 'spec_group.d', label: 'D', type: 'float', default: 3, description: '' }],
		description: '',
	},
	{
		name: 'child',
		path: 'child',
		label: 'Child',
		type: 'group',
		nullable: true,
		bind: { gap: 'clearance' },
		children: [
			{ name: 'gap', path: 'child.gap', label: 'Gap', type: 'float', default: 0.2, description: '' },
			{ name: 'wall', path: 'child.wall', label: 'Wall', type: 'float', default: 2, description: '' },
		],
		description: '',
	},
];

function varEntry(name: string, value: number, unit?: string): VariableEntry {
	return { name, value, unit, used_by: [] };
}

describe('validateVariableName', () => {
	it('accepts valid identifiers and rejects empty, overlong, or invalid names', () => {
		expect(validateVariableName('magnet_clearance')).toBeNull();
		expect(validateVariableName('_v2')).toBeNull();
		expect(validateVariableName('  wall_t  ')).toBeNull();
		expect(validateVariableName('')).toMatch(/required/i);
		expect(validateVariableName('   ')).toMatch(/required/i);
		expect(validateVariableName('1abc')).toMatch(/letters, numbers/i);
		expect(validateVariableName('wall-thickness')).toMatch(/letters, numbers/i);
		expect(validateVariableName('a'.repeat(MAX_VARIABLE_NAME_LENGTH))).toBeNull();
		expect(validateVariableName('a'.repeat(MAX_VARIABLE_NAME_LENGTH + 1))).toMatch(/at most 64/i);
	});
});

describe('parseVariableLinkInput', () => {
	it('recognises plain values vs valid and invalid =var syntax', () => {
		expect(parseVariableLinkInput('10.5')).toEqual({ isLink: false });
		expect(parseVariableLinkInput('2 + 3')).toEqual({ isLink: false });
		expect(parseVariableLinkInput('=magnet_gap')).toEqual({ isLink: true, ok: true, name: 'magnet_gap' });
		expect(parseVariableLinkInput('  =  wall_t  ')).toEqual({ isLink: true, ok: true, name: 'wall_t' });
		expect(parseVariableLinkInput('=')).toEqual({
			isLink: true,
			ok: false,
			error: 'Enter a variable name after =',
		});
		expect(parseVariableLinkInput('=123bad')).toMatchObject({ isLink: true, ok: false });
	});
});

describe('isVariableCompatibleWithField', () => {
	it('allows floats on float fields, whole numbers on int fields, and rejects fractional on int fields', () => {
		expect(isVariableCompatibleWithField(varEntry('gap', 0.15), { type: 'float' })).toBeNull();
		expect(isVariableCompatibleWithField(varEntry('n', 4), { type: 'int' })).toBeNull();
		expect(isVariableCompatibleWithField(varEntry('n', 4.0), { type: 'int' })).toBeNull();
		expect(isVariableCompatibleWithField(varEntry('gap', 0.15), { type: 'int' })).toContain('not a whole number');
	});
});

describe('collectBoundFieldPaths & isLinkableField', () => {
	it('collects bind= targets and excludes bound, hidden, non-numeric, spec, and list fields', () => {
		const bound = collectBoundFieldPaths(FIELDS);
		expect([...bound]).toEqual(['child.gap']);

		expect(isLinkableField(FIELDS[0], { boundPaths: bound })).toBe(true);
		expect(isLinkableField(FIELDS[1], { boundPaths: bound })).toBe(true);
		expect(isLinkableField(FIELDS[2], { boundPaths: bound })).toBe(false);
		expect(isLinkableField(FIELDS[3], { boundPaths: bound })).toBe(false);
		expect(isLinkableField(FIELDS[0], { inSpec: true, boundPaths: bound })).toBe(false);
		expect(isLinkableField(FIELDS[0], { inList: true, boundPaths: bound })).toBe(false);
		expect(isLinkableField(FIELDS[5].children![0], { boundPaths: bound })).toBe(false);
		expect(isLinkableField(FIELDS[5].children![1], { boundPaths: bound })).toBe(true);
	});
});

describe('extractPresetLinks', () => {
	it('merges preset and user_layer links, clearing overridden params and disabled groups', () => {
		const preset: Preset = {
			key: 'std',
			label: 'Standard',
			description: '',
			source: 'library',
			params: {},
			links: { clearance: 'gap_a', 'child.wall': 'wall_a', count: 'cnt' },
			user_layer: {
				params: { clearance: 0.3 },
				links: { 'child.wall': 'wall_b' },
			},
			resolved_params: {
				clearance: 0.3,
				count: 4,
				child: { gap: 0.3, wall: 3 },
			},
		};
		expect(extractPresetLinks(preset, FIELDS)).toEqual({
			'child.wall': 'wall_b',
			count: 'cnt',
		});

		const disabledGroupPreset: Preset = {
			...preset,
			resolved_params: { clearance: 0.3, count: 4, child: null },
		};
		expect(extractPresetLinks(disabledGroupPreset, FIELDS)).toEqual({ count: 'cnt' });
	});
});

describe('applyVariableValuesToParams', () => {
	it('applies resolved values, runs bind=, and reports missing or incompatible variables', () => {
		const params: ParamsRecord = {
			clearance: 0.2,
			count: 4,
			child: { gap: 0.2, wall: 2 },
		};
		const vars = new Map([
			['gap_v', varEntry('gap_v', 0.35, 'mm')],
			['frac', varEntry('frac', 2.5)],
		]);
		const result = applyVariableValuesToParams(
			params,
			{ clearance: 'gap_v', count: 'frac', 'child.wall': 'missing_var' },
			vars,
			FIELDS,
		);
		expect(result.changed).toBe(true);
		expect(result.params).toEqual({
			clearance: 0.35,
			count: 4,
			child: { gap: 0.35, wall: 2 },
		});
		expect(result.errors).toEqual({
			count: 'Variable "frac" (2.5) is not a whole number',
			'child.wall': 'Unknown variable "missing_var"',
		});
	});
});

describe('findLiveIntConflicts & formatVariableValue & removeLinksUnderPrefix', () => {
	it('detects live integer conflicts on linked int fields', () => {
		expect(findLiveIntConflicts('n', 3, { count: 'n' }, FIELDS)).toBeNull();
		expect(findLiveIntConflicts('n', 3.5, { clearance: 'n' }, FIELDS)).toBeNull();
		expect(findLiveIntConflicts('n', 3.5, { count: 'n' }, FIELDS)).toContain('Count');
	});

	it('formats values with optional units', () => {
		expect(formatVariableValue({ value: 0.1, unit: 'mm' })).toBe('0.1 mm');
		expect(formatVariableValue({ value: 4 })).toBe('4');
		expect(formatVariableValue({ value: 2.5, unit: '  ' })).toBe('2.5');
	});

	it('removes only links under a group prefix', () => {
		expect(removeLinksUnderPrefix({ clearance: 'a', 'child.wall': 'b', child_extra: 'c' }, 'child')).toEqual({
			clearance: 'a',
			child_extra: 'c',
		});
	});
});
