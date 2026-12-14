/** An sRGB colour as 0-255 channels. */
export type Rgb = readonly [number, number, number];

/** WCAG 2.x minimum contrast for body text, and for icons and other graphics. */
export const TEXT_MIN_CONTRAST = 4.5;
export const ICON_MIN_CONTRAST = 3;

function linearChannel(value: number): number {
	const c = value / 255;
	return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
}

/** WCAG relative luminance of an sRGB colour. */
export function relativeLuminance([r, g, b]: Rgb): number {
	return 0.2126 * linearChannel(r) + 0.7152 * linearChannel(g) + 0.0722 * linearChannel(b);
}

/** WCAG contrast ratio, from 1 (identical) to 21 (black on white), whichever colour is lighter. */
export function contrastRatio(a: Rgb, b: Rgb): number {
	const la = relativeLuminance(a);
	const lb = relativeLuminance(b);
	const [lighter, darker] = la >= lb ? [la, lb] : [lb, la];
	return (lighter + 0.05) / (darker + 0.05);
}

/**
 * The colour `foreground` shows as when painted at `alpha` over an opaque `background`.
 * Blends the sRGB channels directly, as browsers do for opacity and alpha colours.
 */
export function blend(foreground: Rgb, background: Rgb, alpha: number): Rgb {
	const a = Math.min(1, Math.max(0, alpha));
	return [
		foreground[0] * a + background[0] * (1 - a),
		foreground[1] * a + background[1] * (1 - a),
		foreground[2] * a + background[2] * (1 - a),
	];
}
