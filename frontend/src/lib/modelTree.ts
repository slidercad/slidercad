import { BASE_PRESET_KEY, isCustomBaseLabel } from './presetSelection';
import { joinPath } from './paths';
import { isModelUntagged, matchModelTagSlugs, normalizeTags, tagSlug } from './tags';
import type { EmptyFolder, FolderOtherFiles, HelperInfo, Library, ModelInfo, PresetSummary } from './types';

export interface TreeFolderNode {
	kind: 'folder';
	key: string;
	/** A library header or a real directory below it. */
	nodeType: 'library' | 'directory';
	label: string;
	subtitle?: string;
	path?: string;
	/** A directory's path inside its library, with forward slashes; '' for the library itself. */
	relPath: string;
	libraryId: string;
	error?: string;
	children: TreeNode[];
	modelCount: number;
	/** How many files it holds that the Explorer never lists. */
	otherFileCount: number;
}

interface TreePresetNode {
	kind: 'preset';
	key: string;
	model: ModelInfo;
	preset: PresetSummary;
}

export interface TreeModelNode {
	kind: 'model';
	key: string;
	model: ModelInfo;
	/** Dimmed second line of the row; what it says depends on the projection. */
	subtitle: string;
	presets?: TreePresetNode[];
	presetsExpandedByDefault?: boolean;
}

/** A Python file that is not a model, for others to import. */
export interface TreeHelperNode {
	kind: 'helper';
	key: string;
	helper: HelperInfo;
	subtitle: string;
}

export type TreeNode = TreeFolderNode | TreeModelNode | TreePresetNode | TreeHelperNode;

export type ExplorerRole = 'model' | 'component' | 'spec';

/** What a helper's row goes by: its file, as no other row has. */
export function helperKey(helper: Pick<HelperInfo, 'library_id' | 'rel_path'>): string {
	return `helper:${helper.library_id}:${helper.rel_path}`;
}

/** Normalize a model's declared role to one of the three Explorer role buckets. */
export function modelRole(model: Pick<ModelInfo, 'role'>): ExplorerRole {
	if (model.role === 'component') return 'component';
	if (model.role === 'spec') return 'spec';
	return 'model';
}

/** A spec holds values only, so it has nothing to render or export. */
export function isModelRenderable(model: ModelInfo | null | undefined): boolean {
	return Boolean(model && model.role !== 'spec');
}

export interface TreeFilter {
	query?: string;
	roles?: readonly ExplorerRole[];
	tags?: readonly string[];
	untagged?: boolean;
	/** Lists the helpers too, which otherwise only `is:helper` does. */
	showHelpers?: boolean;
}

const HELPER_TOKEN = 'is:helper';

interface ParsedSearch {
	tokens: string[];
}

function parseSearch(query: string | undefined): ParsedSearch {
	const tokens = (query ?? '').trim().toLowerCase().split(/\s+/).filter(Boolean);
	return { tokens };
}

function parentDirLabel(fullPath: string): string {
	const normalized = fullPath.replace(/[\\/]+$/, '');
	const parts = normalized.split(/[\\/]/).filter(Boolean);
	if (parts.length >= 2) {
		return parts[parts.length - 2];
	}
	return '';
}

function tagListMatchesQuery(tags: readonly string[], query: string): boolean {
	const qLower = query.toLowerCase();
	const qSlug = tagSlug(query);
	return tags.some((tag) => {
		const lower = tag.toLowerCase();
		const slug = tagSlug(tag);
		if (lower.startsWith(qLower)) return true;
		if (qSlug && (slug === qSlug || slug.startsWith(qSlug))) return true;
		return false;
	});
}

function modelOwnHaystack(model: ModelInfo): string {
	return [
		model.name,
		model.id,
		model.local_id,
		model.rel_path,
		model.parse_error ?? '',
		model.description,
		model.library_name,
		model.library_id,
		...(model.tags ?? []),
		...(model.folders ?? []),
		...(model.folder_labels ?? []),
	]
		.join(' ')
		.toLowerCase();
}

function presetHaystack(preset: PresetSummary): string {
	if (preset.key === BASE_PRESET_KEY) {
		return [isCustomBaseLabel(preset.label) ? preset.label : '', preset.description ?? '', ...(preset.tags ?? [])]
			.join(' ')
			.toLowerCase();
	}
	return [preset.label, preset.key, preset.description ?? '', ...(preset.tags ?? [])].join(' ').toLowerCase();
}

