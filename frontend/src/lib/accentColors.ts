import { blend, contrastRatio, TEXT_MIN_CONTRAST, type Rgb } from './contrast';

/**
 * A user's own primary, secondary and accent colours for a theme. They pick one fill for each; the
 * text drawn on it, and the shade used when the colour itself is text, are worked out so that any
 * choice stays readable.
 */
export const ACCENT_ROLES = ['primary', 'secondary', 'accent'] as const;
export type AccentRole = (typeof ACCENT_ROLES)[number];

/** `#rrggbb` by role. A role left out uses the theme's own colour. */
export type AccentColors = Partial<Record<AccentRole, string>>;

/** Hue in degrees, saturation and lightness in percent. */
export type Hsl = readonly [number, number, number];

const WHITE: Rgb = [255, 255, 255];
const BLACK: Rgb = [0, 0, 0];
/** The strongest wash of a colour that text in that colour sits on: a soft badge in the Light theme. */
const SOFT_WASH = 0.18;
const SHADE_STEP = 0.02;

/** Reads `#rrggbb` or `#rgb`, with or without the #, as lowercase `#rrggbb`; null if it is neither. */
export function normalizeHex(text: string): string | null {
	const digits = text.trim().replace(/^#/, '').toLowerCase();
	if (/^[0-9a-f]{6}$/.test(digits)) return `#${digits}`;
	if (/^[0-9a-f]{3}$/.test(digits)) return `#${digits.replace(/./g, '$&$&')}`;
	return null;
}

export function hexToRgb(hex: string): Rgb | null {
	const normal = normalizeHex(hex);
	if (!normal) return null;
	const channel = (start: number) => parseInt(normal.slice(start, start + 2), 16);
	return [channel(1), channel(3), channel(5)];
}

export function rgbToHex(rgb: Rgb): string {
	return `#${rgb
		.map((c) =>
			Math.round(Math.min(255, Math.max(0, c)))
				.toString(16)
				.padStart(2, '0'),
		)
		.join('')}`;
}

export function rgbToHsl(rgb: Rgb): Hsl {
	const [r, g, b] = rgb.map((c) => c / 255);
	const max = Math.max(r, g, b);
	const min = Math.min(r, g, b);
	const chroma = max - min;
	const lightness = (max + min) / 2;
	if (chroma === 0) return [0, 0, lightness * 100];
	const saturation = chroma / (1 - Math.abs(2 * lightness - 1));
	const sextant = max === r ? ((g - b) / chroma + 6) % 6 : max === g ? (b - r) / chroma + 2 : (r - g) / chroma + 4;
	return [sextant * 60, saturation * 100, lightness * 100];
}

export function hslToRgb([hue, saturation, lightness]: Hsl): Rgb {
	const s = saturation / 100;
	const l = lightness / 100;
	const channel = (n: number) => {
		const k = (n + hue / 30) % 12;
		return 255 * (l - s * Math.min(l, 1 - l) * Math.max(-1, Math.min(k - 3, 9 - k, 1)));
	};
	return [channel(0), channel(8), channel(4)];
}

function lowestContrast(color: Rgb, backgrounds: Rgb[]): number {
	return Math.min(...backgrounds.map((background) => contrastRatio(color, background)));
}

/** Black or white, whichever reads better on `fill`. */
export function textOnFill(fill: Rgb): Rgb {
	return contrastRatio(BLACK, fill) >= contrastRatio(WHITE, fill) ? BLACK : WHITE;
}

/** `fill`, moved toward black or white only as far as it takes to read as text on the theme's panes. */
export function fillAsText(fill: Rgb, panes: Rgb[]): Rgb {
	const backgrounds = [...panes, ...panes.map((pane) => blend(fill, pane, SOFT_WASH))];
	const target = lowestContrast(WHITE, panes) >= lowestContrast(BLACK, panes) ? WHITE : BLACK;
	for (let strength = 0; strength < 1; strength += SHADE_STEP) {
		const shade = blend(target, fill, strength);
		if (lowestContrast(shade, backgrounds) >= TEXT_MIN_CONTRAST) return shade;
	}
	return target;
}

/** The CSS variables that put `colors` in place of the theme's own. `panes` are the theme's base colours. */
export function accentVariables(colors: AccentColors, panes: Rgb[]): Record<string, string> {
	const variables: Record<string, string> = {};
	for (const role of ACCENT_ROLES) {
		const fill = hexToRgb(colors[role] ?? '');
		if (!fill) continue;
		variables[`--color-${role}`] = rgbToHex(fill);
		variables[`--color-${role}-content`] = rgbToHex(textOnFill(fill));
		variables[`--${role}-text-color`] = rgbToHex(fillAsText(fill, panes));
	}
	return variables;
}
