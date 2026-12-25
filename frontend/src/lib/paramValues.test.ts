import { describe, expect, it } from 'vitest';
import { describeParamValue, fieldValue, listGroupValues, summarizeListItem } from './paramValues';
import type { ParamField } from './types';

function field(name: string, extra: Partial<ParamField> = {}): ParamField {
	return { name, path: name, label: name, type: 'float', description: '', ...extra };
}

describe('fieldValue', () => {
	it('falls back to the default, but not from null', () => {
		const width = field('width', { default: 4 });
		expect(fieldValue(width, { width: 2 })).toBe(2);
		expect(fieldValue(width, { width: null })).toBeNull();
		expect(fieldValue(width, {})).toBe(4);
	});
});

describe('describeParamValue', () => {
	it.each([
		[null, field('a'), 'Auto'],
		[2, field('a', { unit: 'mm' }), '2 mm'],
		[true, field('a', { type: 'bool' }), 'On'],
		['', field('a', { type: 'str' }), 'empty'],
		['M5', field('a', { type: 'enum' }), '"M5"'],
		[[1], field('a', { type: 'list' }), '1 item'],
		[[1, 2], field('a', { type: 'list' }), '2 items'],
		[{ x: 1 }, field('a', { type: 'str' }), '{"x":1}'],
	])('%j reads as %s', (value, of, text) => {
		expect(describeParamValue(value, of, 'Auto')).toBe(text);
	});
});

describe('listGroupValues', () => {
	it('names the groups a value is in, and leaves out what does not show', () => {
		const group = field('screw', {
			type: 'group',
			children: [
				field('d', { path: 'screw.d', default: 3, unit: 'mm' }),
				field('knurl', { path: 'screw.knurl', when: { d: 5 } }),
				field('head', {
					path: 'screw.head',
					type: 'group',
					children: [field('h', { path: 'screw.head.h', nullable: true })],
				}),
				field('nut', { path: 'screw.nut', type: 'group', nullable: true }),
			],
		});
		const context = { rootParams: {}, dynamicState: {}, unset: 'Auto', unsetGroup: 'Off' };
		expect(listGroupValues(group, { head: { h: null }, nut: null }, context)).toEqual([
			{ path: 'screw.d', label: 'd', value: '3 mm' },
			{ path: 'screw.head.h', label: 'head · h', value: 'Auto' },
			{ path: 'screw.nut', label: 'nut', value: 'Off' },
		]);
	});
});

describe('summarizeListItem', () => {
	const fields = [
		field('count', { type: 'int' }),
		field('width', { unit: 'mm' }),
		field('kind', { type: 'enum' }),
		field('gap', { default: 0 }),
	];

	it('prefers a name', () => {
		expect(summarizeListItem({ name: ' Lid ', width: 2 }, fields, {})).toBe('Lid');
	});

	it('puts choices first, then the numbers that say the most', () => {
		expect(summarizeListItem({ name: '', count: 2, width: 5, kind: 'slot' }, fields, {})).toBe('slot · 5 mm · 2');
		expect(summarizeListItem({}, fields, {})).toBe('');
	});
});
