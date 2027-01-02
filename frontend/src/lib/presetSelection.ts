import { isPlainObject } from './params';
import type { Preset, PresetSummary } from './types';

/** The key of the preset made of the code's field values. A spec has none. */
export const BASE_PRESET_KEY = 'base';
export const BASE_DEFAULT_LABEL = 'Base';
export const BASE_DEFAULT_DESCRIPTION = 'Parameters defined in the model script';

/** Whether `label` is a user/author-supplied Base label rather than empty or the default "Base". */
export function isCustomBaseLabel(label: string): boolean {
	const trimmed = label.trim();
	return trimmed !== '' && trimmed.toLowerCase() !== BASE_DEFAULT_LABEL.toLowerCase();
}

/** Description to display for a preset, supplying the Base fallback only when Base is uncustomized. */
export function presetDisplayDescription(preset: Pick<PresetSummary, 'key' | 'label' | 'description'>): string {
	const desc = preset.description?.trim();
	if (desc) return preset.description!;
	if (preset.key === BASE_PRESET_KEY && !isCustomBaseLabel(preset.label)) {
		return BASE_DEFAULT_DESCRIPTION;
	}
	return '';
}

/** Whether Base carries any custom display metadata (label, description, or tags). */
export function hasCustomBaseMeta(preset: Pick<PresetSummary, 'label' | 'description' | 'tags'>): boolean {
	return (
		isCustomBaseLabel(preset.label)
		|| Boolean(preset.description?.trim())
		|| Boolean(preset.tags && preset.tags.length > 0)
	);
}

/**
 * The preset a model opens on: its preferred preset when it exists and is usable, else Base. A spec has no
 * Base, so it falls back to the first preset in its catalog.
 */
export function openingPresetKey(presets: Preset[], preferredKey: string, hasBase: boolean): string {
	if (preferredKey && presets.some((p) => p.key === preferredKey && !p.error)) return preferredKey;
	if (hasBase) return BASE_PRESET_KEY;
	return (presets.find((p) => !p.error) ?? presets[0])?.key ?? BASE_PRESET_KEY;
}

/**
 * How many values a user preset changes in the library or base preset below it: each changed
 * field, and each component group whose preset it picks differently.
 */
export function userLayerChangeCount(layer: Preset['user_layer']): number {
	if (!layer) return 0;
	const countFields = (values: unknown): number =>
		isPlainObject(values) ? Object.values(values).reduce<number>((n, v) => n + countFields(v), 0) : 1;
	return (
		(layer.params ? countFields(layer.params) : 0)
		+ Object.keys(layer.component_presets ?? {}).length
		+ Object.keys(layer.links ?? {}).length
	);
}

/** "3 values", for messages about a user preset's changes. */
export function describeUserLayerChanges(layer: Preset['user_layer']): string {
	const count = userLayerChangeCount(layer);
	return `${count} ${count === 1 ? 'value' : 'values'}`;
}

export interface PartitionedPresets {
	compatible: Preset[];
	incompatible: Preset[];
}

/**
 * Split presets into selectable ones first and unavailable ones second, preserving each group's
 * original order. A preset in `unavailable` lands in `incompatible`; everything else stays in
 * `compatible` (including the selected preset, which callers omit from `unavailable`).
 */
export function partitionPresets(presets: Preset[], unavailable: Record<string, string>): PartitionedPresets {
	const compatible: Preset[] = [];
	const incompatible: Preset[] = [];
	for (const preset of presets) {
		if (preset.key in unavailable) {
			incompatible.push(preset);
		} else {
			compatible.push(preset);
		}
	}
	return { compatible, incompatible };
}

/** A changed variable affects verification but creates no saved layer to revert. */
export function presetChanges(preset: Pick<Preset | PresetSummary, 'user_layer' | 'variable_overrides'>) {
	const variables = [...new Set(Object.values(preset.variable_overrides ?? {}))];
	const layer = preset.user_layer;
	const changes = typeof layer === 'object' ? describeUserLayerChanges(layer) : '';
	const title = variables.length
		? `Changed by your ${variables.length === 1 ? 'variable' : 'variables'} ${variables.join(', ')}${changes ? ' and ' + changes : ''}`
		: 'Library preset has user modifications' + (changes ? ' (' + changes + ')' : '');
	return { changed: Boolean(layer || variables.length), variables, title };
}
