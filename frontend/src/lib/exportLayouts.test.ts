import { describe, expect, it } from 'vitest';
import { layoutChoices, withoutLayoutSuffix } from './exportLayouts';

const layouts = [
	{ key: 'print_flat', label: '3D print', description: 'On the bed.', arrange: true },
	{ key: 'Mill__back', label: 'Mill, side 2', description: '', arrange: false },
];

describe('export layouts', () => {
	it('lists the assembled parts before the layouts', () => {
		expect(layoutChoices(layouts).map(({ key, label }) => [key, label])).toEqual([
			['', 'Assembled'],
			['print_flat', '3D print'],
			['Mill__back', 'Mill, side 2'],
		]);
	});

	it('takes from a file name what the worker adds for a layout', () => {
		expect(withoutLayoutSuffix('clamp_20_assembled', layouts)).toBe('clamp_20');
		expect(withoutLayoutSuffix('clamp_20_mill_back', layouts)).toBe('clamp_20');
		expect(withoutLayoutSuffix('clamp_20', layouts)).toBe('clamp_20');
		expect(withoutLayoutSuffix('clamp_assembled', [])).toBe('clamp_assembled');
	});
});
