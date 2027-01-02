import type { ComponentPresetBundle, ModelDetailResponse, ParamField, ParamsRecord, Preset } from './types';

const DANGEROUS_KEYS = new Set(['__proto__', 'constructor', 'prototype']);

function hasOwn(obj: object, key: string): boolean {
	return Object.prototype.hasOwnProperty.call(obj, key);
}

export function isPlainObject(value: unknown): value is ParamsRecord {
	return typeof value === 'object' && value !== null && !Array.isArray(value);
}

export function paramsEqual(a: unknown, b: unknown): boolean {
	if (a === b) return true;
	if ((a === null || a === undefined) && (b === null || b === undefined)) return true;
	if (typeof a === 'number' && typeof b === 'number' && Number.isNaN(a) && Number.isNaN(b)) {
		return true;
	}
	if (Array.isArray(a) && Array.isArray(b)) {
		if (a.length !== b.length) return false;
		return a.every((item, i) => paramsEqual(item, b[i]));
	}
	if (isPlainObject(a) && isPlainObject(b)) {
		const keysA = Object.keys(a);
		const keysB = Object.keys(b);
		if (keysA.length !== keysB.length) return false;
		return keysA.every((k) => hasOwn(b, k) && paramsEqual(a[k], b[k]));
	}
	return false;
}

export function deepClone<T>(value: T): T {
	if (Array.isArray(value)) {
		return value.map((item) => deepClone(item)) as unknown as T;
	}
	if (isPlainObject(value)) {
		const out: ParamsRecord = {};
		for (const [k, v] of Object.entries(value)) {
			if (DANGEROUS_KEYS.has(k)) continue;
			out[k] = deepClone(v);
		}
		return out as unknown as T;
	}
	return value;
}

export function getGroupDefaultsForField(field: ParamField): ParamsRecord {
	if (isPlainObject(field.group_defaults)) {
		return deepClone(field.group_defaults);
	}
	if (isPlainObject(field.default)) {
		return deepClone(field.default);
	}
	return {};
}

export function collectComponentFields(fields: ParamField[]): ParamField[] {
	const result: ParamField[] = [];
	const walk = (list: ParamField[]) => {
		for (const f of list) {
			if (f.hidden) continue;
			if (f.type === 'group') {
				if (f.component_id) {
					result.push(f);
				}
				if (f.children) {
					walk(f.children);
				}
			}
		}
	};
	walk(fields);
	return result;
}

/**
 * Overlay existing user edits or sparse preset overrides onto canonical defaults.
 * Preserves null values for Optional[T] fields (including nullable groups) and drops keys removed from schema.
 */
export function mergeWithDefaults(
	defaults: ParamsRecord,
	overrides: ParamsRecord,
	fields?: ParamField[],
): ParamsRecord {
	const merged = deepClone(defaults);
	const fieldByName = fields ? new Map(fields.map((f) => [f.name, f])) : null;

	for (const [key, val] of Object.entries(overrides)) {
		const field = fieldByName?.get(key);
		// A spec's fields have no default, so a declared field is as good as a default's key.
		if (DANGEROUS_KEYS.has(key) || !(hasOwn(merged, key) || field)) continue;
		const defVal = merged[key];
		if (isPlainObject(defVal) && isPlainObject(val)) {
			merged[key] = mergeWithDefaults(defVal, val, field?.children);
		} else if (defVal === null && isPlainObject(val) && field?.type === 'group') {
			merged[key] = mergeWithDefaults(getGroupDefaultsForField(field), val, field.children);
		} else {
			merged[key] = deepClone(val);
		}
	}
	return merged;
}

/** Sparse copy of the values in `current` that differ from `baseline`. */
export function changedParams(current: ParamsRecord, baseline: ParamsRecord): ParamsRecord {
	const out: ParamsRecord = {};
	for (const [key, val] of Object.entries(current)) {
		if (DANGEROUS_KEYS.has(key)) continue;
		const base = hasOwn(baseline, key) ? baseline[key] : undefined;
		if (paramsEqual(val, base)) continue;
		out[key] = isPlainObject(val) && isPlainObject(base) ? changedParams(val, base) : deepClone(val);
	}
	return out;
}

/** The values a preset gives, as the server resolved them; the model's defaults for Base (`null`). */
export function presetValues(preset: Preset | null | undefined, defaults: ParamsRecord): ParamsRecord {
	return deepClone(preset?.resolved_params ?? defaults);
}

/** What a model is built with, and the component preset picked for each of its groups. */
export interface ModelValues {
	params: ParamsRecord;
	componentPresets: Record<string, string>;
}