function modelMatchesRoleToken(model: ModelInfo, tok: string): boolean | null {
	if (tok === 'is:component') return model.role === 'component';
	if (tok === 'is:spec') return model.role === 'spec';
	if (tok === 'is:model') return !model.role || model.role === 'model';
	if (tok === HELPER_TOKEN) return false;
	return null;
}

function modelMatchesOwnToken(model: ModelInfo, haystack: string, tok: string): boolean {
	const roleMatch = modelMatchesRoleToken(model, tok);
	if (roleMatch !== null) return roleMatch;
	if (tok === 'is:preset') return false;
	if (tok.startsWith('tag:')) {
		const val = tok.slice(4);
		if (!val) return true;
		return tagListMatchesQuery(normalizeTags(model.tags), val);
	}
	return haystack.includes(tok);
}

function presetMatchesToken(model: ModelInfo, preset: PresetSummary, tok: string): boolean {
	const roleMatch = modelMatchesRoleToken(model, tok);
	if (roleMatch !== null) return false;
	if (tok === 'is:preset') return true;
	if (tok.startsWith('tag:')) {
		const val = tok.slice(4);
		if (!val) return true;
		const effectiveTags = normalizeTags([...(model.tags ?? []), ...(preset.tags ?? [])]);
		return tagListMatchesQuery(effectiveTags, val);
	}
	return presetHaystack(preset).includes(tok);
}

function helperMatchesToken(helper: HelperInfo, tok: string): boolean {
	if (tok === HELPER_TOKEN) return true;
	// A helper has no other role, no presets and no tags.
	if (tok.startsWith('is:')) return false;
	if (tok.startsWith('tag:')) return tok === 'tag:';
	return [
		helper.name,
		helper.rel_path,
		helper.description,
		helper.library_name,
		helper.library_id,
		...helper.folders,
		...helper.folder_labels,
	]
		.join(' ')
		.toLowerCase()
		.includes(tok);
}

function matchingPresetsForModel(
	model: ModelInfo,
	tokens: string[],
	candidates: readonly PresetSummary[] = model.presets ?? [],
): { modelMatches: boolean; modelMatchesDirectly: boolean; matchingPresets: PresetSummary[] } {
	if (tokens.length === 0) {
		return { modelMatches: true, modelMatchesDirectly: true, matchingPresets: [] };
	}

	const haystack = modelOwnHaystack(model);
	const presets = candidates;

	const modelMatchesDirectly = tokens.every((tok) => modelMatchesOwnToken(model, haystack, tok));

	const matchingPresets: PresetSummary[] = [];
	for (const preset of presets) {
		let allMatch = true;
		let hitPresetSpecific = false;
		for (const tok of tokens) {
			const ownHit = modelMatchesOwnToken(model, haystack, tok);
			const presetHit = presetMatchesToken(model, preset, tok);
			if (!ownHit && !presetHit) {
				allMatch = false;
				break;
			}
			if (presetHit) {
				hitPresetSpecific = true;
			}
		}
		if (allMatch && hitPresetSpecific) {
			matchingPresets.push(preset);
		}
	}

	return {
		modelMatches: modelMatchesDirectly || matchingPresets.length > 0,
		modelMatchesDirectly,
		matchingPresets,
	};
}

/** Groups first, then model rows, then component rows, then spec rows, then helper rows. */
function nodeRank(node: TreeNode): number {
	if (node.kind === 'folder') return 0;
	if (node.kind === 'preset') return 5;
	if (node.kind === 'helper') return 4;
	if (node.model.role === 'component') return 2;
	if (node.model.role === 'spec') return 3;
	return 1;
}

function nodeLabel(node: TreeNode): string {
	if (node.kind === 'folder') return node.label;
	if (node.kind === 'preset') return node.preset.label;
	if (node.kind === 'helper') return node.helper.name;
	return node.model.name;
}

function sortTreeChildren(nodes: TreeNode[]): void {
	nodes.sort((a, b) => {
		const rankDiff = nodeRank(a) - nodeRank(b);
		if (rankDiff !== 0) return rankDiff;
		const la = nodeLabel(a).toLowerCase();
		const lb = nodeLabel(b).toLowerCase();
		if (la !== lb) return la.localeCompare(lb);
		return a.key.localeCompare(b.key);
	});
	for (const node of nodes) {
		if (node.kind === 'folder') {
			sortTreeChildren(node.children);
		}
	}
}

