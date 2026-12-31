import type { ParamField } from './types';

/**
 * The paths of the parameters that have every word of `query` in their name or that of a group they are in, with
 * the groups around them. Null when there is nothing to search for.
 */
export function searchParams(fields: ParamField[], query: string): ReadonlySet<string> | null {
	const words = query.toLowerCase().split(/\s+/).filter(Boolean);
	if (words.length === 0) return null;
	const found = new Set<string>();

	const visit = (field: ParamField, around: string): boolean => {
		if (field.hidden) return false;
		const names = `${around} ${field.label} ${field.name}`.toLowerCase();
		// Every child is visited, as each decides for itself whether it is shown.
		const inside = (field.children ?? []).filter((child) => visit(child, names));
		// The fields of a list's items share their paths, so the list is shown as a whole.
		const inItem = (field.item?.children ?? []).map(({ label, name }) => `${names} ${label} ${name}`.toLowerCase());
		const matches = [names, ...inItem].some((text) => words.every((word) => text.includes(word)));
		if (!matches && inside.length === 0) return false;
		found.add(field.path);
		return true;
	};
	for (const field of fields) visit(field, '');
	return found;
}
