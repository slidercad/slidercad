import type { ModelInfo, PresetSummary } from './types';

export interface KnownTag {
	slug: string;
	label: string;
	count: number;
}

export interface FilterTagOption {
	slug: string;
	label: string;
	count: number;
	selected: boolean;
}

export type TagSortMode = 'alpha' | 'count';

export interface ComputeExplorerTagsOptions {
	sort?: TagSortMode;
	allModels?: readonly ModelInfo[];
}

export interface ExplorerTagSummary {
	tags: FilterTagOption[];
	untaggedCount: number;
}

export interface ModelTagMatch {
	modelMatchesDirectly: boolean;
	matchingPresets: PresetSummary[];
	matches: boolean;
}

/** Normalize a raw tag label into a URL/filter-safe slug. */
export function tagSlug(raw: string): string {
	return raw
		.trim()
		.toLowerCase()
		.replace(/[^a-z0-9]+/g, '-')
		.replace(/^-+|-+$/g, '');
}

/**
 * Trim, deduplicate by normalized slug (keeping the first seen trimmed display label),
 * drop empty-slug tags, and sort alphabetically (case-insensitively).
 */
export function normalizeTags(raw: readonly string[] | undefined): string[] {
	if (!raw || raw.length === 0) return [];
	const seen = new Set<string>();
	const out: string[] = [];
	for (const item of raw) {
		const trimmed = item.trim();
		const slug = tagSlug(trimmed);
		if (!slug || seen.has(slug)) continue;
		seen.add(slug);
		out.push(trimmed);
	}
	out.sort((a, b) => {
		const cmp = a.localeCompare(b, undefined, { sensitivity: 'base' });
		if (cmp !== 0) return cmp;
		return a.localeCompare(b);
	});
	return out;
}

/** Parse a comma-separated tag input string into normalized display labels. */
export function parseTagInput(text: string): string[] {
	return normalizeTags(text.split(','));
}

/** Append comma-separated tags in `rawText` to `currentTags`, skipping duplicates in `lockedTags` or `currentTags`. */
export function appendTags(
	currentTags: readonly string[],
	rawText: string,
	lockedTags: readonly string[] = [],
): string[] {
	const lockedSlugs = new Set(normalizeTags(lockedTags).map(tagSlug));
	const base = normalizeTags(currentTags).filter((tag) => !lockedSlugs.has(tagSlug(tag)));
	const seen = new Set([...lockedSlugs, ...base.map(tagSlug)]);
	for (const candidate of parseTagInput(rawText)) {
		const slug = tagSlug(candidate);
		if (!slug || seen.has(slug)) continue;
		seen.add(slug);
		base.push(candidate);
	}
	return normalizeTags(base);
}

/** Compare two tag lists after normalization. */
export function tagsEqual(a: readonly string[], b: readonly string[]): boolean {
	const normA = normalizeTags(a);
	const normB = normalizeTags(b);
	return normA.length === normB.length && normA.every((tag, idx) => tag === normB[idx]);
}

/**
 * Scan every `model.tags` and `preset.tags` across `models`.
 * First seen display label per slug wins; sorted by count desc, then label asc.
 */
export function collectKnownTags(models: readonly ModelInfo[]): KnownTag[] {
	const bySlug = new Map<string, KnownTag>();

	const record = (rawList: readonly string[] | undefined) => {
		for (const label of normalizeTags(rawList)) {
			const slug = tagSlug(label);
			const existing = bySlug.get(slug);
			if (existing) {
				existing.count += 1;
			} else {
				bySlug.set(slug, { slug, label, count: 1 });
			}
		}
	};

	for (const model of models) {
		record(model.tags);
		for (const preset of model.presets ?? []) {
			record(preset.tags);
		}
	}

	return [...bySlug.values()].sort((a, b) => {
		if (b.count !== a.count) return b.count - a.count;
		const labelCmp = a.label.localeCompare(b.label, undefined, { sensitivity: 'base' });
		if (labelCmp !== 0) return labelCmp;
		return a.slug.localeCompare(b.slug);
	});
}

/**
 * Suggest known tags matching `queryText` when non-empty,
 * excluding slugs already present in `existingTags`.
 */
export function suggestTags(
	queryText: string,
	existingTags: readonly string[],
	knownTags: readonly KnownTag[],
	limit = 8,
): KnownTag[] {
	const query = queryText.trim().toLowerCase();
	if (!query) return [];

	const querySlug = tagSlug(queryText);
	const usedSlugs = new Set(normalizeTags(existingTags).map(tagSlug));

	const matches: KnownTag[] = [];
	for (const tag of knownTags) {
		if (usedSlugs.has(tag.slug)) continue;
		if (tag.label.toLowerCase().includes(query) || (querySlug !== '' && tag.slug.includes(querySlug))) {
			matches.push(tag);
			if (matches.length >= limit) break;
		}
	}
	return matches;
}

