import { evaluateWhen, isSpecField } from './params';
import type {
	ComponentPresetBundle,
	DynamicFieldState,
	DynamicKey,
	ParamCallout,
	ParamField,
	ParamsRecord,
	Preset,
} from './types';

/** What the model said about each field, by field path. */
export type DynamicState = Record<string, DynamicFieldState>;

export interface Bounds {
	min?: number;
	max?: number;
}

/**
 * The fields of `fields`, and of the groups inside them. List items are not searched, nor a linked
 * spec's fields: only the spec edits them, so the worker never evaluates their functions here.
 */
function walkFields(fields: ParamField[], visit: (field: ParamField) => void): void {
	for (const field of fields) {
		visit(field);
		if (field.children && !isSpecField(field)) walkFields(field.children, visit);
	}
}

function declaresDynamic(field: ParamField, key: DynamicKey): boolean {
	return field.dynamic?.includes(key) ?? false;
}

/** Whether any field lets the model decide its limits, visibility, presets or callout. */
export function hasDynamicFields(fields: ParamField[]): boolean {
	let found = false;
	walkFields(fields, (field) => {
		if (field.dynamic && field.dynamic.length > 0) found = true;
	});
	return found;
}

/**
 * The bounds a control offers: a static bound from the field, a dynamic one from the model's
 * answer (unset until it arrives or when it failed). Integer fields round a dynamic max down and
 * a dynamic min up, so the control never offers a value the model's bound excludes.
 */
export function effectiveBounds(field: ParamField, state: DynamicFieldState | undefined): Bounds {
	const isInt = field.type === 'int';
	const bounds: Bounds = {};
	const min = declaresDynamic(field, 'min') ? state?.min : field.min;
	const max = declaresDynamic(field, 'max') ? state?.max : field.max;
	if (min !== undefined) bounds.min = declaresDynamic(field, 'min') && isInt ? Math.ceil(min) : min;
	if (max !== undefined) bounds.max = declaresDynamic(field, 'max') && isInt ? Math.floor(max) : max;
	return bounds;
}

/**
 * Bounds that never exclude `value`: a value already past a limit stays reachable by the
 * slider and stepper, which still cannot move further past it.
 */
export function widenToValue(bounds: Bounds, value: number | null): Bounds {
	if (value === null || !Number.isFinite(value)) return bounds;
	const widened: Bounds = { ...bounds };
	if (widened.min !== undefined) widened.min = Math.min(widened.min, value);
	if (widened.max !== undefined) widened.max = Math.max(widened.max, value);
	return widened;
}

/** The one visibility rule: the model's answer for a dynamic `when`, else the static condition. */
export function isFieldShown(
	field: ParamField,
	state: DynamicFieldState | undefined,
	rootParams: ParamsRecord,
	groupParams: ParamsRecord,
): boolean {
	if (declaresDynamic(field, 'when')) return state?.when !== false;
	return evaluateWhen(field.when, rootParams, groupParams);
}

/** The callout to show: the model's answer for a dynamic one, else the fixed one. Null when there is no text. */
export function effectiveCallout(field: ParamField, state: DynamicFieldState | undefined): ParamCallout | null {
	const callout = declaresDynamic(field, 'callout') ? state?.callout : field.callout;
	return callout?.text.trim() ? callout : null;
}

function formatLimit(value: number, unit?: string): string {
	const text = String(Number(value.toFixed(4)));
	return unit ? `${text} ${unit}` : text;
}

/** Whether they differ by no more than the rounding of a limit that a function works out. */
function isNoise(value: number, limit: number): boolean {
	return Math.abs(value - limit) <= 1e-9 * Math.max(1, Math.abs(value), Math.abs(limit));
}

/** A warning when the value is past a limit, fixed or the model's, since values are never rewritten. */
export function limitNotice(field: ParamField, bounds: Bounds, value: number | null): string | null {
	if (value === null || !Number.isFinite(value)) return null;
	if (bounds.max !== undefined && value > bounds.max && !isNoise(value, bounds.max)) {
		return `Above the set max of ${formatLimit(bounds.max, field.unit)}`;
	}
	if (bounds.min !== undefined && value < bounds.min && !isNoise(value, bounds.min)) {
		return `Below the set min of ${formatLimit(bounds.min, field.unit)}`;
	}
	return null;
}

