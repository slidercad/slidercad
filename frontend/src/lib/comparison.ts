/**
 * What comparing a model with the last commit comes down to: which values its old version is built with, and
 * how the two share the 3D view. Pure functions; comparisonState.svelte.ts holds the state.
 */

import { hexToRgb } from './accentColors';
import { applyBindings, unsavedEdits, withEdits, type ModelValues } from './params';
import { RESOLVE_CONFLICT_FIRST } from './sourceControl';
import type {
	GitFileChange,
	ModelDetailResponse,
	ModelInfo,
	ParamsRecord,
	RenderedPart,
	RenderedShapes,
} from './types';

/** `before` is the last commit's version, `now` the current one. */
export type ComparisonMode = 'before' | 'both' | 'now';

/** Clear of the colours the worker gives parts, and of the backgrounds of all themes. The first is the usual one. */
const BEFORE_COLORS = ['#f0269b', '#00d5ff', '#ff7a00'];
const BEFORE_ALPHA = 0.35;

/** Why a model with changed files cannot be compared with the last commit, or '' when it can. */
export function compareBlocked(model: ModelInfo | undefined, changes: GitFileChange[]): string {
	if (changes.some(({ status }) => status === 'conflicted')) return RESOLVE_CONFLICT_FIRST;
	if (!model) return 'There is no model to compare';
	if (model.role === 'spec') return 'A spec has no shape to compare';
	const own = changes.find(({ path }) => path === model.rel_path);
	const cameFromElsewhere = own?.status === 'renamed' && !own.orig_path;
	const isNew = own?.status === 'added' || (own?.status === 'untracked' && !own.moved_from);
	if (isNew || cameFromElsewhere) {
		return 'The last commit does not have this model yet';
	}
	if (model.parse_error) return 'This model does not load, so there is no shape to compare';
	return '';
}

/** The open model as the page has it, for working out what the last commit's version is built with. */
export interface CurrentValues {
	presetKey: string;
	/** Whether that is one of the user's own, which no commit has. */
	isUserPreset: boolean;
	values: ModelValues;
	/** What the preset gives. */
	preset: ModelValues;
	/** What the model gives without a preset. */
	base: ModelValues;
}

/**
 * The values to build the last commit's version with: those of the selected preset as it was then, or the
 * defaults when it did not exist, with the user's unsaved edits on top. So a change to the code or a preset
 * shows, and moving a slider moves both.
 */
export function valuesAtCommit(detail: ModelDetailResponse, current: CurrentValues): ParamsRecord {
	const preset = detail.presets.find(({ key }) => key === current.presetKey) ?? null;
	// A preset the user saved for themselves meanwhile is no change to the model, so its values are edits too.
	const from = !preset && current.isUserPreset ? current.base : current.preset;
	const { params } = withEdits(detail, preset, unsavedEdits(current.values, from));
	return applyBindings(params, detail.fields);
}

function colorDistance(a: string, b: string): number {
	const [from, to] = [hexToRgb(a), hexToRgb(b)];
	return from && to ? Math.hypot(...from.map((value, i) => value - to[i])) : Infinity;
}

/** One colour for the old shape that is not that of a part beside it. */
function beforeColor(parts: RenderedPart[]): string {
	const clearance = (color: string) =>
		Math.min(...parts.map((part) => (part.color ? colorDistance(color, part.color) : Infinity)));
	return BEFORE_COLORS.find((color) => clearance(color) > 100) ?? BEFORE_COLORS[0];
}

/** `name` as the last commit's part, told apart from every name in `taken`, to which it is added. */
function nameBefore(name: string, taken: Set<string>): string {
	let unique = `${name} (last commit)`;
	for (let i = 2; taken.has(unique); i++) unique = `${name} (last commit ${i})`;
	taken.add(unique);
	return unique;
}

/**
 * What the 3D view shows of a model and its last commit's version. Both keep the ID of `now`, as the view
 * takes them for one model whose parts come and go. The reference geometry is the current model's, so
 * without that there is none.
 */
export function shapesToShow(
	now: RenderedShapes,
	referenceIds: string[],
	before: RenderedShapes | null,
	mode: ComparisonMode,
): { shapes: RenderedShapes; referenceIds: string[] } {
	if (!before || mode === 'now') return { shapes: now, referenceIds };
	const current = now.parts ?? [];
	const taken = new Set(current.map(({ name }) => name));
	const old = (before.parts ?? []).map((part) => {
		const name = nameBefore(part.name, taken);
		return { ...part, id: `${now.id}/${name}`, name };
	});
	if (mode === 'before') return { shapes: { ...now, parts: old }, referenceIds: [] };
	const look = { color: beforeColor(current), alpha: BEFORE_ALPHA };
	return { shapes: { ...now, parts: [...current, ...old.map((part) => ({ ...part, ...look }))] }, referenceIds };
}

/** Whether two builds have the same parts at the same places. Their colours and reference geometry do not count. */
export function isSameShape(now: RenderedShapes, referenceIds: string[], before: RenderedShapes): boolean {
	const describe = (parts: RenderedPart[] = []) =>
		JSON.stringify(parts.map(({ name, mesh, loc }) => JSON.stringify([name, mesh, loc])).sort());
	const references = new Set(referenceIds);
	return describe(now.parts?.filter(({ id }) => !references.has(id))) === describe(before.parts);
}