/** Only what the user changed from what a preset gives. */
export function unsavedEdits(current: ModelValues, preset: ModelValues): ModelValues {
	return {
		params: changedParams(current.params, preset.params),
		componentPresets: Object.fromEntries(
			Object.entries(current.componentPresets).filter(([path, key]) => preset.componentPresets[path] !== key),
		),
	};
}

/**
 * What a preset gives in one version of a model, with `edits` made in another version on top. Edits of
 * fields that this version does not have are dropped.
 */
export function withEdits(
	{ fields, defaults, components }: Pick<ModelDetailResponse, 'fields' | 'defaults' | 'components'>,
	preset: Preset | null,
	edits: ModelValues,
): ModelValues {
	return {
		params: normalizeParamsWithFields(
			mergeWithDefaults(presetValues(preset, defaults), edits.params, fields),
			fields,
		),
		componentPresets: {
			...extractComponentPresetSelections(preset, fields, components),
			...edits.componentPresets,
		},
	};
}

/**
 * The values a component group takes when its preset `key` is picked: that component preset as
 * the server resolved it, then what the model pins on the group's hidden fields.
 */
export function componentPresetValues(
	field: ParamField,
	key: string,
	components: Record<string, ComponentPresetBundle>,
): ParamsRecord {
	const bundle =
		field.component_id && hasOwn(components, field.component_id) ? components[field.component_id] : undefined;
	const preset = bundle?.presets.find((p) => p.key === key);
	const values =
		preset?.resolved_params
		?? (bundle && Object.keys(bundle.defaults).length > 0 ? bundle.defaults : getGroupDefaultsForField(field));
	return field.pinned_params ? mergeWithDefaults(values, field.pinned_params) : deepClone(values);
}

// What bind= and component presets mean is defined by the slidercad package (python/slidercad/
// presets.py). The functions below repeat part of it for the page; a change to either side needs a
// case in python/tests/testdata/preset_rules.json, which both run.

/**
 * `params` with every `bind=` field set from its source, outer groups first, as the model will
 * see them. A source path is read from the level that declares the group; a source inside a
 * disabled (`null`) group gives `null`, and a disabled group's own bindings are skipped. Applying
 * it as values change keeps `when` conditions on bound fields live.
 */
export function applyBindings(params: ParamsRecord, fields: ParamField[]): ParamsRecord {
	const out = { ...params };
	for (const f of fields) {
		const child = out[f.name];
		if (f.type !== 'group' || DANGEROUS_KEYS.has(f.name) || !isPlainObject(child)) continue;
		const bound = { ...child };
		for (const [target, source] of Object.entries(f.bind ?? {})) {
			if (!DANGEROUS_KEYS.has(target)) bound[target] = deepClone(getParamByPath(out, source) ?? null);
		}
		out[f.name] = applyBindings(bound, f.children ?? []);
	}
	return out;
}

/**
 * The component preset each linked group is on under `preset` (`null` for the model's defaults),
 * as the server's preset engine works it out (`component_picks` in `slidercad.presets`). A group
 * nobody picked for is on what the component around it uses.
 */
export function extractComponentPresetSelections(
	preset: Preset | null | undefined,
	fields: ParamField[],
	components: Record<string, ComponentPresetBundle>,
	visited: string[] = [],
): Record<string, string> {
	const links = collectComponentFields(fields); // outer groups first
	let picks: Record<string, string> = {};
	for (const f of links) {
		if (!hasOwn(picks, f.path)) {
			picks = withComponentPick(picks, f, f.component_preset || 'base', components, visited);
		}
	}
	for (const named of [preset?.component_presets, preset?.user_layer?.component_presets]) {
		for (const f of links) {
			const key = named && hasOwn(named, f.path) ? String(named[f.path] ?? '').trim() : '';
			if (key) picks = withComponentPick(picks, f, key, components, visited);
		}
	}
	return picks;
}

/** `picks` with `field` on the preset `key`, and the groups inside it on what that preset uses. */
export function withComponentPick(
	picks: Record<string, string>,
	field: ParamField,
	key: string,
	components: Record<string, ComponentPresetBundle>,
	visited: string[] = [],
): Record<string, string> {
	const out = { ...picks, [field.path]: key };
	const id = field.component_id;
	if (!id || !hasOwn(components, id) || visited.includes(id)) return out;
	const bundle = components[id];
	const preset = bundle.presets.find((p) => p.key === key);
	const inside = extractComponentPresetSelections(preset, bundle.fields ?? [], components, [...visited, id]);
	for (const nested of collectComponentFields(field.children ?? [])) {
		const inner = nested.path.slice(field.path.length + 1);
		if (hasOwn(inside, inner)) out[nested.path] = inside[inner];
	}
	return out;
}

