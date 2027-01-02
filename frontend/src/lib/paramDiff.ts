import { isAutoSpec } from './dynamic';
import {
	collectComponentFields,
	componentPresetValues,
	extractComponentPresetSelections,
	getParamByPath,
	isPlainObject,
	normalizeParamsWithFields,
	paramsEqual,
	presetValues,
} from './params';
import type { ComponentPresetBundle, ParamField, ParamsRecord, Preset } from './types';
import { collectBoundFieldPaths, componentPresetLinks, libraryValues, type ModelVariables } from './variables';

export interface ParamDiffRow {
	/** Parameter path (or `<group> (preset)` for a component preset pick). */
	path: string;
	/** Source line number when editing a Python file. */
	line?: number;
	/** Formatted value before the change. */
	before: string;
	/** Formatted value after the change. */
	after: string;
}

const MAX_INLINE_JSON_LEN = 40;

/** Stands for an item that a list does not have, as None can be an item too. */
const ABSENT = Symbol('absent');

function fitsInline(value: unknown): boolean {
	return JSON.stringify(value).length <= MAX_INLINE_JSON_LEN;
}

/** Format a parameter value for a compact before/after diff cell. */
export function formatParamValue(value: unknown, peer?: unknown): string {
	if (value === ABSENT) return 'Absent';
	const toggledGroup =
		((value === null || value === undefined) && isPlainObject(peer))
		|| (isPlainObject(value) && (peer === null || peer === undefined));
	if (toggledGroup) {
		return isPlainObject(value) ? 'On' : 'Off';
	}
	if (value === null || value === undefined) return 'None';
	if (typeof value === 'boolean' || typeof value === 'number') return String(value);
	if (typeof value === 'string') return JSON.stringify(value);
	if (Array.isArray(value)) return fitsInline(value) ? JSON.stringify(value) : `[${value.length} items]`;
	if (isPlainObject(value)) return fitsInline(value) ? JSON.stringify(value) : '{…}';
	return String(value);
}

function componentPresetLabel(
	field: ParamField | undefined,
	key: string,
	components: Record<string, ComponentPresetBundle>,
): string {
	const id = field?.component_id;
	if (id && Object.prototype.hasOwnProperty.call(components, id)) {
		const match = components[id].presets.find((p) => p.key === key);
		if (match?.label) return match.label;
	}
	return key === 'base' ? 'Base' : key;
}

/** The preset a linked group is on, or null while the group is off. */
function linkedPresetKey(field: ParamField, params: ParamsRecord, picks: Record<string, string>): string | null {
	if (!isPlainObject(getParamByPath(params, field.path))) return null;
	return picks[field.path] ?? field.component_preset ?? 'base';
}

/** Format a value cell with its variable link when linked (e.g. `=magnet_clearance (0.1)`). */
function formatLinkedOrPlainValue(value: unknown, peer: unknown, varName: string | undefined): string {
	if (!varName) return formatParamValue(value, peer);

	if (typeof value === 'number' && Number.isFinite(value)) {
		return `=${varName} (${value})`;
	}
	return `=${varName}`;
}

interface LinkOptions {
	/** The variable each linked field is on, by path, before and after. */
	beforeLinks?: Record<string, string>;
	afterLinks?: Record<string, string>;
}

interface ParamRowOptions extends LinkOptions {
	/** Limits the rows to these keys. */
	onlyKeysFrom?: ParamsRecord;
	skipPaths?: ReadonlySet<string>;
	/** Whether a group that was switched on is followed by its values, and not only said to be on. */
	listSwitchedOn?: boolean;
}

function valueRow(path: string, before: unknown, after: unknown, options: LinkOptions): ParamDiffRow {
	const { beforeLinks, afterLinks } = options;
	return {
		path,
		before: formatLinkedOrPlainValue(before, after, beforeLinks?.[path]),
		after: formatLinkedOrPlainValue(after, before, afterLinks?.[path]),
	};
}

/** Rows for fields whose link changed, and which `rows` does not have yet. */
function remainingLinkRows(
	before: ParamsRecord,
	after: ParamsRecord,
	rows: ParamDiffRow[],
	options: LinkOptions & { skipPaths?: ReadonlySet<string> },
): ParamDiffRow[] {
	const { beforeLinks = {}, afterLinks = {}, skipPaths = new Set<string>() } = options;
	const seen = new Set(rows.map((row) => row.path));
	const skipped = (path: string) => [...skipPaths].some((skip) => path === skip || path.startsWith(`${skip}.`));
	return Object.keys({ ...beforeLinks, ...afterLinks })
		.filter((path) => beforeLinks[path] !== afterLinks[path] && !seen.has(path) && !skipped(path))
		.map((path) => valueRow(path, getParamByPath(before, path), getParamByPath(after, path), options));
}