function collectUniqueModelIds(node: TreeFolderNode): Set<string> {
	const ids = new Set<string>();
	for (const child of node.children) {
		if (child.kind === 'model') {
			ids.add(child.model.id);
		} else if (child.kind === 'folder') {
			for (const id of collectUniqueModelIds(child)) {
				ids.add(id);
			}
		}
	}
	node.modelCount = ids.size;
	return ids;
}

function buildLibraryScaffold(
	libraries: Library[],
	models: ModelInfo[],
): { libOrder: Library[]; nameCounts: Map<string, number> } {
	const nameCounts = new Map<string, number>();
	for (const lib of libraries) {
		const key = lib.name.trim().toLowerCase();
		nameCounts.set(key, (nameCounts.get(key) ?? 0) + 1);
	}

	const libOrder: Library[] = [...libraries];
	const knownIds = new Set(libraries.map((l) => l.id));
	for (const m of models) {
		if (!knownIds.has(m.library_id)) {
			knownIds.add(m.library_id);
			libOrder.push({
				id: m.library_id,
				name: m.library_name || m.library_id,
				path: '',
			});
		}
	}

	return { libOrder, nameCounts };
}

function createLibraryRoot(
	lib: Library,
	nameCounts: Map<string, number>,
	libraryErrors: Record<string, string>,
): TreeFolderNode {
	const dupName = (nameCounts.get(lib.name.trim().toLowerCase()) ?? 0) > 1;
	return {
		kind: 'folder',
		key: `lib:${lib.id}`,
		nodeType: 'library',
		label: lib.name || lib.id,
		subtitle: dupName && lib.path ? parentDirLabel(lib.path) : undefined,
		path: lib.path,
		relPath: '',
		libraryId: lib.id,
		error: libraryErrors[lib.id] || undefined,
		children: [],
		modelCount: 0,
		otherFileCount: 0,
	};
}

function toPresetNodes(
	model: ModelInfo,
	presets: readonly PresetSummary[],
	keyPrefix: string,
): TreePresetNode[] | undefined {
	if (presets.length === 0) return undefined;
	return presets.map((preset) => ({
		kind: 'preset',
		key: `${keyPrefix}:${preset.key}`,
		model,
		preset,
	}));
}

/**
 * Filter `models` by Explorer role (OR) and search query so tag faceting
 * reflects the current search and role scope.
 */
export function filterModelsByQueryAndRole(
	models: readonly ModelInfo[],
	query?: string,
	roles?: readonly ExplorerRole[],
): ModelInfo[] {
	const selectedRoles = new Set<ExplorerRole>(roles ?? []);
	const hasRoleFilter = selectedRoles.size > 0;
	const { tokens } = parseSearch(query);
	const isSearching = tokens.length > 0;

	if (!hasRoleFilter && !isSearching) {
		return [...models];
	}

	const out: ModelInfo[] = [];
	for (const model of models) {
		if (hasRoleFilter && !selectedRoles.has(modelRole(model))) continue;
		if (!isSearching) {
			out.push(model);
			continue;
		}
		const { modelMatches, modelMatchesDirectly, matchingPresets } = matchingPresetsForModel(model, tokens);
		if (!modelMatches) continue;
		out.push(modelMatchesDirectly ? model : { ...model, presets: matchingPresets });
	}
	return out;
}

/**
 * The node of the folder that `segments` leads to from a library's root, making whatever nodes on
 * the way `nodes` does not hold yet.
 */
function folderNode(
	root: TreeFolderNode,
	lib: Library,
	segments: readonly string[],
	labels: readonly string[] | undefined,
	nodes: Map<string, TreeFolderNode>,
): TreeFolderNode {
	let parent = root;
	for (let i = 0; i < segments.length; i += 1) {
		const relPath = segments.slice(0, i + 1).join('/');
		const key = `folder:${lib.id}:${relPath}`;
		let node = nodes.get(key);
		if (!node) {
			node = {
				kind: 'folder',
				key,
				nodeType: 'directory',
				label: labels?.[i] || segments[i],
				path: lib.path ? joinPath(lib.path, relPath) : undefined,
				relPath,
				libraryId: lib.id,
				children: [],
				modelCount: 0,
				otherFileCount: 0,
			};
			nodes.set(key, node);
			parent.children.push(node);
		}
		parent = node;
	}
	return parent;
}

/**
 * Whether an empty folder sits in a model's or helper's own folder, as `bin/images` does beside `bin/bin.py`.
 * That folder has no row of its own unless other files give it one, so neither has what is in it.
 */
