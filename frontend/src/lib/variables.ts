import { applyBindings, getParamByPath, isPlainObject, isSpecField, paramsEqual, setParamByPath } from './params';
import type { ParamField, ParamsRecord, Preset, VariableEntry } from './types';

export const VALID_VARIABLE_NAME_RE = /^[A-Za-z_][A-Za-z0-9_]*$/;
export const MAX_VARIABLE_NAME_LENGTH = 64;

export type VariableLinkParseResult =
	{ isLink: false } | { isLink: true; ok: true; name: string } | { isLink: true; ok: false; error: string };

/** Returns an error message when `raw` is not a valid variable identifier, or null when valid. */
export function validateVariableName(raw: string): string | null {
	const name = raw.trim();
	if (!name) return 'Variable name is required';
	if (name.length > MAX_VARIABLE_NAME_LENGTH) {
		return `Variable name must be at most ${MAX_VARIABLE_NAME_LENGTH} characters`;
	}
	if (!VALID_VARIABLE_NAME_RE.test(name)) {
		return 'Use letters, numbers, and underscores, starting with a letter or underscore';
	}
	return null;
}

/** Parses `=var_name` syntax typed into a number box. */
export function parseVariableLinkInput(raw: string): VariableLinkParseResult {
	const trimmed = raw.trimStart();
	if (!trimmed.startsWith('=')) return { isLink: false };
	const name = trimmed.slice(1).trim();
	if (!name) return { isLink: true, ok: false, error: 'Enter a variable name after =' };
	const err = validateVariableName(name);
	if (err) return { isLink: true, ok: false, error: err };
	return { isLink: true, ok: true, name };
}

/** Returns an error message when `variable` cannot populate `field` (e.g. fractional value on an int field). */
export function isVariableCompatibleWithField(
	variable: Pick<VariableEntry, 'name' | 'value'>,
	field: Pick<ParamField, 'type'>,
): string | null {
	if (field.type === 'int' && !Number.isInteger(variable.value)) {
		return `Variable "${variable.name}" (${variable.value}) is not a whole number`;
	}
	return null;
}

/** Finds a field schema by its dotted path (excluding list item templates). */
export function findFieldByPath(fields: ParamField[], path: string): ParamField | null {
	for (const field of fields) {
		if (field.path === path) return field;
		if (field.type === 'group' && field.children) {
			const nested = findFieldByPath(field.children, path);
			if (nested) return nested;
		}
	}
	return null;
}

/** Collects every field path driven by a parent group's `bind=` declaration. */
export function collectBoundFieldPaths(fields: ParamField[]): ReadonlySet<string> {
	const bound = new Set<string>();
	const walk = (list: ParamField[]) => {
		for (const field of list) {
			if (field.type !== 'group') continue;
			for (const target of Object.keys(field.bind ?? {})) {
				bound.add(`${field.path}.${target}`);
			}
			if (field.children) walk(field.children);
		}
	};
	walk(fields);
	return bound;
}

/** Whether a parameter field can be linked to a user variable. */
export function isLinkableField(
	field: ParamField,
	opts: { inSpec?: boolean; inList?: boolean; boundPaths?: ReadonlySet<string> } = {},
): boolean {
	if (field.type !== 'float' && field.type !== 'int') return false;
	if (field.hidden || opts.inSpec || opts.inList) return false;
	return !opts.boundPaths?.has(field.path);
}

/** Maps linkable field paths to their numeric field type (`int` or `float`). */
function collectLinkableFieldPaths(fields: ParamField[]): ReadonlySet<string> {
	const paths = new Set<string>();
	const boundPaths = collectBoundFieldPaths(fields);
	const walk = (list: ParamField[]) => {
		for (const field of list) {
			if (field.hidden) continue;
			if (field.type === 'group') {
				if (isSpecField(field)) continue;
				if (field.children) walk(field.children);
			} else if (isLinkableField(field, { boundPaths })) {
				paths.add(field.path);
			}
		}
	};
	walk(fields);
	return paths;
}

function hasParamPath(root: ParamsRecord, path: string): boolean {
	return getParamByPath(root, path) !== undefined;
}

function ancestorGroupDisabled(root: ParamsRecord, path: string): boolean {
	const parts = path.split('.');
	for (let i = 1; i < parts.length; i++) {
		const prefix = parts.slice(0, i).join('.');
		if (getParamByPath(root, prefix) === null) return true;
	}
	return false;
}

