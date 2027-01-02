import { evaluateNumericInput, isLengthUnit } from './numberInput';
import { componentPreset, applyBindings, getParamByPath, isSpecField, paramsEqual, setParamByPath } from './params';
import type { ParamField, ParamsRecord, ComponentPresetBundle, VariableEdit, VariableEntry } from './types';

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

/** Whether a parameter field can be linked to a variable. */
export function isLinkableField(
	field: ParamField,
	opts: { inSpec?: boolean; inList?: boolean; boundPaths?: ReadonlySet<string> } = {},
): boolean {
	if (field.type !== 'float' && field.type !== 'int') return false;
	if (field.hidden || opts.inSpec || opts.inList) return false;
	return !opts.boundPaths?.has(field.path);
}

/** Collects the numeric fields a user can link. */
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

/** A component preset's links are already relative to the open model's library. */
export function componentPresetLinks(
	field: ParamField,
	key: string,
	components: Record<string, ComponentPresetBundle>,
): Record<string, string> {
	const picked = componentPreset(components[field.component_id ?? ''], key);
	if (!picked?.resolved_links) return {};
	const paths = collectLinkableFieldPaths([field]);
	const links: Record<string, string> = {};
	for (const [relative, link] of Object.entries(picked.resolved_links)) {
		const path = field.path + '.' + relative;
		if (paths.has(path) && getParamByPath(field.pinned_params ?? {}, relative) === undefined) links[path] = link;
	}
	return links;
}

export function splitLink(libraryId: string, link: string) {
	const i = link.indexOf('/');
	return i < 0 ? { libraryId, name: link } : { libraryId: link.slice(0, i), name: link.slice(i + 1) };
}

export function formatLink(modelLibrary: string, libraryId: string, name: string) {
	return modelLibrary === libraryId ? name : libraryId + '/' + name;
}

type Definition = Pick<VariableEntry, 'scope' | 'library_id' | 'name'>;

export function sameVariable(a: Definition | undefined, b: Definition) {
	return a?.scope === b.scope && a.library_id === b.library_id && a.name === b.name;
}

/** Index the definitions once. An inherited link resolves in the component's library. */
export class VariableCatalog {
	private readonly definitions = new Map<string, VariableEntry>();
	constructor(private readonly entries: readonly VariableEntry[]) {
		for (const entry of entries) this.definitions.set(this.key(entry), entry);
	}
	private key(entry: Definition) {
		return entry.scope + '/' + entry.library_id + '/' + entry.name;
	}
	find(target: Definition) {
		return this.definitions.get(this.key(target));
	}
	own(libraryId: string, name: string) {
		return this.find({ scope: 'library', library_id: libraryId, name });
	}
	resolve(libraryId: string, name: string) {
		return (
			this.find({ scope: 'user_library', library_id: libraryId, name })
			?? this.find({ scope: 'global', library_id: '', name })
			?? this.own(libraryId, name)
		);
	}
	forLibrary(id: string) {
		const catalog = this;
		const get = (link: string) => {
			const { libraryId, name } = splitLink(id, link);
			return this.resolve(libraryId, name);
		};
		const own = (link: string) => {
			const { libraryId, name } = splitLink(id, link);
			return this.own(libraryId, name);
		};
		const overridden = (link: string) => {
			const library = own(link);
			return library && library.value !== get(link)?.value ? library : undefined;
		};
		return {
			id,
			get,
			own,
			overridden,
			get choices() {
				return catalog.entries.filter(
					(v) =>
						(v.library_id === id || v.scope === 'global') && sameVariable(catalog.resolve(id, v.name), v),
				);
			},
		};
	}
}
export type ModelVariables = ReturnType<VariableCatalog['forLibrary']>;

/** Only unsaved links need a local rewrite. Saved ones come back in the refreshed preset. */
export function rewriteLinks(
	links: Record<string, string>,
	modelLibrary: string,
	edit: VariableEdit,
	before: VariableCatalog,
	after: VariableCatalog,
) {
	const updated = { ...links };
	if (edit.action !== 'rename' && edit.action !== 'delete') return updated;
	for (const [path, link] of Object.entries(links)) {
		const { libraryId, name } = splitLink(modelLibrary, link);
		if (name !== edit.name || (edit.library_id && edit.library_id !== libraryId)) continue;
		const owner = before.resolve(libraryId, name);
		if (edit.action === 'delete') {
			if (!after.resolve(libraryId, name)) delete updated[path];
		} else if (sameVariable(owner, edit) || (edit.scope === 'library' && owner?.scope === 'user_library')) {
			updated[path] = formatLink(modelLibrary, libraryId, edit.new_name);
		}
	}
	return updated;
}