function isInItemFolder(
	folder: EmptyFolder,
	items: readonly (ModelInfo | HelperInfo)[],
	nodes: Map<string, TreeFolderNode>,
): boolean {
	const segments = folder.path.split('/');
	return segments.slice(0, -1).some((name, i) => {
		const dir = segments.slice(0, i + 1).join('/');
		return (
			!nodes.has(`folder:${folder.library_id}:${dir}`)
			&& items.some((m) => m.library_id === folder.library_id && m.rel_path === `${dir}/${name}.py`)
		);
	});
}

/**
 * Explorer tree: each library's directory tree as it is on disk, optionally filtered
 * by search query, selected roles (OR), selected tag slugs (AND), or untagged status.
 * A filter asks for models, so it leaves out the empty folders, and one by role or tag the helpers.
 */
export function buildModelTree(
	libraries: Library[],
	models: ModelInfo[],
	libraryErrors: Record<string, string>,
	filter: TreeFilter = {},
	emptyFolders: readonly EmptyFolder[] = [],
	helpers: readonly HelperInfo[] = [],
	folderOtherFiles: readonly FolderOtherFiles[] = [],
): TreeFolderNode[] {
	const { tokens } = parseSearch(filter.query);
	const isSearching = tokens.length > 0;
	const selectedRoles = new Set<ExplorerRole>(filter.roles ?? []);
	const hasRoleFilter = selectedRoles.size > 0;
	const selectedSlugs = [...new Set((filter.tags ?? []).map(tagSlug).filter(Boolean))];
	const isUntagged = Boolean(filter.untagged) && selectedSlugs.length === 0;
	const hasFilter = isSearching || hasRoleFilter || selectedSlugs.length > 0 || isUntagged;

	const listsHelpers =
		(filter.showHelpers || tokens.includes(HELPER_TOKEN))
		&& !hasRoleFilter
		&& selectedSlugs.length === 0
		&& !isUntagged;
	const listedHelpers = listsHelpers
		? helpers.filter((helper) => tokens.every((tok) => helperMatchesToken(helper, tok)))
		: [];
	const items = [...models, ...helpers];

	const { libOrder, nameCounts } = buildLibraryScaffold(libraries, models);
	const libNodes: TreeFolderNode[] = [];

	for (const lib of libOrder) {
		const matchedEntries: {
			model: ModelInfo;
			matchingPresets: PresetSummary[];
			presetsExpandedByDefault: boolean;
		}[] = [];

		for (const model of models) {
			if (model.library_id !== lib.id) continue;
			if (hasRoleFilter && !selectedRoles.has(modelRole(model))) continue;

			if (isUntagged) {
				if (!isModelUntagged(model)) continue;
				if (!isSearching) {
					matchedEntries.push({
						model,
						matchingPresets: model.presets ?? [],
						presetsExpandedByDefault: false,
					});
				} else {
					const { modelMatches, matchingPresets } = matchingPresetsForModel(model, tokens);
					if (modelMatches) {
						matchedEntries.push({
							model,
							matchingPresets: matchingPresets.length > 0 ? matchingPresets : (model.presets ?? []),
							presetsExpandedByDefault: matchingPresets.length > 0,
						});
					}
				}
				continue;
			}

			if (selectedSlugs.length > 0) {
				const tagMatch = matchModelTagSlugs(model, selectedSlugs);
				if (!tagMatch.matches) continue;

				if (!isSearching) {
					matchedEntries.push({
						model,
						matchingPresets: tagMatch.matchingPresets,
						presetsExpandedByDefault: !tagMatch.modelMatchesDirectly,
					});
				} else {
					const textMatch = matchingPresetsForModel(model, tokens, tagMatch.matchingPresets);
					if (!tagMatch.modelMatchesDirectly) {
						if (!textMatch.modelMatchesDirectly && textMatch.matchingPresets.length === 0) continue;
						const attached =
							textMatch.matchingPresets.length > 0 ? textMatch.matchingPresets : tagMatch.matchingPresets;
						matchedEntries.push({
							model,
							matchingPresets: attached,
							presetsExpandedByDefault: true,
						});
					} else {
						if (!textMatch.modelMatches) continue;
						const attached =
							textMatch.matchingPresets.length > 0 ? textMatch.matchingPresets : tagMatch.matchingPresets;
						matchedEntries.push({
							model,
							matchingPresets: attached,
							presetsExpandedByDefault: textMatch.matchingPresets.length > 0,
						});
					}
				}
				continue;
			}

			if (!isSearching) {
				matchedEntries.push({
					model,
					matchingPresets: model.presets ?? [],
					presetsExpandedByDefault: false,
				});
			} else {
				const { modelMatches, matchingPresets } = matchingPresetsForModel(model, tokens);
				if (modelMatches) {
					matchedEntries.push({
						model,
						matchingPresets: matchingPresets.length > 0 ? matchingPresets : (model.presets ?? []),
						presetsExpandedByDefault: matchingPresets.length > 0,
					});
				}
			}
		}

		const libHelpers = listedHelpers.filter((helper) => helper.library_id === lib.id);
		if (hasFilter && matchedEntries.length === 0 && libHelpers.length === 0) {
			continue;
		}

		const rootNode = createLibraryRoot(lib, nameCounts, libraryErrors);
		const groupNodes = new Map<string, TreeFolderNode>();

		for (const { model, matchingPresets, presetsExpandedByDefault } of matchedEntries) {
			const parent = folderNode(rootNode, lib, model.folders ?? [], model.folder_labels, groupNodes);

			const presetNodes = toPresetNodes(model, matchingPresets, `preset:${model.id}`);
			parent.children.push({
				kind: 'model',
				key: model.id,
				model,
				subtitle: model.description,
				...(presetNodes ? { presets: presetNodes, presetsExpandedByDefault } : {}),
			});
		}

		for (const helper of libHelpers) {
			folderNode(rootNode, lib, helper.folders, helper.folder_labels, groupNodes).children.push({
				kind: 'helper',
				key: helperKey(helper),
				helper,
				subtitle: helper.description,
			});
		}

		if (!hasFilter) {
			for (const empty of emptyFolders) {
				if (empty.library_id !== lib.id || isInItemFolder(empty, items, groupNodes)) continue;
				folderNode(rootNode, lib, empty.path.split('/'), empty.labels, groupNodes);
			}
		}

		for (const { library_id, path, count } of folderOtherFiles) {
			if (library_id !== lib.id) continue;
			const folder = path ? groupNodes.get(`folder:${lib.id}:${path}`) : rootNode;
			if (folder) folder.otherFileCount = count;
		}

		sortTreeChildren(rootNode.children);
		collectUniqueModelIds(rootNode);
		libNodes.push(rootNode);
	}

	return libNodes;
}

