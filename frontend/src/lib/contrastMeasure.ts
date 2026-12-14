import { blend, contrastRatio, type Rgb } from './contrast';

interface Rgba {
	rgb: Rgb;
	alpha: number;
}

let probe: CanvasRenderingContext2D | null = null;

/**
 * Any CSS colour a browser can compute (oklch, color-mix, rgb with alpha) as sRGB. Painting it
 * onto a 1x1 canvas makes the browser do the colour conversion.
 */
export function cssColorToRgba(css: string): Rgba {
	if (!probe) {
		const canvas = document.createElement('canvas');
		canvas.width = 1;
		canvas.height = 1;
		probe = canvas.getContext('2d', { willReadFrequently: true });
	}
	if (!probe) throw new Error('Canvas 2D is not available to measure colours');
	probe.clearRect(0, 0, 1, 1);
	probe.fillStyle = css;
	probe.fillRect(0, 0, 1, 1);
	const [r, g, b, a] = probe.getImageData(0, 0, 1, 1).data;
	return { rgb: [r, g, b], alpha: a / 255 };
}

/** The opaque colour the element's own and ancestors' backgrounds add up to, up to `root`. */
function backgroundBehind(element: Element, root: Element): Rgb {
	const layers: Rgba[] = [];
	for (let node: Element | null = element; node; node = node === root ? null : node.parentElement) {
		const layer = cssColorToRgba(getComputedStyle(node).backgroundColor);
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
 * nearest themed container (the one that carries `data-theme`).
 */
export function measureElementContrast(element: Element): number {
	const root = element.closest('[data-theme]') ?? document.documentElement;
	const background = backgroundBehind(element, root);
	const text = cssColorToRgba(getComputedStyle(element).color);
	const shown = blend(text.rgb, background, text.alpha * opacityUpTo(element, root));
	return contrastRatio(shown, background);
}
