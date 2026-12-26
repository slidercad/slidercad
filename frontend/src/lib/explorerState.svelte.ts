import {
	ancestorKeysForModel,
	buildModelTree,
	collectFolderKeys,
	collectPresetModelNodes,
	filterModelsByQueryAndRole,
	modelRole,
	treeContainsModel,
	type ExplorerRole,
	type TreeNode,
} from './modelTree';
import { readStored, writeStored } from './storage';
import { computeExplorerTags, tagSlug, type ExplorerTagSummary, type TagSortMode } from './tags';
import type { Config, EmptyFolder, ModelInfo } from './types';

const COLLAPSED_TREE_STORAGE_KEY = 'slidercad-tree-collapsed';
const EXPLORER_TAG_SORT_STORAGE_KEY = 'slidercad-explorer-tag-sort';

function loadTagSort(): TagSortMode {
	return readStored(EXPLORER_TAG_SORT_STORAGE_KEY) === 'count' ? 'count' : 'alpha';
}

function loadCollapsedFolders(): Record<string, boolean> {
	let saved: unknown;
	try {
		saved = JSON.parse(readStored(COLLAPSED_TREE_STORAGE_KEY) ?? '{}');
	} catch {
		return {};
	}
	// Before v0.7 it was a list of the collapsed keys.
	if (Array.isArray(saved)) return Object.fromEntries(saved.map((key) => [key, true]));
	return Object.fromEntries(Object.entries(saved ?? {}).filter(([, collapsed]) => typeof collapsed === 'boolean'));
}

/** What there is to list. */
interface ExplorerSource {
	readonly config: Pick<Config, 'libraries'>;
	readonly models: ModelInfo[];
	readonly emptyFolders: EmptyFolder[];
	readonly libraryErrors: Record<string, string>;
}

/** The Explorer's tree of libraries and models: how it is searched and filtered, and what is open in it. */
export class ExplorerState {
	constructor(private readonly source: ExplorerSource) {}

	searchQuery = $state('');
	filterDrawerOpen = $state(false);
	selectedRoles = $state<ExplorerRole[]>([]);
	selectedTagSlugs = $state<string[]>([]);
	filterUntagged = $state(false);
	tagSort = $state<TagSortMode>(loadTagSort());
	private collapsedFolders = $state<Record<string, boolean>>(loadCollapsedFolders());
	/** Lists of presets the user opened or closed, against how they start. */
	private nodeCollapseOverrides = $state<Record<string, boolean>>({});
	/** The model or folder row to scroll to. A new one each time, also for the same one. */
	revealRequest = $state.raw<{ modelId: string } | { folderKey: string } | null>(null);

	availableRoles = $derived.by<ExplorerRole[]>(() => {
		const present = new Set<ExplorerRole>();
		for (const model of this.source.models) {
			present.add(modelRole(model));
		}
		return (['model', 'component', 'spec'] as const).filter((r) => present.has(r));
	});
	hasActiveRoleFilter = $derived(this.selectedRoles.length > 0);
	hasActiveTagFilter = $derived(this.selectedTagSlugs.length > 0 || this.filterUntagged);
	hasActiveFilterDrawer = $derived(this.hasActiveRoleFilter || this.hasActiveTagFilter);
	isFiltering = $derived(this.searchQuery.trim() !== '' || this.hasActiveFilterDrawer);
	private scopedModels = $derived.by<ModelInfo[]>(() =>
		filterModelsByQueryAndRole(this.source.models, this.searchQuery, this.selectedRoles),
	);
	tags = $derived.by<ExplorerTagSummary>(() =>
		computeExplorerTags(this.scopedModels, this.selectedTagSlugs, {
			sort: this.tagSort,
			allModels: this.source.models,
		}),
	);

	tree = $derived.by<TreeNode[]>(() => {
		const { config, models, emptyFolders, libraryErrors } = this.source;
		return buildModelTree(
			config.libraries,
			models,
			libraryErrors,
			{
				query: this.searchQuery,
				roles: this.selectedRoles,
				tags: this.selectedTagSlugs,
				untagged: this.filterUntagged,
			},
			emptyFolders,
		);
	});

	/** Whether any folder or list of presets is open. */
	hasExpandedTreeNodes = $derived(
		(!this.isFiltering && collectFolderKeys(this.tree).some((key) => !this.isFolderCollapsed(key)))
			|| collectPresetModelNodes(this.tree).some(
				(node) => !this.isNodeCollapsed(node.key, !node.presetsExpandedByDefault),
			),
	);
	canExpandFolders = $derived(!this.isFiltering && this.tree.length > 0 && !this.hasExpandedTreeNodes);

