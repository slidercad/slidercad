export const DEFAULT_THEME = 'slider';

/** Themes drawn in light colours: they put three-cad-viewer in its light mode. */
export const LIGHT_THEMES = new Set(['slider-light', 'slider-light-gray']);

export const THEME_OPTIONS: ReadonlyArray<{ id: string; label: string }> = [
	{ id: 'slider', label: 'Slider' },
	{ id: 'slider-dark-gray', label: 'Slider Dark Gray' },
	{ id: 'slider-light-gray', label: 'Slider Light Gray' },
	{ id: 'slider-light', label: 'Slider Light' },
];

const KNOWN_THEMES = new Set(THEME_OPTIONS.map((option) => option.id));

/** A saved theme we no longer ship (a removed daisyUI theme, a typo) falls back to the default. */
export function normalizeTheme(theme: string | null | undefined): string {
	return theme && KNOWN_THEMES.has(theme) ? theme : DEFAULT_THEME;
}
