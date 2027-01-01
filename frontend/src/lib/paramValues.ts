import { isFieldShown, type DynamicState } from './dynamic';
import { getGroupDefaultsForField, getParamByPath, isPlainObject } from './params';
import type { ParamField, ParamsRecord } from './types';

/** A field's value in `params`, or its default where they have none. */
export function fieldValue(field: ParamField, params: ParamsRecord): unknown {
	const value = getParamByPath(params, field.path);
	return value !== undefined ? value : field.default;
}

/** The values in a group, or its defaults while it has none. */
export function groupFieldValues(group: ParamField, params: ParamsRecord): ParamsRecord {
	const value = fieldValue(group, params);
	return isPlainObject(value) ? value : getGroupDefaultsForField(group);
}

/** A value as text to read, such as in "Reset Width to 20 mm". `unset` is what null is called. */
export function describeParamValue(value: unknown, field: ParamField, unset: string): string {
	if (value === null || value === undefined) return unset;
	if (field.type === 'list' && Array.isArray(value)) {
		return `${value.length} ${value.length === 1 ? 'item' : 'items'}`;
	}
	if (field.type === 'bool') return value ? 'On' : 'Off';
	if (field.type === 'int' || field.type === 'float') return withUnit(value, field);
	if (typeof value === 'string') return value === '' ? 'empty' : `"${value}"`;
	if (typeof value === 'object') return JSON.stringify(value);
	return String(value);
}

function withUnit(value: unknown, field: ParamField): string {
	return field.unit ? `${value} ${field.unit}` : String(value);
}

export interface ParamValueEntry {
	path: string;
	/** The names of the groups it is in, then its own. */
	label: string;
	value: string;
}

/** Every value in a group and in the groups inside it, as text, but for the fields that do not show. */
export function listGroupValues(
	group: ParamField,
	values: ParamsRecord,
	context: { rootParams: ParamsRecord; dynamicState: DynamicState; unset: string; unsetGroup: string },
): ParamValueEntry[] {
	const entries: ParamValueEntry[] = [];
	const collect = (fields: ParamField[], groupValues: ParamsRecord, groupLabel: string) => {
		for (const field of fields) {
			if (!isFieldShown(field, context.dynamicState[field.path], context.rootParams, groupValues)) continue;
			const value = groupValues[field.name] !== undefined ? groupValues[field.name] : field.default;
			const label = groupLabel ? `${groupLabel} · ${field.label}` : field.label;
			if (field.type !== 'group') {
				entries.push({ path: field.path, label, value: describeParamValue(value, field, context.unset) });
			} else if (value === null || value === undefined) {
				entries.push({ path: field.path, label, value: context.unsetGroup });
			} else if (isPlainObject(value)) {
				collect(field.children ?? [], value, label);
			}
		}
	};
	collect(group.children ?? [], values, '');
	return entries;
}

const NAMING_FIELDS = ['name', 'label', 'title', 'id'];
const TELLING_NUMBERS = new Set(['length', 'width', 'height', 'diameter', 'radius', 'size', 'depth', 'offset']);

/** What tells one item of a list from the others: its name, or else up to three of its values. */
export function summarizeListItem(item: ParamsRecord, fields: ParamField[], rootParams: ParamsRecord): string {
	for (const key of NAMING_FIELDS) {
		const name = item[key];
		if (typeof name === 'string' && name.trim() !== '') return name.trim();
	}

	const choices: string[] = [];
	const tellingNumbers: string[] = [];
	const otherNumbers: string[] = [];
	for (const field of fields) {
		if (!isFieldShown(field, undefined, rootParams, item)) continue;
		const value = item[field.name] !== undefined ? item[field.name] : field.default;
		if (value === null || value === undefined || value === '') continue;
		if (field.type === 'enum' && choices.length < 2) {
			choices.push(String(value));
		} else if ((field.type === 'int' || field.type === 'float') && typeof value === 'number' && value !== 0) {
			(TELLING_NUMBERS.has(field.name) ? tellingNumbers : otherNumbers).push(withUnit(value, field));
		}
	}
	return [...choices, ...tellingNumbers, ...otherNumbers].slice(0, 3).join(' · ');
}
