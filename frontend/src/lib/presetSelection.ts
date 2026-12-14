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
