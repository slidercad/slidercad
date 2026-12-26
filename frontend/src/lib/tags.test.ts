import { describe, expect, it } from 'vitest';
import {
	appendTags,
	collectKnownTags,
	computeExplorerTags,
	isModelUntagged,
	matchModelTagSlugs,
	normalizeTags,
	parseTagInput,
	suggestTags,
	tagSlug,
	tagsEqual,
} from './tags';
import type { ModelInfo } from './types';

function makeModel(overrides: Partial<ModelInfo> & { id: string; name: string }): ModelInfo {
	return {
		local_id: overrides.id,
		library_id: 'lib1',
		library_name: 'Lib One',
		folders: [],
		folder_labels: [],
		path: `/tmp/${overrides.id}.py`,
		rel_path: `${overrides.id}.py`,
		description: '',
		params_class: 'Params',
		entrypoint: `create_${overrides.id}`,
		dir: '/tmp',
		...overrides,
	};
}

describe('tagSlug', () => {
	it('normalizes whitespace, case, punctuation, and leading/trailing dashes', () => {
		expect(tagSlug('  Gridfinity  ')).toBe('gridfinity');
		expect(tagSlug('M3 Hardware / Bolt!')).toBe('m3-hardware-bolt');
		expect(tagSlug('---hello___world---')).toBe('hello-world');
		expect(tagSlug('   !!!   ')).toBe('');
		expect(tagSlug('')).toBe('');
	});
});

describe('normalizeTags', () => {
	it('drops empty-slug tags, deduplicates by slug keeping first display label, and sorts alphabetically', () => {
		expect(normalizeTags(undefined)).toEqual([]);
		expect(normalizeTags(['  Gridfinity ', 'gridfinity', 'GRIDFINITY!', '---', '2x2'])).toEqual([
			'2x2',
			'Gridfinity',
		]);
	});
});

describe('parseTagInput, appendTags & tagsEqual', () => {
	it('parses comma-separated tags cleanly', () => {
		expect(parseTagInput(' Gridfinity , , 2x2 , gridfinity , M3 Bolt ')).toEqual(['2x2', 'Gridfinity', 'M3 Bolt']);
	});

	it('appends new tags while deduplicating against current and locked tags', () => {
		expect(appendTags(['Gridfinity'], '2x2, gridfinity, M3 Bolt, locked-tag', ['Locked Tag'])).toEqual([
			'2x2',
			'Gridfinity',
			'M3 Bolt',
		]);
		expect(appendTags(['Gridfinity', 'Locked Tag'], '2x2', ['locked-tag'])).toEqual(['2x2', 'Gridfinity']);
	});

	it('compares normalized tag lists', () => {
		expect(tagsEqual([' Gridfinity ', '2x2'], ['Gridfinity', '2x2', 'gridfinity'])).toBe(true);
		expect(tagsEqual(['Gridfinity'], ['2x2'])).toBe(false);
	});
});

describe('collectKnownTags', () => {
	it('scans model and preset tags, keeps first seen label, and sorts by count desc then label asc', () => {
		const models: ModelInfo[] = [
			makeModel({
				id: 'lib1/bin',
				name: 'Bin',
				tags: ['Gridfinity', 'Storage'],
				presets: [
					{ key: '2x2', label: '2x2', source: 'library', tags: ['gridfinity', 'Compact'] },
					{ key: '4x4', label: '4x4', source: 'user', tags: ['Large'] },
				],
			}),
			makeModel({
				id: 'lib1/tray',
				name: 'Tray',
				tags: ['storage', 'Desk'],
			}),
		];

		expect(collectKnownTags(models)).toEqual([
			{ slug: 'gridfinity', label: 'Gridfinity', count: 2 },
			{ slug: 'storage', label: 'Storage', count: 2 },
			{ slug: 'compact', label: 'Compact', count: 1 },
			{ slug: 'desk', label: 'Desk', count: 1 },
			{ slug: 'large', label: 'Large', count: 1 },
		]);
	});
});