const ERROR_LEADS: Record<DynamicKey, string> = {
	min: 'Could not work out the limit',
	max: 'Could not work out the limit',
	when: 'Could not work out whether to show this',
	compatible: 'Could not check which presets fit',
	preset: 'Auto could not pick a preset',
	callout: 'Could not work out the callout',
};

/** One line for each function of the field that could not be evaluated. */
export function dynamicErrorNotices(state: DynamicFieldState | undefined): string[] {
	if (!state?.errors) return [];
	return (Object.keys(ERROR_LEADS) as DynamicKey[])
		.filter((key) => state.errors?.[key] !== undefined)
		.map((key) => `${ERROR_LEADS[key]}: ${state.errors?.[key]}`);
}

/** The spec presets the model rules out, leaving out the selected one so it still shows as chosen. */
export function unavailablePresets(state: DynamicFieldState | undefined, selectedKey: string): Record<string, string> {
	const out: Record<string, string> = {};
	for (const [key, reason] of Object.entries(state?.compatible ?? {})) {
		if (key !== selectedKey) out[key] = reason;
	}
	return out;
}

/** The warning under a spec picker whose selected preset does not fit. */
export function selectedPresetMismatch(
	state: DynamicFieldState | undefined,
	selectedKey: string,
	selectedLabel: string,
): string | null {
	const compatible = state?.compatible;
	if (!compatible || !(selectedKey in compatible)) return null;
	const reason = compatible[selectedKey];
	return reason ? `${selectedLabel} does not fit: ${reason}` : `${selectedLabel} does not fit these settings`;
}

/**
 * The candidates the model's `compatible` functions judge: for every spec group that declares one,
 * each usable preset of the spec with its complete values.
 */
export function buildSpecPresets(
	fields: ParamField[],
	components: Record<string, ComponentPresetBundle>,
): Record<string, Record<string, ParamsRecord>> {
	const out: Record<string, Record<string, ParamsRecord>> = {};
	walkFields(fields, (field) => {
		if (!(declaresDynamic(field, 'compatible') || isAutoSpec(field)) || !field.component_id) return;
		const candidates: Record<string, ParamsRecord> = {};
		for (const preset of components[field.component_id]?.presets ?? []) {
			if (preset.error) continue;
			candidates[preset.key] = preset.resolved_params ?? preset.params;
		}
		out[field.path] = candidates;
	});
	return out;
}

/** The picker key of the Auto entry; a real preset key never has this form. */
export const AUTO_PRESET_KEY = '(auto)';

/** An optional spec whose `preset` is a function: `None` means Auto, not off. */
export function isAutoSpec(field: ParamField): boolean {
	return field.type === 'group' && field.component_role === 'spec' && declaresDynamic(field, 'preset');
}

/** The picker key that stands for the group's value: Auto while it is null, else its chosen preset. */
export function activePickerKey(field: ParamField, value: unknown, selectedKey: string): string {
	if (!isAutoSpec(field)) return selectedKey;
	return value === null || value === undefined ? AUTO_PRESET_KEY : selectedKey;
}

/** The label of the Auto entry: `Auto (M5)`, or `Auto` while the model has not answered. */
function autoPresetLabel(state: DynamicFieldState | undefined, presets: Preset[]): string {
	const chosen = presets.find((p) => p.key === state?.preset);
	return chosen ? `Auto (${chosen.label})` : 'Auto';
}

/** The presets a picker lists: an Auto spec gets its Auto entry first. */
export function pickerPresets(field: ParamField, state: DynamicFieldState | undefined, presets: Preset[]): Preset[] {
	if (!isAutoSpec(field)) return presets;
	const auto: Preset = {
		key: AUTO_PRESET_KEY,
		label: autoPresetLabel(state, presets),
		description: 'The model chooses the preset from the other values',
		source: 'auto',
		params: {},
	};
	return [auto, ...presets];
}

/** Warnings about what Auto stands for: a preset the spec does not have, or one that does not fit. */
export function autoPresetWarnings(
	field: ParamField,
	state: DynamicFieldState | undefined,
	presets: Preset[],
	selectedPickerKey: string,
): string[] {
	if (!isAutoSpec(field) || selectedPickerKey !== AUTO_PRESET_KEY || state?.preset === undefined) return [];
	const chosen = presets.find((p) => p.key === state.preset);
	if (!chosen)
		return [`${ERROR_LEADS.preset}: "${state.preset}" is not a preset of ${field.component_name || field.label}`];
	const mismatch = selectedPresetMismatch(state, chosen.key, autoPresetLabel(state, presets));
	return mismatch ? [mismatch] : [];
}
