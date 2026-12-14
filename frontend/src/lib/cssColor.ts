import type { Rgb } from './contrast';

export interface Rgba {
	/** sRGB, 0-255, not rounded. */
	rgb: Rgb;
	/** 0-1. */
	alpha: number;
}

/** Component that may be `none` (a missing channel, which computes as 0). */
type Component = string;

function number(component: Component): number | null {
	if (component === 'none') return 0;
	const value = Number(component);
	return Number.isFinite(value) ? value : null;
}

/** A number or a percentage, as a fraction of `whole` (`50%` of 1 is 0.5; a bare number is itself). */
function numberOrPercent(component: Component, whole: number): number | null {
	if (component.endsWith('%')) {
		const value = number(component.slice(0, -1));
		return value === null ? null : (value / 100) * whole;
	}
	return number(component);
}

/** A hue in degrees: a bare number, or one with deg, grad, rad or turn. */
function hueDegrees(component: Component): number | null {
	const match = /^(.*?)(deg|grad|rad|turn)?$/.exec(component);
	if (!match) return null;
	const value = number(match[1]);
	if (value === null) return null;
	switch (match[2]) {
		case 'grad':
			return value * 0.9;
		case 'rad':
			return (value * 180) / Math.PI;
		case 'turn':
			return value * 360;
		default:
			return value;
	}
}

function alphaOf(component: Component | undefined): number | null {
	if (component === undefined) return 1;
	const value = numberOrPercent(component, 1);
	return value === null ? null : Math.min(1, Math.max(0, value));
}

function encodeChannel(linear: number): number {
	const c = Math.min(1, Math.max(0, linear));
	return 255 * (c <= 0.0031308 ? 12.92 * c : 1.055 * c ** (1 / 2.4) - 0.055);
}

/** OKLab to sRGB, clamping what falls outside the sRGB gamut. */
function oklabToRgb(l: number, a: number, b: number): Rgb {
	const l_ = (l + 0.3963377774 * a + 0.2158037573 * b) ** 3;
	const m_ = (l - 0.1055613458 * a - 0.0638541728 * b) ** 3;
	const s_ = (l - 0.0894841775 * a - 1.291485548 * b) ** 3;
	return [
		encodeChannel(4.0767416621 * l_ - 3.3077115913 * m_ + 0.2309699292 * s_),
		encodeChannel(-1.2684380046 * l_ + 2.6097574011 * m_ - 0.3413193965 * s_),
		encodeChannel(-0.0041960863 * l_ - 0.7034186147 * m_ + 1.707614701 * s_),
	];
}

/** Splits `name(a b c / alpha)` or `name(a, b, c, alpha)` into its parts, or null if it is not that shape. */
function functionArguments(css: string, name: string): { values: string[]; alpha?: string } | null {
	const match = new RegExp(`^${name}\\((.*)\\)$`, 'i').exec(css.trim());
	if (!match) return null;
	const [colorPart, alphaPart] = match[1].split('/').map((part) => part.trim());
	const tokens = colorPart.split(/[\s,]+/).filter(Boolean);
	if (alphaPart === undefined && colorPart.includes(',') && tokens.length === 4) {
		return { values: tokens.slice(0, 3), alpha: tokens[3] };
	}
	return { values: tokens, alpha: alphaPart };
}

function parseRgbFunction(css: string): Rgba | null {
	const args = functionArguments(css, 'rgba?');
	if (!args || args.values.length !== 3) return null;
	const channels = args.values.map((value) => numberOrPercent(value, 255));
	const alpha = alphaOf(args.alpha);
	if (alpha === null || channels.some((channel) => channel === null)) return null;
	const [r, g, b] = (channels as number[]).map((channel) => Math.min(255, Math.max(0, channel)));
	return { rgb: [r, g, b], alpha };
}

function parseOklab(css: string): Rgba | null {
	const args = functionArguments(css, 'oklab');
	if (!args || args.values.length !== 3) return null;
	const l = numberOrPercent(args.values[0], 1);
	const a = numberOrPercent(args.values[1], 0.4);
	const b = numberOrPercent(args.values[2], 0.4);
	const alpha = alphaOf(args.alpha);
	if (l === null || a === null || b === null || alpha === null) return null;
	return { rgb: oklabToRgb(l, a, b), alpha };
}

function parseOklch(css: string): Rgba | null {
	const args = functionArguments(css, 'oklch');
	if (!args || args.values.length !== 3) return null;
	const l = numberOrPercent(args.values[0], 1);
	const c = numberOrPercent(args.values[1], 0.4);
	const h = hueDegrees(args.values[2]);
	const alpha = alphaOf(args.alpha);
	if (l === null || c === null || h === null || alpha === null) return null;
	const radians = (h * Math.PI) / 180;
	return { rgb: oklabToRgb(l, c * Math.cos(radians), c * Math.sin(radians)), alpha };
}

function parseColorFunction(css: string): Rgba | null {
	const args = functionArguments(css, 'color');
	if (!args || args.values.length !== 4) return null;
	const [space, ...components] = args.values;
	const channels = components.map((component) => numberOrPercent(component, 1));
	const alpha = alphaOf(args.alpha);
	if (alpha === null || channels.some((channel) => channel === null)) return null;
	const [r, g, b] = channels as number[];
	if (space === 'srgb') {
		const channel = (c: number) => Math.min(255, Math.max(0, c * 255));
		return { rgb: [channel(r), channel(g), channel(b)], alpha };
	}
	if (space === 'srgb-linear') {
		return { rgb: [encodeChannel(r), encodeChannel(g), encodeChannel(b)], alpha };
	}
	return null;
}

/**
 * A CSS colour as computed styles serialise it, as sRGB and alpha: rgb()/rgba() (comma or space
 * syntax), oklch(), oklab(), color(srgb ...) and color(srgb-linear ...), alpha after `/` or as a
 * fourth value, numbers or percentages, `none` components, and `transparent`. Returns null for
 * anything else (other colour spaces, keywords, a malformed string), so a caller can report it
 * as unmeasured instead of guessing.
 */
export function parseCssColor(css: string): Rgba | null {
	const text = css.trim().toLowerCase();
	if (text === 'transparent') return { rgb: [0, 0, 0], alpha: 0 };
	return parseRgbFunction(text) ?? parseOklch(text) ?? parseOklab(text) ?? parseColorFunction(text);
}