/**
 * Applies resolved variable values to linked fields in `params`, reporting missing or
 * incompatible variables in `errors`, then re-runs `applyBindings` so bound fields follow.
 */
export function applyVariableValuesToParams(
	params: ParamsRecord,
	links: Record<string, string>,
	variables: Pick<ModelVariables, 'get'>,
	fields: ParamField[],
): { params: ParamsRecord; changed: boolean; errors: Record<string, string> } {
	let next = params;
	const errors: Record<string, string> = {};

	for (const [path, varName] of Object.entries(links)) {
		const variable = variables.get(varName);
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

export type VariableAction = 'create' | 'update' | 'rename' | 'delete' | 'override' | 'revert' | 'promote';

export const READ_ONLY_VARIABLES = 'This library is read-only. Only your personal variables can change.';

export function variableGroups(entries: VariableEntry[], libraryId: string, query: string) {
	const filter = query.trim().toLowerCase();
	return [
		{ scope: 'library', label: 'In the library' },
		{ scope: 'user_library', label: 'Yours for this library' },
		{ scope: 'global', label: 'Yours for all libraries' },
	]
		.map((group) => ({
			...group,
			entries: entries.filter(
				(v) =>
					v.scope === group.scope
					&& (!v.library_id || v.library_id === libraryId)
					&& [v.name, v.description, v.unit].some((text) => text?.toLowerCase().includes(filter)),
			),
		}))
		.filter((group) => group.entries.length);
}

/** Validate integer fields against the value they would actually see, including unsaved links. */
export function liveEditConflict(
	edit: VariableEdit,
	entries: VariableEntry[],
	id: string,
	links: Record<string, string>,
	fields: ParamField[],
) {
	if (edit.action !== 'create' && edit.action !== 'update') return null;
	const projected = new VariableCatalog([...entries, { ...edit, used_by: [] }]).forLibrary(id);
	for (const link of new Set(Object.values(links))) {
		if (sameVariable(projected.get(link), edit)) {
			const error = findLiveIntConflicts(link, edit.value, links, fields);
			if (error) return error;
		}
	}
	return null;
}

/** Only local names can be added. Inherited foreign links stay on their component. */
export function personalVariables(links: Record<string, string>, variables: ModelVariables): VariableEntry[] {
	const result: VariableEntry[] = [];
	for (const link of new Set(Object.values(links))) {
		const entry = variables.get(link);
		if (entry && splitLink(variables.id, link).libraryId === variables.id && !variables.own(link))
			result.push(entry);
	}
	return result;
}

/** What a library recipient sees after a save. Personal-only links stay in the user file. */
export function libraryValues(
	params: ParamsRecord,
	links: Record<string, string>,
	variables: ModelVariables,
	add: string[] = [],
	groupPath = '',
) {
	const shared: Record<string, string> = {};
	for (const [path, link] of Object.entries(links)) {
		const entry = variables.own(link) ?? (add.includes(link) ? variables.get(link) : undefined);
		if (!entry) continue;
		shared[path] = link;
		params = setParamByPath(params, groupPath ? path.slice(groupPath.length + 1) : path, entry.value);
	}
	return { params, links: shared };
}

export function variableEdit({
	action,
	entry,
	libraryId: library_id,
	scope,
	name,
	value,
	unit,
	description,
	isInt,
}: {
	action: VariableAction;
	entry?: VariableEntry;
	libraryId: string;
	scope: string;
	name: string;
	value: string;
	unit: string;
	description: string;
	isInt: boolean;
}): VariableEdit {
	const target = { scope, library_id: scope === 'global' ? '' : library_id, name: entry?.name ?? name.trim() };
	if (action === 'delete' || action === 'revert') return { ...target, action: 'delete' };
	if (action === 'promote') return { ...target, action, library_id };
	const problem = validateVariableName(name);
	if (problem) throw new Error(problem);
	if (action === 'rename') return { ...target, action, new_name: name.trim() };
	const number = evaluateNumericInput(value, { isInt, allowLengthUnits: isLengthUnit(unit) });
	if (!number.ok) throw new Error(number.error);
	return {
		...target,
		action: action === 'update' ? 'update' : 'create',
		...(action === 'override' ? { scope: 'user_library' } : {}),
		value: number.value,
		unit: unit.trim(),
		description: description.trim(),
	};
}
