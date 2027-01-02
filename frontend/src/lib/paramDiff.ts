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
import type { ComponentPresetBundle, ParamField, ParamsRecord, Preset, VariableEntry } from './types';
import { extractPresetLinks } from './variables';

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
	if (Array.isArray(value)) {
		const raw = JSON.stringify(value);
		return raw.length <= MAX_INLINE_JSON_LEN ? raw : `[${value.length} items]`;
	}
	if (isPlainObject(value)) {
		const raw = JSON.stringify(value);
		return raw.length <= MAX_INLINE_JSON_LEN ? raw : '{…}';
	}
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

/** Format a value cell with its variable link when linked (e.g. `=magnet_clearance (0.1)`). */
function formatLinkedOrPlainValue(
	value: unknown,
	peer: unknown,
	varName: string | undefined,
	variablesByName?: ReadonlyMap<string, VariableEntry>,
): string {
	if (!varName) return formatParamValue(value, peer);
	const resolved = variablesByName?.get(varName)?.value ?? value;
	if (typeof resolved === 'number' && Number.isFinite(resolved)) {
		return `=${varName} (${resolved})`;
	}
	return `=${varName}`;
}

/** Collect leaf diff rows across `keysSource` (or the union of keys in `before` and `after`). */
function collectParamRows(
	before: ParamsRecord,
	after: ParamsRecord,
	prefix: string,
	rows: ParamDiffRow[],
	options: {
		onlyKeysFrom?: ParamsRecord;
		skipGroupPaths?: ReadonlySet<string>;
		beforeLinks?: Record<string, string>;
		afterLinks?: Record<string, string>;
		variablesByName?: ReadonlyMap<string, VariableEntry>;
		seenPaths?: Set<string>;
	} = {},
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

		if (options.skipGroupPaths?.has(path)) continue;

		if (isPlainObject(beforeVal) && isPlainObject(afterVal)) {
			collectParamRows(beforeVal, afterVal, path, rows, {
				onlyKeysFrom: subKeys,
				skipGroupPaths: options.skipGroupPaths,
				beforeLinks: options.beforeLinks,
				afterLinks: options.afterLinks,
				variablesByName: options.variablesByName,
				seenPaths: options.seenPaths,
			});
			continue;
		}
		const beforeLink = options.beforeLinks?.[path];
		const afterLink = options.afterLinks?.[path];
		if (paramsEqual(beforeVal, afterVal) && beforeLink === afterLink) continue;
		options.seenPaths?.add(path);
		rows.push({
			path,
			before: formatLinkedOrPlainValue(beforeVal, afterVal, beforeLink, options.variablesByName),
			after: formatLinkedOrPlainValue(afterVal, beforeVal, afterLink, options.variablesByName),
		});
	}
}

/** Add diff rows for paths whose variable link changed even when their numeric value did not (or wasn't in `onlyKeysFrom`). */
function appendRemainingLinkRows(
	beforeParams: ParamsRecord,
	afterParams: ParamsRecord,
	beforeLinks: Record<string, string>,
	afterLinks: Record<string, string>,
	rows: ParamDiffRow[],
	seenPaths: ReadonlySet<string>,
	skipGroupPaths?: ReadonlySet<string>,
	variablesByName?: ReadonlyMap<string, VariableEntry>,
): void {
	const allPaths = [...new Set([...Object.keys(beforeLinks), ...Object.keys(afterLinks)])];
	for (const path of allPaths) {
		if (seenPaths.has(path)) continue;
		if (skipGroupPaths && [...skipGroupPaths].some((grp) => path === grp || path.startsWith(`${grp}.`))) {
			continue;
		}
		const beforeLink = beforeLinks[path];
		const afterLink = afterLinks[path];
		if (beforeLink === afterLink) continue;
		const beforeVal = getParamByPath(beforeParams, path);
		const afterVal = getParamByPath(afterParams, path);
		rows.push({
			path,
			before: formatLinkedOrPlainValue(beforeVal, afterVal, beforeLink, variablesByName),
			after: formatLinkedOrPlainValue(afterVal, beforeVal, afterLink, variablesByName),
		});
	}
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
	variablesByName?: ReadonlyMap<string, VariableEntry>,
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
	const beforeLinks = extractPresetLinks(preset, fields);
	const afterLinks = extractPresetLinks({ ...preset, user_layer: undefined, resolved_params: afterParams }, fields);
	const seenPaths = new Set<string>();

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
		collectParamRows(beforeParams, afterParams, '', rows, {
			onlyKeysFrom: layer.params,
			beforeLinks,
			afterLinks,
			variablesByName,
			seenPaths,
		});
	}
	appendRemainingLinkRows(
		beforeParams,
		afterParams,
		beforeLinks,
		afterLinks,
		rows,
		seenPaths,
		undefined,
		variablesByName,
	);

	return rows;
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
	variablesByName?: ReadonlyMap<string, VariableEntry>,
): ParamDiffRow[] {
	const rows: ParamDiffRow[] = [];
	const savedParams = presetValues(preset, defaults);
	const savedPicks = extractComponentPresetSelections(preset, fields, components);
	const beforeLinks =
		scope === 'library'
			? extractPresetLinks({ ...preset, user_layer: undefined }, fields)
			: extractPresetLinks(preset, fields);
	// User variables never live inside a library preset: library scope receives plain numeric values.
	const afterLinks = scope === 'library' ? {} : liveLinks;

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
		for (const path of Object.keys(preset.user_layer.links ?? {})) {
			const underlyingVal = getParamByPath(underlying.params, path);
			if (underlyingVal !== undefined) {
				beforeParams = setParamByPath(beforeParams, path, deepClone(underlyingVal));
			}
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
	const seenPaths = new Set<string>();
	for (const field of componentFields) {
		// Disabled or toggled groups are shown as On/Off by collectParamRows rather than as preset picks.
		if (getParamByPath(beforeParams, field.path) === null || getParamByPath(liveParams, field.path) === null) {
			continue;
		}
		const beforeKey = beforePicks[field.path] ?? field.component_preset ?? 'base';
		const afterKey = liveComponentPresets[field.path] ?? field.component_preset ?? 'base';
		if (beforeKey === afterKey) continue;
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
			collectParamRows(newPresetGroup, liveGroup, field.path, rows, {
				afterLinks,
				variablesByName,
				seenPaths,
			});
		}
	}

	collectParamRows(beforeParams, liveParams, '', rows, {
		skipGroupPaths: changedComponentGroups,
		beforeLinks,
		afterLinks,
		variablesByName,
		seenPaths,
	});
	appendRemainingLinkRows(
		beforeParams,
		liveParams,
		beforeLinks,
		afterLinks,
		rows,
		seenPaths,
		changedComponentGroups,
		variablesByName,
	);
	return rows;
}