describe('suggestTags', () => {
	const known = [
		{ slug: 'gridfinity', label: 'Gridfinity', count: 5 },
		{ slug: 'storage', label: 'Storage', count: 3 },
		{ slug: 'm3-bolt', label: 'M3 Bolt', count: 2 },
		{ slug: 'magnet', label: 'Magnet', count: 1 },
	];

	it('returns empty when query is empty', () => {
		expect(suggestTags('', [], known)).toEqual([]);
		expect(suggestTags('   ', ['Gridfinity'], known)).toEqual([]);
	});

	it('matches query against label or slug and excludes existing slugs', () => {
		expect(suggestTags('gri', [], known).map((t) => t.label)).toEqual(['Gridfinity']);
		expect(suggestTags('m3-b', [], known).map((t) => t.label)).toEqual(['M3 Bolt']);
		expect(suggestTags('m', ['Gridfinity'], known).map((t) => t.label)).toEqual(['M3 Bolt', 'Magnet']);
		expect(suggestTags('gri', ['Gridfinity'], known)).toEqual([]);
	});

	it('respects limit', () => {
		expect(suggestTags('g', [], known, 1).map((t) => t.label)).toEqual(['Gridfinity']);
	});
});

describe('isModelUntagged, matchModelTagSlugs & computeExplorerTags', () => {
	const caddy = makeModel({
		id: 'lib1/caddy',
		name: 'Bottle Caddy',
		tags: ['Bottle', 'Storage'],
		presets: [
			{ key: 'base', label: 'Flat Base', source: 'base', tags: ['RC'] },
			{ key: 'grid', label: '3x2 Gridfinity', source: 'library', tags: ['RC', 'Gridfinity'] },
		],
	});
	const clip = makeModel({
		id: 'lib1/clip',
		name: 'C-Clip',
		tags: ['Hardware'],
		presets: [{ key: 'base', label: 'Spool Clip', source: 'base', tags: ['Prusa'] }],
	});
	const knob = makeModel({
		id: 'lib1/knob',
		name: 'Knob',
		presets: [{ key: 'base', label: 'Base', source: 'base' }],
	});

	it('detects untagged models only when neither model nor presets have tags', () => {
		expect(isModelUntagged(caddy)).toBe(false);
		expect(isModelUntagged(clip)).toBe(false);
		expect(isModelUntagged(knob)).toBe(true);
	});

	it('matches multi-tag AND across model tags and inherited preset tags', () => {
		expect(matchModelTagSlugs(caddy, ['bottle'])).toEqual({
			modelMatchesDirectly: true,
			matchingPresets: caddy.presets,
			matches: true,
		});
		expect(matchModelTagSlugs(caddy, ['bottle', 'gridfinity'])).toEqual({
			modelMatchesDirectly: false,
			matchingPresets: [caddy.presets![1]],
			matches: true,
		});
		expect(matchModelTagSlugs(caddy, ['rc', 'prusa']).matches).toBe(false);
	});

	it('computes alphabetical tags with faceted intersection counts and untaggedCount', () => {
		const initial = computeExplorerTags([caddy, clip, knob], []);
		expect(initial.untaggedCount).toBe(1);
		expect(initial.tags.map((t) => `${t.label}:${t.count}`)).toEqual([
			'Bottle:1',
			'Gridfinity:1',
			'Hardware:1',
			'Prusa:1',
			'RC:1',
			'Storage:1',
		]);

		const withRc = computeExplorerTags([caddy, clip, knob], ['RC']);
		expect(withRc.tags.find((t) => t.slug === 'rc')?.selected).toBe(true);
		expect(withRc.tags.find((t) => t.slug === 'gridfinity')?.count).toBe(1);
		expect(withRc.tags.find((t) => t.slug === 'hardware')?.count).toBe(0);
	});

	it('sorts by unfaceted count descending (stable while toggling) and preserves labels from allModels', () => {
		const extra = makeModel({
			id: 'lib1/bin',
			name: 'Bin',
			tags: ['Gridfinity', 'Storage'],
		});
		const byCount = computeExplorerTags([caddy, clip, extra], [], { sort: 'count' });
		expect(byCount.tags.map((t) => t.label)).toEqual([
			'Gridfinity',
			'Storage',
			'Bottle',
			'Hardware',
			'Prusa',
			'RC',
		]);

		// Selecting 'Bottle' narrows live counts, but sort order stays pinned to unfaceted counts
		const byCountSelected = computeExplorerTags([caddy, clip, extra], ['bottle'], { sort: 'count' });
		expect(byCountSelected.tags.map((t) => t.label)).toEqual([
			'Gridfinity',
			'Storage',
			'Bottle',
			'Hardware',
			'Prusa',
			'RC',
		]);

		// Selected tag absent from scoped models still keeps its display label from allModels
		const scoped = computeExplorerTags([clip], ['gridfinity'], {
			sort: 'alpha',
			allModels: [caddy, clip, extra],
		});
		const gridTag = scoped.tags.find((t) => t.slug === 'gridfinity');
		expect(gridTag).toEqual({ slug: 'gridfinity', label: 'Gridfinity', count: 0, selected: true });
	});
});
