import { isAutoSpec } from './dynamic';
import {
	applyBindings,
	collectComponentFields,
	componentPresetValues,
	deepClone,
	extractComponentPresetSelections,
	getParamByPath,
	isPlainObject,
	mergeWithDefaults,
	paramsEqual,
	presetValues,
	setParamByPath,
} from './params';
import type { ComponentPresetBundle, ParamField, ParamsRecord, Preset } from './types';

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

function fitsInline(value: unknown): boolean {
	return JSON.stringify(value).length <= MAX_INLINE_JSON_LEN;
}

/** Format a parameter value for a compact before/after diff cell. */
export function formatParamValue(value: unknown, peer?: unknown): string {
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

/** Resolve the underlying library/base preset parameters without `user_layer`. */
function resolveUnderlyingParams(
	preset: Preset,
	defaults: ParamsRecord,
	fields: ParamField[],
	components: Record<string, ComponentPresetBundle>,
): { params: ParamsRecord; componentPicks: Record<string, string> } {
	const withoutUserLayer: Preset = { ...preset, user_layer: undefined };
	const componentPicks = extractComponentPresetSelections(withoutUserLayer, fields, components);
	let params = deepClone(defaults);
	for (const field of collectComponentFields(fields)) {
		if (getParamByPath(params, field.path) === null) continue;
		const pick = componentPicks[field.path];
		if (!pick) continue;
		params = setParamByPath(params, field.path, componentPresetValues(field, pick, components));
	}
	params = mergeWithDefaults(params, preset.params ?? {}, fields);
	params = applyBindings(params, fields);
	return { params, componentPicks };
}

interface ParamRowOptions {
	/** Limits the rows to these keys. */
	onlyKeysFrom?: ParamsRecord;
	skipPaths?: ReadonlySet<string>;
	/** Whether a group that was switched on is followed by its values, and not only said to be on. */
	listSwitchedOn?: boolean;
}

/** Collect leaf diff rows for every key in `before` or `after`. */
function collectParamRows(
	before: ParamsRecord,
	after: ParamsRecord,
	prefix: string,
	rows: ParamDiffRow[],
	options: ParamRowOptions = {},
): void {
	const keys = options.onlyKeysFrom
		? Object.keys(options.onlyKeysFrom)
		: [...new Set([...Object.keys(before), ...Object.keys(after)])];

	for (const key of keys) {
		const path = prefix ? `${prefix}.${key}` : key;
		const beforeVal = before[key];
		const afterVal = after[key];
		const subKeys =
			options.onlyKeysFrom && isPlainObject(options.onlyKeysFrom[key]) ? options.onlyKeysFrom[key] : undefined;

		if (options.skipPaths?.has(path)) continue;

		if (isPlainObject(beforeVal) && isPlainObject(afterVal)) {
			collectParamRows(beforeVal, afterVal, path, rows, { ...options, onlyKeysFrom: subKeys });
			continue;
		}
		if (paramsEqual(beforeVal, afterVal)) continue;
		if (Array.isArray(beforeVal) && Array.isArray(afterVal) && !(fitsInline(beforeVal) && fitsInline(afterVal))) {
			collectItemRows(beforeVal, afterVal, path, rows);
			continue;
		}
		rows.push({
			path,
			before: formatParamValue(beforeVal, afterVal),
			after: formatParamValue(afterVal, beforeVal),
		});
		if (options.listSwitchedOn && isPlainObject(afterVal)) {
			collectParamRows({}, afterVal, path, rows, { ...options, onlyKeysFrom: undefined });
		}
	}
}

/** The same for two lists that are too long to show whole, item by item, numbered as the parameters are. */
function collectItemRows(before: unknown[], after: unknown[], listPath: string, rows: ParamDiffRow[]): void {
	for (let index = 0; index < Math.max(before.length, after.length); index++) {
		const [beforeItem, afterItem] = [before[index], after[index]];
		if (paramsEqual(beforeItem, afterItem)) continue;
		const path = `${listPath} #${index + 1}`;
		if (isPlainObject(beforeItem) || isPlainObject(afterItem)) {
			const [from, to] = [beforeItem, afterItem].map((item) => (isPlainObject(item) ? item : {}));
			collectParamRows(from, to, path, rows);
		} else {
			rows.push({ path, before: formatParamValue(beforeItem), after: formatParamValue(afterItem) });
		}
	}
}

/** The values that `bind=` copies from another one, which a change of that one would list again. */
function boundPaths(fields: ParamField[]): string[] {
	return fields.flatMap((field) => [
		...Object.keys(field.bind ?? {}).map((target) => `${field.path}.${target}`),
		...boundPaths(field.children ?? []),
	]);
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
	const values: ParamDiffRow[] = [];
	collectParamRows(presetParams, liveParams, '', values, {
		skipPaths: new Set(boundPaths(fields)),
		listSwitchedOn: true,
	});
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
	const { params: afterParams, componentPicks: afterPicks } = resolveUnderlyingParams(
		preset,
		defaults,
		fields,
		components,
	);
	const beforeParams = preset.resolved_params
		? deepClone(preset.resolved_params)
		: mergeWithDefaults(afterParams, layer.params ?? {}, fields);
	const fieldByPath = new Map(collectComponentFields(fields).map((f) => [f.path, f]));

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

	if (layer.params && isPlainObject(layer.params)) {
		collectParamRows(beforeParams, afterParams, '', rows, { onlyKeysFrom: layer.params });
	}

	return rows;
}

/**
 * Before/after rows for updating `preset` with live `params` and `componentPresets`.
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
): ParamDiffRow[] {
	const rows: ParamDiffRow[] = [];
	const savedParams = presetValues(preset, defaults);
	const savedPicks = extractComponentPresetSelections(preset, fields, components);

	let beforeParams = savedParams;
	let beforePicks = savedPicks;
	if (scope === 'library' && preset.user_layer) {
		const underlying = resolveUnderlyingParams(preset, defaults, fields, components);
		beforePicks = underlying.componentPicks;
		// Start from `savedParams` and replace only user-layer paths with underlying values so
		// untouched server-resolved fields cannot produce false diffs.
		beforeParams = deepClone(savedParams);
		const restorePaths = (layerObj: ParamsRecord, prefix: string) => {
			for (const [key, val] of Object.entries(layerObj)) {
				const path = prefix ? `${prefix}.${key}` : key;
				if (isPlainObject(val) && isPlainObject(getParamByPath(underlying.params, path))) {
					restorePaths(val, path);
				} else {
					beforeParams = setParamByPath(
						beforeParams,
						path,
						deepClone(getParamByPath(underlying.params, path)),
					);
				}
			}
		};
		if (preset.user_layer.params && isPlainObject(preset.user_layer.params)) {
			restorePaths(preset.user_layer.params, '');
		}
		for (const groupPath of Object.keys(preset.user_layer.component_presets ?? {})) {
			const underlyingGroup = getParamByPath(underlying.params, groupPath);
			if (underlyingGroup !== undefined) {
				beforeParams = setParamByPath(beforeParams, groupPath, deepClone(underlyingGroup));
			}
		}
	}

	const componentFields = collectComponentFields(fields);
	const changedComponentGroups = new Set<string>();
	for (const field of componentFields) {
		const beforeKey = linkedPresetKey(field, beforeParams, beforePicks);
		const afterKey = linkedPresetKey(field, liveParams, liveComponentPresets);
		// Disabled or toggled groups are shown as On/Off by collectParamRows rather than as preset picks.
		if (beforeKey === null || afterKey === null || beforeKey === afterKey) continue;
		changedComponentGroups.add(field.path);
		rows.push({
			path: `${field.path} (preset)`,
			before: componentPresetLabel(field, beforeKey, components),
			after: componentPresetLabel(field, afterKey, components),
		});
		// Also show any manual overrides inside the group beyond the newly picked component preset.
		const newPresetGroup = componentPresetValues(field, afterKey, components);
		const liveGroup = getParamByPath(liveParams, field.path);
		if (isPlainObject(liveGroup)) {
			collectParamRows(newPresetGroup, liveGroup, field.path, rows);
		}
	}

	collectParamRows(beforeParams, liveParams, '', rows, { skipPaths: changedComponentGroups });
	return rows;
}
