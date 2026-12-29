import { blend, contrastRatio, type Rgb } from './contrast';
import { parseCssColor, type Rgba } from './cssColor';

/** Theme colours every sample is drawn with. A dev server left running can serve styles without them. */
export const REQUIRED_THEME_VARS = [
	'--color-base-100',
	'--color-base-200',
	'--color-base-300',
	'--color-base-content',
	'--color-primary',
] as const;

/** The required theme variables that have no value on `element`. */
export function missingThemeVars(element: Element): string[] {
	const style = getComputedStyle(element);
	return REQUIRED_THEME_VARS.filter((name) => !style.getPropertyValue(name).trim());
}

/** The opaque colour the element's own and ancestors' backgrounds add up to, up to `root`; null if one cannot be read. */
function backgroundBehind(element: Element, root: Element): Rgb | null {
	const layers: Rgba[] = [];
	for (let node: Element | null = element; node; node = node === root ? null : node.parentElement) {
		const layer = parseCssColor(getComputedStyle(node).backgroundColor);
		if (!layer) return null;
		if (layer.alpha > 0) layers.push(layer);
		if (layer.alpha === 1) break;
	}
	return layers.reduceRight<Rgb>((below, layer) => blend(layer.rgb, below, layer.alpha), [255, 255, 255]);
}

/** Opacity of the element and of every ancestor up to `root`, multiplied, as the browser applies it. */
function opacityUpTo(element: Element, root: Element): number {
	let opacity = 1;
	for (let node: Element | null = element; node; node = node === root ? null : node.parentElement) {
		opacity *= Number(getComputedStyle(node).opacity);
	}
	return opacity;
}

/**
 * WCAG contrast of an element's text (or icon) colour against what is painted behind it, as
 * rendered: its opacity and its ancestors' are applied, and backgrounds are stacked up to the
 * nearest themed container (the one that carries `data-theme`). The colours are parsed from the
 * computed style strings, which browsers serialise differently (oklch, oklab, rgb, color(srgb)).
 * Returns null when a colour is in a form `parseCssColor` does not read, rather than guessing.
 */
export function measureElementContrast(element: Element): number | null {
	const root = element.closest('[data-theme]') ?? document.documentElement;
	const background = backgroundBehind(element, root);
	const text = parseCssColor(getComputedStyle(element).color);
	if (!background || !text) return null;
	const shown = blend(text.rgb, background, text.alpha * opacityUpTo(element, root));
	return contrastRatio(shown, background);
}
