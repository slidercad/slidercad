import type { Preset } from './types';

/** The key of the preset made of the code's field values. A spec has none. */
export const BASE_PRESET_KEY = 'base';

/**
 * The preset a model opens on: its preferred preset when it exists and is usable, else Base. A spec has no
 * Base, so it falls back to the first preset in its catalog.
 */
export function openingPresetKey(presets: Preset[], preferredKey: string, hasBase: boolean): string {
	if (preferredKey && presets.some((p) => p.key === preferredKey && !p.error)) return preferredKey;
	if (hasBase) return BASE_PRESET_KEY;
	return (presets.find((p) => !p.error) ?? presets[0])?.key ?? BASE_PRESET_KEY;
}
