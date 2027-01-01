import { isFieldShown, type DynamicState } from './dynamic';
import { isPlainObject } from './params';
import { fieldValue, groupFieldValues } from './paramValues';
import type { ParamField, ParamsRecord } from './types';

/**
 * The paths of the parameters on show that have every word of `query` in their name or that of a group they are
 * in, with the groups around them. Null when there is nothing to search for.
 */
export function searchParams(
	fields: ParamField[],
	query: string,
	rootParams: ParamsRecord,
	dynamicState: DynamicState,
): ReadonlySet<string> | null {
	const words = query.toLowerCase().split(/\s+/).filter(Boolean);
	if (words.length === 0) return null;
	const found = new Set<string>();

	const visit = (field: ParamField, around: string, groupParams: ParamsRecord): boolean => {
		if (field.hidden || !isFieldShown(field, dynamicState[field.path], rootParams, groupParams)) return false;
		const names = `${around} ${field.label} ${field.name}`.toLowerCase();
		// Every child is visited, as each decides for itself whether it is shown.
		const children = field.children ?? [];
		const values = children.length > 0 ? groupFieldValues(field, rootParams) : {};
		const inside = children.filter((child) => visit(child, names, values));
		// The fields of a list's items share their paths, so the list is shown as a whole.
		const inItem = itemFields(field, rootParams).map(({ label, name }) =>
			`${names} ${label} ${name}`.toLowerCase(),
		);
		const matches = [names, ...inItem].some((text) => words.every((word) => text.includes(word)));
		if (!matches && inside.length === 0) return false;
		found.add(field.path);
		return true;
	};
	for (const field of fields) visit(field, '', rootParams);
	return found;
}

/** The fields that any item of a list shows, or that a first one could have. */
function itemFields(list: ParamField, rootParams: ParamsRecord): ParamField[] {
	const fields = list.item?.children ?? [];
	if (fields.length === 0) return fields;
	const value = fieldValue(list, rootParams);
	const items = Array.isArray(value) ? value.filter(isPlainObject) : [];
	if (items.length === 0) return fields;
	return fields.filter((field) => items.some((item) => isFieldShown(field, undefined, rootParams, item)));
}
