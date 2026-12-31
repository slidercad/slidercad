import { describe, expect, it } from 'vitest';
import { searchParams } from './paramSearch';
import type { ParamField } from './types';

const field = (path: string, label: string, more: Partial<ParamField> = {}): ParamField => ({
	name: path.split('.').pop()!,
	path,
	label,
	type: 'float',
	description: '',
	...more,
});
const fields = [
	field('width', 'Width'),
	field('hook', 'Hook', {
		type: 'group',
		children: [
			field('hook.reach', 'Reach'),
			field('hook.tip_width', 'Tip'),
			field('hook.secret', 'Secret width', { hidden: true }),
		],
	}),
	field('holes', 'Holes', {
		type: 'list',
		item: field('holes', 'Hole', { type: 'group', children: [field('holes.bore', 'Bore')] }),
	}),
];
const found = (query: string) => {
	const paths = searchParams(fields, query);
	return paths && [...paths].sort();
};

describe('searchParams', () => {
	it('finds labels and names in any case, with the groups around them', () => {
		expect(found('WIDTH')).toEqual(['hook', 'hook.tip_width', 'width']);
	});

	it('takes every word, from the field or a group it is in', () => {
		expect(found('reach hook')).toEqual(['hook', 'hook.reach']);
		expect(found('hook')).toEqual(['hook', 'hook.reach', 'hook.tip_width']);
	});

	it('finds a list by what its items have', () => {
		expect(found('bore')).toEqual(['holes']);
	});

	it('tells no search from one that finds nothing', () => {
		expect(found('  ')).toBeNull();
		expect(found('secret')).toEqual([]);
	});
});