	toggleRoleFilter(role: ExplorerRole): void {
		if (this.selectedRoles.includes(role)) {
			this.selectedRoles = this.selectedRoles.filter((r) => r !== role);
		} else {
			this.selectedRoles = [...this.selectedRoles, role];
		}
	}

	toggleTagSort(): void {
		this.tagSort = this.tagSort === 'alpha' ? 'count' : 'alpha';
		writeStored(EXPLORER_TAG_SORT_STORAGE_KEY, this.tagSort);
	}

	toggleTagFilter(rawTag: string): void {
		const slug = tagSlug(rawTag);
		if (!slug) return;
		this.filterUntagged = false;
		if (this.selectedTagSlugs.includes(slug)) {
			this.selectedTagSlugs = this.selectedTagSlugs.filter((s) => s !== slug);
		} else {
			this.selectedTagSlugs = [...this.selectedTagSlugs, slug];
		}
	}

	toggleUntaggedFilter(): void {
		const next = !this.filterUntagged;
		this.filterUntagged = next;
		if (next) {
			this.selectedTagSlugs = [];
		}
	}

	clearFilterDrawer(): void {
		this.selectedRoles = [];
		this.selectedTagSlugs = [];
		this.filterUntagged = false;
	}

	clearFilters(): void {
		this.searchQuery = '';
		this.clearFilterDrawer();
	}

	isNodeCollapsed(key: string, defaultCollapsed = false): boolean {
		if (key in this.nodeCollapseOverrides) {
			return this.nodeCollapseOverrides[key];
		}
		return defaultCollapsed;
	}

	toggleNodeCollapsed(key: string, defaultCollapsed = false): void {
		const nextCollapsed = !this.isNodeCollapsed(key, defaultCollapsed);
		const next = { ...this.nodeCollapseOverrides };
		if (nextCollapsed === defaultCollapsed) {
			delete next[key];
		} else {
			next[key] = nextCollapsed;
		}
		this.nodeCollapseOverrides = next;
	}

	private saveCollapsedFolders(): void {
		writeStored(COLLAPSED_TREE_STORAGE_KEY, JSON.stringify(this.collapsedFolders));
	}

	isFolderCollapsed(key: string): boolean {
		if (this.isFiltering) {
			return false;
		}
		return Boolean(this.collapsedFolders[key]);
	}

	toggleFolder(key: string): void {
		const next = { ...this.collapsedFolders };
		if (this.isFolderCollapsed(key)) {
			delete next[key];
		} else {
			next[key] = true;
		}
		this.collapsedFolders = next;
		this.saveCollapsedFolders();
	}

	expandAllFolders(): void {
		const next = { ...this.collapsedFolders };
		for (const key of collectFolderKeys(this.tree)) {
			delete next[key];
		}
		this.collapsedFolders = next;
		this.saveCollapsedFolders();
	}

	collapseAll(): void {
		if (!this.isFiltering) {
			const nextFolders = { ...this.collapsedFolders };
			for (const key of collectFolderKeys(this.tree)) {
				nextFolders[key] = true;
			}
			this.collapsedFolders = nextFolders;
			this.saveCollapsedFolders();
		}

		const presetModels = collectPresetModelNodes(this.tree);
		if (presetModels.length > 0) {
			const nextNodes = { ...this.nodeCollapseOverrides };
			for (const node of presetModels) {
				const defaultCollapsed = !node.presetsExpandedByDefault;
				if (defaultCollapsed) {
					delete nextNodes[node.key];
				} else {
					nextNodes[node.key] = true;
				}
			}
			this.nodeCollapseOverrides = nextNodes;
		}
	}

	/** Opens the folders a model is in and scrolls to it, without the filters if they hide it. */
	reveal(modelId: string): void {
		if (this.isFiltering && !treeContainsModel(this.tree, modelId)) {
			this.clearFilters();
		}
		this.expandKeys(ancestorKeysForModel(this.tree, modelId));
		this.revealRequest = { modelId };
	}

	/** Opens a folder and those it is in, and scrolls to it. Filters would hide an empty one. */
	revealFolder(libraryId: string, relPath: string): void {
		this.clearFilters();
		const segments = relPath.split('/');
		const keys = segments.map((_, i) => `folder:${libraryId}:${segments.slice(0, i + 1).join('/')}`);
		this.expandKeys([`lib:${libraryId}`, ...keys]);
		this.revealRequest = { folderKey: keys[keys.length - 1] };
	}

	private expandKeys(keys: string[]): void {
		if (!keys.some((key) => this.collapsedFolders[key])) return;
		const next = { ...this.collapsedFolders };
		for (const key of keys) delete next[key];
		this.collapsedFolders = next;
		this.saveCollapsedFolders();
	}
}