/** True when neither `model` nor any of its presets declare a tag. */
export function isModelUntagged(model: ModelInfo): boolean {
	if (normalizeTags(model.tags).length > 0) return false;
	return (model.presets ?? []).every((p) => normalizeTags(p.tags).length === 0);
}

/**
 * Evaluate whether `model` (and which of its presets) match all `selectedSlugs` (AND semantics).
 * A preset inherits `model.tags`.
 */
export function matchModelTagSlugs(model: ModelInfo, selectedSlugs: readonly string[]): ModelTagMatch {
	const presets = model.presets ?? [];
	if (selectedSlugs.length === 0) {
		return { modelMatchesDirectly: true, matchingPresets: presets, matches: true };
	}

	const modelSlugs = new Set(normalizeTags(model.tags).map(tagSlug));
	const modelMatchesDirectly = selectedSlugs.every((s) => modelSlugs.has(s));

	const matchingPresets = presets.filter((preset) => {
		const effectiveSlugs = new Set([...modelSlugs, ...normalizeTags(preset.tags).map(tagSlug)]);
		return selectedSlugs.every((s) => effectiveSlugs.has(s));
	});

	return {
		modelMatchesDirectly,
		matchingPresets,
		matches: modelMatchesDirectly || matchingPresets.length > 0,
	};
}

/**
 * Compute tags across `models` with faceted model counts given `selectedSlugs`.
 * Preserves canonical display labels from `options.allModels` for selected tags
 * that have 0 matches in `models`, and sorts either alphabetically (`alpha`) or
 * by unfaceted model count within `models` (`count`) so chip positions stay
 * stable as filters are toggled.
 */
export function computeExplorerTags(
	models: readonly ModelInfo[],
	selectedSlugs: readonly string[],
	options: ComputeExplorerTagsOptions = {},
): ExplorerTagSummary {
	const canonicalLabels = new Map<string, string>();
	const recordLabel = (rawList: readonly string[] | undefined) => {
		for (const label of normalizeTags(rawList)) {
			const slug = tagSlug(label);
			if (slug && !canonicalLabels.has(slug)) {
				canonicalLabels.set(slug, label);
			}
		}
	};

	for (const model of options.allModels ?? models) {
		recordLabel(model.tags);
		for (const preset of model.presets ?? []) {
			recordLabel(preset.tags);
		}
	}

	const presentSlugs = new Set<string>();
	const unfacetedCounts = new Map<string, number>();
	let untaggedCount = 0;

	for (const model of models) {
		recordLabel(model.tags);
		const modelTagSlugs = new Set<string>();
		for (const label of normalizeTags(model.tags)) {
			const slug = tagSlug(label);
			if (slug) modelTagSlugs.add(slug);
		}
		for (const preset of model.presets ?? []) {
			recordLabel(preset.tags);
			for (const label of normalizeTags(preset.tags)) {
				const slug = tagSlug(label);
				if (slug) modelTagSlugs.add(slug);
			}
		}
		for (const slug of modelTagSlugs) {
			presentSlugs.add(slug);
			unfacetedCounts.set(slug, (unfacetedCounts.get(slug) ?? 0) + 1);
		}
		if (isModelUntagged(model)) {
			untaggedCount += 1;
		}
	}

	const active = [...new Set(selectedSlugs.map(tagSlug).filter(Boolean))];
	const activeSet = new Set(active);
	const allSlugs = new Set<string>([...presentSlugs, ...active]);

	const tags: FilterTagOption[] = [];
	for (const slug of allSlugs) {
		const label = canonicalLabels.get(slug) ?? slug;
		const selected = activeSet.has(slug);
		const probe = selected ? active : [...active, slug];
		let count = 0;
		for (const model of models) {
			if (matchModelTagSlugs(model, probe).matches) {
				count += 1;
			}
		}
		tags.push({ slug, label, count, selected });
	}

	const sortMode: TagSortMode = options.sort ?? 'alpha';
	tags.sort((a, b) => {
		if (sortMode === 'count') {
			const countDiff = (unfacetedCounts.get(b.slug) ?? 0) - (unfacetedCounts.get(a.slug) ?? 0);
			if (countDiff !== 0) return countDiff;
		}
		const labelCmp = a.label.localeCompare(b.label, undefined, { sensitivity: 'base' });
		if (labelCmp !== 0) return labelCmp;
		return a.slug.localeCompare(b.slug);
	});

	return { tags, untaggedCount };
}