export function collectFolderKeys(nodes: TreeNode[]): string[] {
	const keys: string[] = [];
	const walk = (list: TreeNode[]) => {
		for (const node of list) {
			if (node.kind === 'folder') {
				keys.push(node.key);
				walk(node.children);
			}
		}
	};
	walk(nodes);
	return keys;
}

/** Return every model node in `nodes` that has collapsible preset children. */
export function collectPresetModelNodes(nodes: TreeNode[]): TreeModelNode[] {
	const out: TreeModelNode[] = [];
	const walk = (list: TreeNode[]) => {
		for (const node of list) {
			if (node.kind === 'model' && node.presets && node.presets.length > 0) {
				out.push(node);
			} else if (node.kind === 'folder') {
				walk(node.children);
			}
		}
	};
	walk(nodes);
	return out;
}

/** Return the keys of the library and folders that the row with `key` is in. */
export function ancestorKeys(nodes: TreeNode[], key: string): string[] {
	const walk = (list: TreeNode[], path: string[]): string[] | null => {
		for (const node of list) {
			if (node.key === key) return path;
			if (node.kind === 'folder') {
				const found = walk(node.children, [...path, node.key]);
				if (found) return found;
			}
		}
		return null;
	};
	return walk(nodes, []) ?? [];
}

/** Return true if `modelId` appears anywhere in `nodes`. */
export function treeContainsModel(nodes: TreeNode[], modelId: string): boolean {
	for (const node of nodes) {
		if (node.kind === 'model') {
			if (node.model.id === modelId) return true;
		} else if (node.kind === 'folder' && treeContainsModel(node.children, modelId)) {
			return true;
		}
	}
	return false;
}

/** Map `model.id -> libraryDisplayName` for models outside `activeLibraryId`. */
export function externalComponentLibraries(
	activeLibraryId: string | null | undefined,
	libraries: Library[],
	models: ModelInfo[],
): Record<string, string> {
	if (!activeLibraryId) return {};
	const libNames = new Map<string, string>();
	for (const lib of libraries) {
		if (lib.id) {
			libNames.set(lib.id, lib.name || lib.id);
		}
	}
	const result: Record<string, string> = {};
	for (const model of models) {
		if (!model.library_id || model.library_id === activeLibraryId) continue;
		result[model.id] = libNames.get(model.library_id) || model.library_name || model.library_id;
	}
	return result;
}
