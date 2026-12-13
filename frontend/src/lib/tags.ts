import type { ModelInfo } from './types';

export interface KnownTag {
	slug: string;
	label: string;
	count: number;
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
 * Trim and deduplicate a list of tag labels by normalized slug.
 * Drops empty-slug tags and keeps the first seen trimmed display label.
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
	return base;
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