function applyLayerLinks(active: Record<string, string>, rawLinks: Record<string, string> | undefined): void {
	if (!rawLinks) return;
	for (const [rawPath, rawVar] of Object.entries(rawLinks)) {
		const path = rawPath.trim();
		const varName = typeof rawVar === 'string' ? rawVar.trim() : '';
		if (path && varName) active[path] = varName;
	}
}

/**
 * Effective `{ path: varName }` variable links for `preset` after `user_layer` overrides.
 * Mirrors `effective_links` in `python/slidercad/presets.py`.
 */
export function extractPresetLinks(preset: Preset | null | undefined, fields: ParamField[]): Record<string, string> {
	if (!preset) return {};
	const active: Record<string, string> = {};
	applyLayerLinks(active, preset.links);

	const layer = preset.user_layer;
	if (layer) {
		if (layer.params && isPlainObject(layer.params)) {
			for (const path of Object.keys(active)) {
				if (hasParamPath(layer.params, path) || ancestorGroupDisabled(layer.params, path)) {
					delete active[path];
				}
			}
		}
		if (layer.component_presets) {
			const pickedGroups = Object.entries(layer.component_presets)
				.filter(([grp, key]) => grp.trim() !== '' && typeof key === 'string' && key.trim() !== '')
				.map(([grp]) => grp.trim());
			for (const path of Object.keys(active)) {
				if (pickedGroups.some((grp) => path.startsWith(`${grp}.`))) {
					delete active[path];
				}
			}
		}
		applyLayerLinks(active, layer.links);
	}

	const linkable = fields.length > 0 ? collectLinkableFieldPaths(fields) : null;
	const resolved = preset.resolved_params;
	const out: Record<string, string> = {};
	for (const [path, varName] of Object.entries(active)) {
		if (linkable && !linkable.has(path)) continue;
		if (resolved && ancestorGroupDisabled(resolved, path)) continue;
		out[path] = varName;
	}
	return out;
}

/**
 * Applies resolved variable values to linked fields in `params`, reporting missing or
 * incompatible variables in `errors`, then re-runs `applyBindings` so bound fields follow.
 */
export function applyVariableValuesToParams(
	params: ParamsRecord,
	links: Record<string, string>,
	variablesByName: ReadonlyMap<string, VariableEntry>,
	fields: ParamField[],
): { params: ParamsRecord; changed: boolean; errors: Record<string, string> } {
	let next = params;
	const errors: Record<string, string> = {};

	for (const [path, varName] of Object.entries(links)) {
		const variable = variablesByName.get(varName);
		if (!variable) {
			errors[path] = `Unknown variable "${varName}"`;
			continue;
		}
		const field = findFieldByPath(fields, path);
		if (field) {
			const compatErr = isVariableCompatibleWithField(variable, field);
			if (compatErr) {
				errors[path] = compatErr;
				continue;
			}
		}
		const resolvedVal = field?.type === 'int' ? Math.trunc(variable.value) : variable.value;
		if (!paramsEqual(getParamByPath(next, path), resolvedVal)) {
			next = setParamByPath(next, path, resolvedVal);
		}
	}

	next = applyBindings(next, fields);
	return { params: next, changed: !paramsEqual(params, next), errors };
}

/**
 * Checks whether setting `varName` to `newValue` conflicts with any integer field linked
 * to it in the currently open model (including unsaved links).
 */
export function findLiveIntConflicts(
	varName: string,
	newValue: number,
	liveLinks: Record<string, string>,
	fields: ParamField[],
): string | null {
	if (Number.isInteger(newValue)) return null;
	for (const [path, linked] of Object.entries(liveLinks)) {
		if (linked !== varName) continue;
		const field = findFieldByPath(fields, path);
		if (field?.type === 'int') {
			return `Cannot set "${varName}" to ${newValue} because integer field "${field.label}" (${path}) is linked to it`;
		}
	}
	return null;
}

/** Formats a variable's numeric value with its optional unit, e.g. `0.1 mm` or `4`. */
export function formatVariableValue(v: Pick<VariableEntry, 'value' | 'unit'>): string {
	const unit = v.unit?.trim();
	return unit ? `${v.value} ${unit}` : String(v.value);
}

/** Returns `links` without any paths under `groupPath.` (when a group is disabled or its component preset changes). */
export function removeLinksUnderPrefix(links: Record<string, string>, groupPath: string): Record<string, string> {
	const prefix = `${groupPath}.`;
	let removed = false;
	const out: Record<string, string> = {};
	for (const [path, varName] of Object.entries(links)) {
		if (path.startsWith(prefix)) {
			removed = true;
			continue;
		}
		out[path] = varName;
	}
	return removed ? out : links;
}