/** Rows for every value in which `before` and `after`, two sets of values of `fields`, differ. */
function paramRows(
	before: ParamsRecord,
	after: ParamsRecord,
	fields: ParamField[],
	options: ParamRowOptions = {},
	prefix = '',
): ParamDiffRow[] {
	const rows: ParamDiffRow[] = [];
	// An item of a list may leave out what its defaults give, which its controls show all the same.
	const [from, to] = [before, after].map((params) => normalizeParamsWithFields(params, fields));
	collectRows(from, to, prefix, rows, options);
	return rows;
}

/** Collects the rows of a value and of all in it. Either side may be ABSENT, and then so is all in it. */
function collectRows(
	before: unknown,
	after: unknown,
	path: string,
	rows: ParamDiffRow[],
	options: ParamRowOptions,
): void {
	if (options.skipPaths?.has(path)) return;
	const present = [before, after].filter((value) => value !== ABSENT);
	if (present.every(isPlainObject)) {
		const { onlyKeysFrom } = options;
		for (const key of Object.keys(onlyKeysFrom ?? { ...present[0], ...present[1] })) {
			const [from, to] = [before, after].map((side) => (isPlainObject(side) ? side[key] : ABSENT));
			const subKeys = onlyKeysFrom?.[key];
			const inside = { ...options, onlyKeysFrom: isPlainObject(subKeys) ? subKeys : undefined };
			collectRows(from, to, path ? `${path}.${key}` : key, rows, inside);
		}
		return;
	}
	if (paramsEqual(before, after) && options.beforeLinks?.[path] === options.afterLinks?.[path]) return;
	// A list too long to show whole goes item by item, numbered as the parameters are.
	const lists = present.filter((value) => value !== null && value !== undefined);
	if (lists.every(Array.isArray) && !lists.every(fitsInline)) {
		for (let index = 0; index < Math.max(...lists.map((list) => list.length)); index++) {
			const [from, to] = [before, after].map((side) =>
				Array.isArray(side) && index < side.length ? (side[index] as unknown) : ABSENT,
			);
			collectRows(from, to, `${path} #${index + 1}`, rows, options);
		}
		return;
	}
	rows.push(valueRow(path, before, after, options));
	if (options.listSwitchedOn && isPlainObject(after)) {
		collectRows({}, after, path, rows, { ...options, onlyKeysFrom: undefined });
	}
}

/**
 * Before/after rows from what `preset` gives (null for the model's defaults) to the live values. Every value is
 * compared as it resolves, however sparse the preset: for a linked group on another component or spec preset, that
 * preset is listed, and so is each value it changes.
 */
export function comparePresetDiff(
	preset: Preset | null,
	liveParams: ParamsRecord,
	liveComponentPresets: Record<string, string>,
	defaults: ParamsRecord,
	fields: ParamField[],
	components: Record<string, ComponentPresetBundle>,
	liveLinks: Record<string, string> = {},
): ParamDiffRow[] {
	const rows: ParamDiffRow[] = [];
	const presetParams = presetValues(preset, defaults);
	const presetPicks = extractComponentPresetSelections(preset, fields, components);
	const linkedFields = collectComponentFields(fields);
	for (const field of linkedFields) {
		const [before, after] = [
			linkedPresetKey(field, presetParams, presetPicks),
			linkedPresetKey(field, liveParams, liveComponentPresets),
		];
		if (before === after) continue;
		const label = (key: string | null) =>
			key === null ? (isAutoSpec(field) ? 'Auto' : 'Off') : componentPresetLabel(field, key, components);
		rows.push({ path: `${field.path} (preset)`, before: label(before), after: label(after) });
	}
	const options = {
		skipPaths: collectBoundFieldPaths(fields),
		beforeLinks: preset?.resolved_links,
		afterLinks: liveLinks,
	};
	const values = paramRows(presetParams, liveParams, fields, { ...options, listSwitchedOn: true });
	values.push(...remainingLinkRows(presetParams, liveParams, values, options));
	// That a linked group is on or off is in the row of its preset.
	const linkedPaths = new Set(linkedFields.map((field) => field.path));
	return [...rows, ...values.filter((row) => !linkedPaths.has(row.path))];
}

/**
 * Before/after rows for reverting `preset` (dropping its `user_layer` back to the underlying
 * library or base preset). Only walks keys touched by `user_layer` so unrelated defaults or
 * server-side bindings never appear as false diffs.
 */
