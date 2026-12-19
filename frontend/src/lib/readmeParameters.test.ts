import { describe, expect, it } from 'vitest';
import { readmeHeadingsByPath, readmeLinksByPath } from './readmeParameters';
import type { ParamField } from './types';

function field(path: string, label: string, more: Partial<ParamField> = {}): ParamField {
	return { name: path.split('.').pop()!, path, label, type: 'float', description: '', ...more };
}

const fields = [
	field('width', 'Overall Width'),
	field('label', 'Label Holder', {
		type: 'group',
		children: [field('label.width', 'Width'), field('label.depth', 'Shelf Depth')],
	}),
	field('cutout', 'Cutout', {
		type: 'group',
		children: [field('cutout.depth', 'Depth'), field('cutout.secret', 'Secret', { hidden: true })],
	}),
];

function match(...texts: string[]): Record<string, string> {
	return readmeHeadingsByPath(
		texts.map((text) => ({ text, id: `#${text}` })),
		fields,
	);
}

describe('readmeHeadingsByPath', () => {
	it('matches a label, name or path, whatever the case', () => {
		expect(match('label holder', 'Shelf Depth', 'cutout.depth')).toEqual({
			label: '#label holder',
			'label.depth': '#Shelf Depth',
			'cutout.depth': '#cutout.depth',
		});
	});

	it('prefers a path, and otherwise leaves out a name that several fields share', () => {
		expect(match('width')).toEqual({ width: '#width' });
		expect(match('depth')).toEqual({});
	});

	it('leaves out hidden fields and headings that name none', () => {
		expect(match('Secret', 'Two Colors')).toEqual({});
	});

	it('keeps the first of two headings for a field', () => {
		expect(match('Cutout', 'cutout')).toEqual({ cutout: '#Cutout' });
	});
});

describe('readmeLinksByPath', () => {
	const bin = [
		field('width', 'Width'),
		field('holder', 'Label Holder', {
			type: 'group',
			component_id: 'lib/holder',
			children: [
				field('holder.depth', 'Shelf Depth'),
				field('holder.magnet', 'Magnet', { type: 'group', component_id: 'lib/magnet', children: [] }),
			],
		}),
		field('clip', 'Clip', { type: 'group', component_id: 'lib/clip', children: [] }),
	];
	const heading = (text: string) => ({ text, id: `#${text}` });

	it("links a component's fields to its own README, by their path inside it", () => {
		const headings = new Map([
			['lib/bin', [heading('Width')]],
			['lib/holder', [heading('depth')]],
			['lib/magnet', []],
		]);
		expect(readmeLinksByPath('lib/bin', bin, headings)).toEqual({
			width: { modelId: 'lib/bin', headingId: '#Width' },
			holder: { modelId: 'lib/holder' },
			'holder.depth': { modelId: 'lib/holder', headingId: '#depth' },
			'holder.magnet': { modelId: 'lib/magnet' },
		});
	});

	it("prefers the open model's README", () => {
		const headings = new Map([
			['lib/bin', [heading('Label Holder'), heading('Shelf Depth')]],
			['lib/holder', [heading('Shelf Depth')]],
		]);
		expect(readmeLinksByPath('lib/bin', bin, headings)).toEqual({
			holder: { modelId: 'lib/bin', headingId: '#Label Holder' },
			'holder.depth': { modelId: 'lib/bin', headingId: '#Shelf Depth' },
		});
	});
});