/**
 * Warnings for component or spec groups whose selected preset is user-only and cannot travel with a library preset.
 */
export function findUserComponentPresetWarnings(
	fields: ParamField[],
	components: Record<string, ComponentPresetBundle>,
	refs: Record<string, string>,
): string[] {
	const warnings: string[] = [];
	for (const f of collectComponentFields(fields)) {
		const refKey = hasOwn(refs, f.path) ? refs[f.path] : '';
		if (!refKey || refKey === 'base' || !f.component_id || !hasOwn(components, f.component_id)) continue;
		const matched = components[f.component_id].presets.find((p) => p.key === refKey);
		if (matched?.source === 'user') {
			const kind = f.component_role === 'spec' ? 'spec' : 'component';
			warnings.push(
				`${f.label} references a user-only ${kind} preset ("${matched.label}") that isn't part of the library.`,
			);
		}
	}
	return warnings;
}

/**
 * The selected component presets that say something about the current values: disabled groups and
 * a group's own declared preset are left out. For comparing selections; the server decides what a
 * save stores.
 */
export function significantComponentPresets(
	selected: Record<string, string>,
	currentParams: ParamsRecord,
	modelDefaults: ParamsRecord,
	fields: ParamField[],
): Record<string, string> {
	const out: Record<string, string> = {};
	for (const f of collectComponentFields(fields)) {
		const curVal = getParamByPath(currentParams, f.path);
		if (curVal === null || curVal === undefined) {
			continue;
		}
		const defVal = getParamByPath(modelDefaults, f.path);
		const defaultIsNull = defVal === null;
		const baseKey = f.component_preset || 'base';
		const key = (selected[f.path] ?? '').trim() || 'base';
		if (key === baseKey && !defaultIsNull) {
			continue;
		}
		out[f.path] = key;
	}
	return out;
}

function parseArrayIndex(part: string): number | null {
	if (!/^\d+$/.test(part)) return null;
	const idx = Number(part);
	return Number.isSafeInteger(idx) ? idx : null;
}

export function getParamByPath(root: ParamsRecord, path: string): unknown {
	if (!path) return undefined;
	const parts = path.split('.');
	let curr: unknown = root;
	for (const part of parts) {
		if (DANGEROUS_KEYS.has(part)) return undefined;
		if (Array.isArray(curr)) {
			const idx = parseArrayIndex(part);
			if (idx === null || idx < 0 || idx >= curr.length) return undefined;
			curr = curr[idx];
		} else if (isPlainObject(curr)) {
			if (!hasOwn(curr, part)) return undefined;
			curr = curr[part];
		} else {
			return undefined;
		}
	}
	return curr;
}

export function setParamByPath(root: ParamsRecord, path: string, value: unknown): ParamsRecord {
	const next: ParamsRecord = { ...root };
	if (!path) return next;
	const parts = path.split('.');
	if (parts.some((p) => !p || DANGEROUS_KEYS.has(p))) {
		return next;
	}

	let curr: ParamsRecord | unknown[] = next;
	for (let i = 0; i < parts.length - 1; i++) {
		const part = parts[i];
		const nextIsIndex = parseArrayIndex(parts[i + 1]) !== null;

		if (Array.isArray(curr)) {
			const idx = parseArrayIndex(part);
			if (idx === null) return next;
			const existing: unknown = curr[idx];
			const clonedChild: ParamsRecord | unknown[] = nextIsIndex
				? Array.isArray(existing)
					? [...existing]
					: []
				: isPlainObject(existing)
					? { ...existing }
					: {};
			curr[idx] = clonedChild;
			curr = clonedChild;
		} else {
			const existing: unknown = hasOwn(curr, part) ? curr[part] : undefined;
			const clonedChild: ParamsRecord | unknown[] = nextIsIndex
				? Array.isArray(existing)
					? [...existing]
					: []
				: isPlainObject(existing)
					? { ...existing }
					: {};
			curr[part] = clonedChild;
			curr = clonedChild;
		}
	}
	const lastPart = parts[parts.length - 1];
	if (Array.isArray(curr)) {
		const idx = parseArrayIndex(lastPart);
		if (idx !== null) {
			curr[idx] = value;
		}
	} else {
		curr[lastPart] = value;
	}
	return next;
}

