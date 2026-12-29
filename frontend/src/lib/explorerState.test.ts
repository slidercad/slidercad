import { beforeEach, describe, expect, it } from 'vitest';
import { ExplorerState } from './explorerState.svelte';
import { collectFolderKeys, collectPresetModelNodes } from './modelTree';
import { makeHelper, makeModel } from './testing/studio';
import type { ModelInfo } from './types';

function explore(...models: ModelInfo[]): ExplorerState {
	const libraries = [{ id: 'lib', name: 'Lib', path: '/lib' }];
	return new ExplorerState({
		config: { libraries },
		models,
		emptyFolders: [],
		helpers: [makeHelper('lib', 'helpers/screws.py')],
		folderOtherFiles: [],
		libraryErrors: {},
	});
}

describe('ExplorerState', () => {
	beforeEach(() => localStorage.clear());

	it('counts tags and toggles multi-tag and untagged filters', () => {
		const explorer = explore(
			makeModel('lib/caddy', {
				tags: ['Gridfinity', 'Storage'],
				presets: [{ key: 'small', label: 'Small', source: 'user', tags: ['Compact'] }],
			}),
			makeModel('lib/knob'),
		);
		expect(explorer.tags.untaggedCount).toBe(1);
		expect(explorer.tags.tags.map((t) => `${t.label}:${t.count}`)).toEqual([
			'Compact:1',
			'Gridfinity:1',
			'Storage:1',
		]);

		explorer.toggleTagFilter('Gridfinity');
		expect(explorer.selectedTagSlugs).toEqual(['gridfinity']);
		expect(explorer.hasActiveTagFilter).toBe(true);
		expect(explorer.tree.length).toBe(1);

		explorer.toggleTagFilter('compact');
		expect(explorer.selectedTagSlugs).toEqual(['gridfinity', 'compact']);

		explorer.toggleUntaggedFilter();
		expect(explorer.filterUntagged).toBe(true);
		expect(explorer.selectedTagSlugs).toEqual([]);

		explorer.clearFilters();
		expect(explorer.hasActiveTagFilter).toBe(false);
		expect(explorer.isFiltering).toBe(false);
	});

	it('filters by role, facets tags by search/role, and persists tag sort mode', () => {
		const explorer = explore(
			makeModel('lib/box', {
				tags: ['Storage'],
				presets: [{ key: 'grid', label: 'Grid', source: 'library', tags: ['Gridfinity'] }],
			}),
			makeModel('lib/lug', { role: 'component', tags: ['Hardware'] }),
			makeModel('lib/screw', { role: 'spec', tags: ['Fastener'] }),
		);
		expect(explorer.availableRoles).toEqual(['model', 'component', 'spec']);

		explorer.toggleRoleFilter('component');
		expect(explorer.hasActiveRoleFilter).toBe(true);
		expect(explorer.hasActiveFilterDrawer).toBe(true);
		expect(explorer.tags.tags.map((t) => t.label)).toEqual(['Hardware']);

		explorer.clearFilterDrawer();
		expect(explorer.hasActiveRoleFilter).toBe(false);

		explorer.searchQuery = 'grid';
		expect(explorer.tags.tags.map((t) => t.label)).toEqual(['Gridfinity', 'Storage']);

		explorer.clearFilters();
		expect(explorer.tagSort).toBe('alpha');
		explorer.toggleTagSort();
		expect(explorer.tagSort).toBe('count');
		expect(explore().tagSort).toBe('count');
		explorer.toggleTagSort();
		expect(explorer.tagSort).toBe('alpha');
	});

	it('shows helpers when asked, remembers that, and does not take it for a filter', () => {
		const explorer = explore(makeModel('lib/bin'));
		expect(explorer.hasHelpers).toBe(true);
		expect(explorer.showHelpers).toBe(false);
		expect(collectFolderKeys(explorer.tree)).toEqual(['lib:lib']);

		explorer.toggleShowHelpers();
		expect(collectFolderKeys(explorer.tree)).toEqual(['lib:lib', 'folder:lib:helpers']);
		expect(explorer.isFiltering).toBe(false);
		expect(explorer.hasActiveFilterDrawer).toBe(false);
		expect(explore().showHelpers).toBe(true);

		explorer.collapseAll();
		explorer.revealHelper('lib', 'helpers/screws.py');
		expect(explorer.isFolderCollapsed('folder:lib:helpers')).toBe(false);
		expect(explorer.revealRequest).toEqual({ helperKey: 'helper:lib:helpers/screws.py' });

		explorer.toggleShowHelpers();
		expect(explore().showHelpers).toBe(false);
	});

	it('tracks per-node collapse overrides with defaultCollapsed', () => {
		const explorer = explore();
		expect(explorer.isNodeCollapsed('n1', true)).toBe(true);
		expect(explorer.isNodeCollapsed('n2', false)).toBe(false);

		explorer.toggleNodeCollapsed('n1', true);
		expect(explorer.isNodeCollapsed('n1', true)).toBe(false);

		explorer.toggleNodeCollapsed('n2', false);
		expect(explorer.isNodeCollapsed('n2', false)).toBe(true);
	});

	it('auto-expands folders while filtering and clears filters when revealing a hidden model', () => {
		const explorer = explore(makeModel('lib/bin', { tags: ['Gridfinity'] }), makeModel('lib/knob'));

		explorer.collapseAll();
		expect(explorer.isFolderCollapsed('lib:lib')).toBe(true);
		expect(explore().isFolderCollapsed('lib:lib')).toBe(true);

		explorer.toggleTagFilter('Gridfinity');
		expect(explorer.isFiltering).toBe(true);
		expect(explorer.isFolderCollapsed('lib:lib')).toBe(false);

		explorer.reveal('lib/knob');
		expect(explorer.revealRequest).toEqual({ modelId: 'lib/knob' });
		expect(explorer.hasActiveTagFilter).toBe(false);
		expect(explorer.isFolderCollapsed('lib:lib')).toBe(false);
	});

	it('reveals a folder: without the filters, with it and those it is in opened', () => {
		const explorer = explore(makeModel('lib/bin'));
		explorer.collapseAll();
		explorer.searchQuery = 'bin';

		explorer.revealFolder('lib', 'parts/clips');

		expect(explorer.revealRequest).toEqual({ folderKey: 'folder:lib:parts/clips' });
		expect(explorer.isFiltering).toBe(false);
		expect(explorer.isFolderCollapsed('lib:lib')).toBe(false);
	});

	it('collapses folders and presets together, without keeping a later search from opening them', () => {
		const explorer = explore(
			makeModel('lib/caddy', {
				presets: [
					{ key: 'base', label: 'Base', source: 'base' },
					{ key: '13pack', label: '13-Pack', source: 'library', tags: ['RC'] },
				],
			}),
		);
		expect(explorer.hasExpandedTreeNodes).toBe(true);
		expect(explorer.canExpandFolders).toBe(false);

		explorer.toggleNodeCollapsed('lib/caddy', true);
		expect(explorer.isNodeCollapsed('lib/caddy', true)).toBe(false);

		explorer.collapseAll();
		expect(explorer.isFolderCollapsed('lib:lib')).toBe(true);
		expect(explorer.isNodeCollapsed('lib/caddy', true)).toBe(true);
		expect(explorer.hasExpandedTreeNodes).toBe(false);
		expect(explorer.canExpandFolders).toBe(true);

		explorer.expandAllFolders();
		expect(explorer.isFolderCollapsed('lib:lib')).toBe(false);
		expect(explorer.isNodeCollapsed('lib/caddy', true)).toBe(true);
		expect(explorer.hasExpandedTreeNodes).toBe(true);
		expect(explorer.canExpandFolders).toBe(false);

		explorer.searchQuery = '13-Pack';
		const searchedNode = collectPresetModelNodes(explorer.tree)[0];
		expect(searchedNode.presetsExpandedByDefault).toBe(true);
		expect(explorer.isNodeCollapsed(searchedNode.key, !searchedNode.presetsExpandedByDefault)).toBe(false);
		expect(explorer.hasExpandedTreeNodes).toBe(true);
		expect(explorer.canExpandFolders).toBe(false);

		explorer.collapseAll();
		expect(explorer.isNodeCollapsed(searchedNode.key, !searchedNode.presetsExpandedByDefault)).toBe(true);
		expect(explorer.hasExpandedTreeNodes).toBe(false);
		expect(explorer.canExpandFolders).toBe(false);
	});
});
