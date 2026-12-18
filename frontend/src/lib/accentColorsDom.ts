import { ACCENT_ROLES, accentVariables, rgbToHex, type AccentColors, type AccentRole } from './accentColors';
import type { Rgb } from './contrast';
import { parseCssColor } from './cssColor';

/** Read by public/theme-init.js, so a theme's own accents never flash before the user's. */
const ACCENT_STORAGE_KEY = 'slidercad-accent-variables';

/** Every variable the user's colours can set. */
const ACCENT_VARIABLES = [
	...ACCENT_ROLES.map((role) => `--color-${role}`),
	...ACCENT_ROLES.map((role) => `--color-${role}-content`),
	...ACCENT_ROLES.map((role) => `--${role}-text-color`),
	'--brand-color',
];

/** Reads colour variables as `theme` itself sets them, whatever overrides the page has. */
function readThemeColors(theme: string, names: readonly string[]): (Rgb | null)[] {
	const probe = document.createElement('div');
	probe.dataset.theme = theme;
	probe.hidden = true;
	document.body.append(probe);
	const style = getComputedStyle(probe);
	const colors = names.map((name) => parseCssColor(style.getPropertyValue(name).trim())?.rgb ?? null);
	probe.remove();
	return colors;
}

export function themeAccentDefaults(theme: string): Record<AccentRole, string> {
	const defaults = { primary: '', secondary: '', accent: '' };
	readThemeColors(
		theme,
		ACCENT_ROLES.map((role) => `--color-${role}`),
	).forEach((rgb, i) => {
		if (rgb) defaults[ACCENT_ROLES[i]] = rgbToHex(rgb);
	});
	return defaults;
}

/** Puts the user's colours for `theme` on the page, replacing any applied before. */
export function applyAccentColors(theme: string, colors: AccentColors): void {
	const panes = readThemeColors(theme, ['--color-base-100', '--color-base-200', '--color-base-300']);
	const variables = accentVariables(
		colors,
		panes.filter((pane): pane is Rgb => pane !== null),
	);
	// The logo is SliderCAD's, not the theme's, so it keeps the blue it has without the user's colours.
	if (variables['--color-primary']) variables['--brand-color'] = themeAccentDefaults(theme).primary;
	const { style } = document.documentElement;
	for (const name of ACCENT_VARIABLES) {
		if (variables[name]) style.setProperty(name, variables[name]);
		else style.removeProperty(name);
	}
	try {
		localStorage.setItem(ACCENT_STORAGE_KEY, JSON.stringify(variables));
	} catch {
		// ignore storage errors
	}
}