/**
 * Prefix a relative ParamField schema (e.g. a list item's child field) with an
 * item-scoped path such as "cutouts.items.0". Nested list `item` templates remain
 * relative so deeper lists prefix themselves when rendered.
 */
export function prefixFieldPaths(field: ParamField, prefix: string): ParamField {
	const nextPath = field.path ? `${prefix}.${field.path}` : prefix;
	return {
		...field,
		path: nextPath,
		children: field.children?.map((child) => prefixFieldPaths(child, prefix)),
	};
}

/**
 * Fill missing keys inside list-of-dataclass items using each list field's
 * canonical item default so sparse presets always render complete item forms.
 */
export function normalizeParamsWithFields(params: ParamsRecord, fields: ParamField[]): ParamsRecord {
	const out: ParamsRecord = { ...params };
	for (const f of fields) {
		if (DANGEROUS_KEYS.has(f.name)) continue;
		const val = hasOwn(out, f.name) ? out[f.name] : undefined;
		if (f.type === 'group' && f.children && isPlainObject(val)) {
			out[f.name] = normalizeParamsWithFields(val, f.children);
		} else if (
			f.type === 'list'
			&& f.item?.type === 'group'
			&& isPlainObject(f.item.default)
			&& Array.isArray(val)
		) {
			const itemDefaults = f.item.default;
			const itemChildren = f.item.children ?? [];
			const itemNullable = f.item.nullable;
			out[f.name] = val.map((el) => {
				if (el === null && itemNullable) return null;
				const merged = isPlainObject(el) ? mergeWithDefaults(itemDefaults, el) : deepClone(itemDefaults);
				return normalizeParamsWithFields(merged, itemChildren);
			});
		}
	}
	return out;
}

/**
 * Evaluate conditional visibility (`metadata={"when": {...}}`).
 * - Keys containing `.` resolve from root params (e.g. "core.shape").
 * - Bare keys resolve from the current group object first, falling back to root params
 *   (e.g. "style" within a group, or "gridfinity": null checking a top-level nullable group).
 * - Expected value matches by strict equality or array membership.
 */
export function evaluateWhen(
	when: Record<string, unknown> | undefined,
	rootParams: ParamsRecord,
	groupParams: ParamsRecord,
): boolean {
	if (!when) return true;
	for (const [key, expected] of Object.entries(when)) {
		if (DANGEROUS_KEYS.has(key)) continue;
		const actual = key.includes('.')
			? getParamByPath(rootParams, key)
			: hasOwn(groupParams, key)
				? groupParams[key]
				: hasOwn(rootParams, key)
					? rootParams[key]
					: undefined;
		if (Array.isArray(expected)) {
			if (!expected.includes(actual)) return false;
		} else if (actual !== expected) {
			return false;
		}
	}
	return true;
}

/** Whether a field is a linked spec: a choice of preset, whose values are edited only in the spec. */
export function isSpecField(field: ParamField): boolean {
	return field.type === 'group' && field.component_role === 'spec';
}

/** The top-level fields shown together as Core Parameters, and the groups that get a section each. */
export function splitFields(fields: ParamField[]): {
	coreFields: ParamField[];
	nestedGroups: ParamField[];
} {
	const coreFields: ParamField[] = [];
	const nestedGroups: ParamField[] = [];
	for (const f of fields) {
		if (f.type === 'group' && !isSpecField(f)) {
			nestedGroups.push(f);
		} else {
			coreFields.push(f);
		}
	}
	return { coreFields, nestedGroups };
}

export function stepNumber(
	current: number | null,
	direction: -1 | 1,
	step: number,
	isInt: boolean,
	min?: number,
	max?: number,
): number {
	const effectiveStep = Number.isFinite(step) && step > 0 ? step : isInt ? 1 : 0.1;
	let next: number;
	if (current === null || !Number.isFinite(current)) {
		if (min !== undefined) {
			next = min;
		} else {
			next = direction > 0 ? effectiveStep : 0;
		}
	} else {
		next = current + direction * effectiveStep;
	}

	if (min !== undefined && Number.isFinite(min)) {
		next = Math.max(min, next);
	}
	if (max !== undefined && Number.isFinite(max)) {
		next = Math.min(max, next);
	}

	if (isInt) {
		return Math.round(next);
	}
	const stepStr = String(effectiveStep);
	const decimals = (stepStr.split('.')[1] ?? '').length;
	return decimals > 0 ? Number(next.toFixed(decimals)) : Number(next.toFixed(4));
}