export function revertPresetDiff(
	preset: Preset,
	defaults: ParamsRecord,
	fields: ParamField[],
	components: Record<string, ComponentPresetBundle>,
): ParamDiffRow[] {
	const layer = preset.user_layer;
	if (!layer) return [];

	const rows: ParamDiffRow[] = [];
	const afterParams = preset.below?.params ?? defaults;
	const afterPicks = extractComponentPresetSelections({ ...preset, user_layer: undefined }, fields, components);
	const beforeParams = presetValues(preset, defaults);
	const fieldByPath = new Map(collectComponentFields(fields).map((f) => [f.path, f]));
	const beforeLinks = preset.resolved_links;
	const afterLinks = preset.below?.links;
	const linkOptions = { beforeLinks, afterLinks };

	for (const [groupPath, beforeKey] of Object.entries(layer.component_presets ?? {})) {
		const afterKey = afterPicks[groupPath] ?? 'base';
		if (beforeKey === afterKey) continue;
		const field = fieldByPath.get(groupPath);
		rows.push({
			path: `${groupPath} (preset)`,
			before: componentPresetLabel(field, beforeKey, components),
			after: componentPresetLabel(field, afterKey, components),
		});
	}

	const changed = { ...layer.params };
	if (Object.keys(changed).length)
		rows.push(...paramRows(beforeParams, afterParams, fields, { ...linkOptions, onlyKeysFrom: changed }));
	return [...rows, ...remainingLinkRows(beforeParams, afterParams, rows, linkOptions)];
}

/**
 * Before/after rows for updating `preset` with live `params`, `componentPresets`, and `liveLinks`.
 * - For `scope === 'user'`, diffs against the preset as currently saved (including any existing `user_layer`).
 * - For `scope === 'library'`, diffs against the underlying library preset so any existing `user_layer`
 *   changes being merged into the library are visible alongside live edits.
 */
export function updatePresetDiff(
	preset: Preset,
	scope: 'user' | 'library',
	liveParams: ParamsRecord,
	liveComponentPresets: Record<string, string>,
	defaults: ParamsRecord,
	fields: ParamField[],
	components: Record<string, ComponentPresetBundle>,
	liveLinks: Record<string, string> = {},
	variables?: ModelVariables,
	add: string[] = [],
): ParamDiffRow[] {
	const rows: ParamDiffRow[] = [];
	const shared = scope === 'library';
	const baseline =
		shared && preset.user_layer
			? {
					...preset,
					user_layer: undefined,
					resolved_params: preset.below?.params,
					resolved_links: preset.below?.links,
				}
			: preset;
	const beforePicks = extractComponentPresetSelections(baseline, fields, components);
	const saved = presetValues(baseline, defaults);
	const links = baseline.resolved_links ?? {};
	const { params: beforeParams, links: beforeLinks } =
		shared && variables ? libraryValues(saved, links, variables) : { params: saved, links };
	const after =
		shared && variables
			? libraryValues(liveParams, liveLinks, variables, add)
			: { params: liveParams, links: liveLinks };
	const afterLinks = after.links;
	liveParams = after.params;

	const componentFields = collectComponentFields(fields);
	const changedComponentGroups = new Set<string>();
	for (const field of componentFields) {
		const beforeKey = linkedPresetKey(field, beforeParams, beforePicks);
		const afterKey = linkedPresetKey(field, liveParams, liveComponentPresets);
		// Disabled or toggled groups are shown as On/Off by paramRows rather than as preset picks.
		if (beforeKey === null || afterKey === null || beforeKey === afterKey) continue;
		changedComponentGroups.add(field.path);
		rows.push({
			path: `${field.path} (preset)`,
			before: componentPresetLabel(field, beforeKey, components),
			after: componentPresetLabel(field, afterKey, components),
		});
		// Also show any manual overrides inside the group beyond the newly picked component preset.
		const group = componentPresetValues(field, afterKey, components);
		const groupLinks = componentPresetLinks(field, afterKey, components);
		const baselineGroup =
			shared && variables
				? libraryValues(group, groupLinks, variables, [], field.path)
				: { params: group, links: groupLinks };
		const liveGroup = getParamByPath(liveParams, field.path);
		if (isPlainObject(liveGroup)) {
			const options = { beforeLinks: baselineGroup.links, afterLinks };
			rows.push(...paramRows(baselineGroup.params, liveGroup, field.children ?? [], options, field.path));
		}
	}

	const options = { skipPaths: changedComponentGroups, beforeLinks, afterLinks };
	rows.push(...paramRows(beforeParams, liveParams, fields, options));
	return [...rows, ...remainingLinkRows(beforeParams, liveParams, rows, options)];
}

/** Show the difference between the live links and what a library recipient gets. */
export function libraryLinkDiff(
	links: Record<string, string>,
	variables: ModelVariables,
	add: string[],
): ParamDiffRow[] {
	const rows: ParamDiffRow[] = [];
	for (const [path, link] of Object.entries(links)) {
		const current = variables.get(link);
		const shared = variables.own(link);
		if (!current || add.includes(link) || shared?.value === current.value) continue;
		rows.push({
			path,
			before: formatLinkedOrPlainValue(current.value, undefined, link),
			after: formatLinkedOrPlainValue(shared?.value ?? current.value, undefined, shared ? link : undefined),
		});
	}
	return rows;
}
