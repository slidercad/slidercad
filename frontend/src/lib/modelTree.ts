import { normalizeTags, tagSlug } from './tags';
import type { Library, ModelInfo, PresetSummary } from './types';

export interface TreeFolderNode {
	kind: 'folder';
	key: string;
	/** A library header, a real directory below it, or a tag group in Tag browse mode. */
	nodeType: 'library' | 'directory' | 'tag';
	label: string;
	subtitle?: string;
	path?: string;
	libraryId: string;
	error?: string;
	isUntagged?: boolean;
	children: TreeNode[];
	modelCount: number;
}

export interface TreePresetNode {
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

export type TreeNode = TreeFolderNode | TreeModelNode | TreePresetNode;

/** A spec holds values only, so it has nothing to render or export. */
export function isModelRenderable(model: ModelInfo | null | undefined): boolean {
	return Boolean(model && model.role !== 'spec');
}

export interface TreeFilter {
	query?: string;
}

interface ParsedSearch {
	tokens: string[];
	tagQueries: string[];
	hasPresetToken: boolean;
}

function parseSearch(query: string | undefined): ParsedSearch {
	const tokens = (query ?? '').trim().toLowerCase().split(/\s+/).filter(Boolean);
	const tagQueries: string[] = [];
	let hasPresetToken = false;
	for (const tok of tokens) {
		if (tok.startsWith('tag:')) {
			const val = tok.slice(4);
			if (val) tagQueries.push(val);
		} else if (tok === 'is:preset') {
			hasPresetToken = true;
		}
	}
	return { tokens, tagQueries, hasPresetToken };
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
	return [preset.label, preset.key, preset.description ?? '', ...(preset.tags ?? [])].join(' ').toLowerCase();
}

function modelMatchesRoleToken(model: ModelInfo, tok: string): boolean | null {
	if (tok === 'is:component') return model.role === 'component';
	if (tok === 'is:spec') return model.role === 'spec';
	if (tok === 'is:model') return !model.role || model.role === 'model';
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

function matchingPresetsForModel(
	model: ModelInfo,
	tokens: string[],
	candidates: readonly PresetSummary[] = model.presets ?? [],
): { modelMatches: boolean; matchingPresets: PresetSummary[] } {
	if (tokens.length === 0) {
		return { modelMatches: true, matchingPresets: [] };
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
		matchingPresets,
	};
}

/** Groups first (with Untagged last among tag groups), then model rows, then component rows, then spec rows. */
function nodeRank(node: TreeNode): number {
	if (node.kind === 'folder') return 0;
	if (node.kind === 'preset') return 4;
	if (node.model.role === 'component') return 2;
	if (node.model.role === 'spec') return 3;
	return 1;
}

function nodeLabel(node: TreeNode): string {
	if (node.kind === 'folder') return node.label;
	if (node.kind === 'preset') return node.preset.label;
	return node.model.name;
}

function sortTreeChildren(nodes: TreeNode[]): void {
	nodes.sort((a, b) => {
		const rankDiff = nodeRank(a) - nodeRank(b);
		if (rankDiff !== 0) return rankDiff;
		if (a.kind === 'folder' && b.kind === 'folder') {
			const untaggedA = Boolean(a.isUntagged);
			const untaggedB = Boolean(b.isUntagged);
			if (untaggedA !== untaggedB) return untaggedA ? 1 : -1;
		}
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
	libraryErrors: Record<string, string>,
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
		libraryId: lib.id,
		error: libraryErrors[lib.id] || undefined,
		children: [],
		modelCount: 0,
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
 * Explorer "Folder" projection: each library's directory tree as it is on disk.
 * No directory name is treated specially.
 */
export function buildModelTree(
	libraries: Library[],
	models: ModelInfo[],
	libraryErrors: Record<string, string>,
	filter: TreeFilter = {},
): TreeFolderNode[] {
	const { tokens } = parseSearch(filter.query);
	const isSearching = tokens.length > 0;
	const { libOrder, nameCounts } = buildLibraryScaffold(libraries, models, libraryErrors);
	const libNodes: TreeFolderNode[] = [];

	for (const lib of libOrder) {
		const matchedEntries: { model: ModelInfo; matchingPresets: PresetSummary[] }[] = [];
		for (const model of models) {
			if (model.library_id !== lib.id) continue;
			const { modelMatches, matchingPresets } = matchingPresetsForModel(model, tokens);
			if (modelMatches) {
				matchedEntries.push({ model, matchingPresets });
			}
		}

		if (isSearching && matchedEntries.length === 0) {
			continue;
		}

		const rootNode = createLibraryRoot(lib, nameCounts, libraryErrors);
		const groupNodes = new Map<string, TreeFolderNode>();

		for (const { model, matchingPresets } of matchedEntries) {
			const folders = model.folders ?? [];
			let parent = rootNode;

			for (let i = 0; i < folders.length; i += 1) {
				const segment = folders[i];
				const key = `folder:${model.library_id}:${folders.slice(0, i + 1).join('/')}`;
				const label = model.folder_labels?.[i] || segment;
				let node = groupNodes.get(key);
				if (!node) {
					node = {
						kind: 'folder',
						key,
						nodeType: 'directory',
						label,
						libraryId: lib.id,
						children: [],
						modelCount: 0,
					};
					groupNodes.set(key, node);
					parent.children.push(node);
				}
				parent = node;
			}

			const presetNodes = isSearching ? toPresetNodes(model, matchingPresets, `preset:${model.id}`) : undefined;
			parent.children.push({
				kind: 'model',
				key: model.id,
				model,
				subtitle: model.description,
				...(presetNodes ? { presets: presetNodes, presetsExpandedByDefault: true } : {}),
			});
		}

		sortTreeChildren(rootNode.children);
		collectUniqueModelIds(rootNode);
		libNodes.push(rootNode);
	}

	return libNodes;
}

/**
 * Explorer "Tag" projection: groups models and presets beneath each library by normalized tag slug.
 */
export function buildTagTree(
	libraries: Library[],
	models: ModelInfo[],
	libraryErrors: Record<string, string>,
	filter: TreeFilter = {},
): TreeFolderNode[] {
	const { tokens, tagQueries } = parseSearch(filter.query);
	const isSearching = tokens.length > 0;
	const { libOrder, nameCounts } = buildLibraryScaffold(libraries, models, libraryErrors);

	// Canonical slug -> first seen trimmed display label across all models and presets
	const canonicalLabels = new Map<string, string>();
	const recordLabels = (rawTags: readonly string[] | undefined) => {
		for (const label of normalizeTags(rawTags)) {
			const slug = tagSlug(label);
			if (slug && !canonicalLabels.has(slug)) {
				canonicalLabels.set(slug, label);
			}
		}
	};
	for (const model of models) {
		recordLabels(model.tags);
		for (const preset of model.presets ?? []) {
			recordLabels(preset.tags);
		}
	}

	const libNodes: TreeFolderNode[] = [];

	for (const lib of libOrder) {
		const libModels = models.filter((m) => m.library_id === lib.id);
		const rootNode = createLibraryRoot(lib, nameCounts, libraryErrors);
		const tagGroups = new Map<string, TreeFolderNode>();

		const getOrCreateTagGroup = (slug: string, label: string, isUntagged = false): TreeFolderNode => {
			const key = `tag:${lib.id}:${slug}`;
			let group = tagGroups.get(key);
			if (!group) {
				group = {
					kind: 'folder',
					key,
					nodeType: 'tag',
					label,
					libraryId: lib.id,
					...(isUntagged ? { isUntagged: true } : {}),
					children: [],
					modelCount: 0,
				};
				tagGroups.set(key, group);
				rootNode.children.push(group);
			}
			return group;
		};

		for (const model of libModels) {
			const modelTags = normalizeTags(model.tags);
			const modelTagSlugs = new Set(modelTags.map(tagSlug));
			const allPresets = model.presets ?? [];

			// Map slug -> presets whose own tags include this slug (or all presets when model has it)
			const presetSlugs = new Map<string, PresetSummary[]>();
			for (const preset of allPresets) {
				for (const pTag of normalizeTags(preset.tags)) {
					const slug = tagSlug(pTag);
					if (!slug) continue;
					let list = presetSlugs.get(slug);
					if (!list) {
						list = [];
						presetSlugs.set(slug, list);
					}
					list.push(preset);
				}
			}

			const allSlugs = new Set<string>([...modelTagSlugs, ...presetSlugs.keys()]);

			if (allSlugs.size === 0) {
				if (isSearching) {
					if (tagQueries.length > 0) continue;
					const { modelMatches, matchingPresets } = matchingPresetsForModel(model, tokens);
					if (!modelMatches) continue;
					const group = getOrCreateTagGroup('__untagged__', 'Untagged', true);
					const presetNodes = toPresetNodes(
						model,
						matchingPresets,
						`tag-preset:${lib.id}:__untagged__:${model.id}`,
					);
					group.children.push({
						kind: 'model',
						key: `tag-model:${lib.id}:__untagged__:${model.id}`,
						model,
						subtitle: model.description,
						...(presetNodes ? { presets: presetNodes, presetsExpandedByDefault: true } : {}),
					});
				} else {
					const group = getOrCreateTagGroup('__untagged__', 'Untagged', true);
					const presetNodes = toPresetNodes(
						model,
						allPresets,
						`tag-preset:${lib.id}:__untagged__:${model.id}`,
					);
					group.children.push({
						kind: 'model',
						key: `tag-model:${lib.id}:__untagged__:${model.id}`,
						model,
						subtitle: model.description,
						...(presetNodes ? { presets: presetNodes, presetsExpandedByDefault: false } : {}),
					});
				}
				continue;
			}

			for (const slug of allSlugs) {
				const tagLabel = canonicalLabels.get(slug) ?? slug;
				if (isSearching && tagQueries.length > 0) {
					const matchesAllTagQueries = tagQueries.every((q) => tagListMatchesQuery([tagLabel, slug], q));
					if (!matchesAllTagQueries) continue;
				}

				const declaredOnModel = modelTagSlugs.has(slug);
				const candidatePresets = declaredOnModel ? allPresets : (presetSlugs.get(slug) ?? []);

				if (isSearching) {
					const { modelMatches, matchingPresets } = matchingPresetsForModel(model, tokens, candidatePresets);
					if (!modelMatches) continue;

					const group = getOrCreateTagGroup(slug, tagLabel);
					const presetsToAttach = declaredOnModel ? matchingPresets : matchingPresets;
					const presetNodes = toPresetNodes(
						model,
						presetsToAttach,
						`tag-preset:${lib.id}:${slug}:${model.id}`,
					);
					group.children.push({
						kind: 'model',
						key: `tag-model:${lib.id}:${slug}:${model.id}`,
						model,
						subtitle: model.description,
						...(presetNodes ? { presets: presetNodes, presetsExpandedByDefault: true } : {}),
					});
				} else {
					const group = getOrCreateTagGroup(slug, tagLabel);
					const presetNodes = toPresetNodes(
						model,
						candidatePresets,
						`tag-preset:${lib.id}:${slug}:${model.id}`,
					);
					group.children.push({
						kind: 'model',
						key: `tag-model:${lib.id}:${slug}:${model.id}`,
						model,
						subtitle: model.description,
						...(presetNodes ? { presets: presetNodes, presetsExpandedByDefault: !declaredOnModel } : {}),
					});
				}
			}
		}

		if (isSearching && rootNode.children.length === 0) {
			continue;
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

/** Return the library and ancestor directory collapse keys for `model` in Folder projection order. */
export function ancestorFolderKeysForModel(model: Pick<ModelInfo, 'library_id' | 'folders'>): string[] {
	if (!model.library_id) return [];
	const keys = [`lib:${model.library_id}`];
	const folders = model.folders ?? [];
	for (let i = 0; i < folders.length; i += 1) {
		keys.push(`folder:${model.library_id}:${folders.slice(0, i + 1).join('/')}`);
	}
	return keys;
}

/** Return the ancestor folder/library/tag collapse keys for `modelId` in any projected tree. */
export function ancestorKeysForModel(nodes: TreeNode[], modelId: string): string[] {
	const walk = (list: TreeNode[], path: string[]): string[] | null => {
		for (const node of list) {
			if (node.kind === 'model' && node.model.id === modelId) {
				return path;
			}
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
