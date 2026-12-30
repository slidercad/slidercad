import type { ITheme } from '@xterm/xterm';
import { rgbToHex } from './accentColors';
import { parseCssColor, type Rgba } from './cssColor';

/** Each of xterm's colours, and the token in styles.css that has it. */
const COLOR_TOKENS = {
	background: 'bg',
	foreground: 'color',
	cursor: 'cursor-color',
	cursorAccent: 'bg',
	selectionBackground: 'selection-bg',
	scrollbarSliderBackground: 'scrollbar-color',
	scrollbarSliderHoverBackground: 'scrollbar-color',
	scrollbarSliderActiveBackground: 'scrollbar-color',
	black: 'black',
	red: 'red',
	green: 'green',
	yellow: 'yellow',
	blue: 'blue',
	magenta: 'magenta',
	cyan: 'cyan',
	white: 'white',
	brightBlack: 'bright-black',
	brightRed: 'bright-red',
	brightGreen: 'bright-green',
	brightYellow: 'bright-yellow',
	brightBlue: 'bright-blue',
	brightMagenta: 'bright-magenta',
	brightCyan: 'bright-cyan',
	brightWhite: 'bright-white',
} satisfies Partial<Record<keyof ITheme, string>>;

/** `#rgb`, `#rgba`, `#rrggbb` or `#rrggbbaa` as the last of these. */
function longHex(css: string): string | undefined {
	const digits = /^#([\da-f]{3,4}|[\da-f]{6}|[\da-f]{8})$/i.exec(css.trim())?.[1].toLowerCase();
	if (!digits) return undefined;
	const long = digits.length < 6 ? digits.replace(/./g, '$&$&') : digits;
	return `#${long.padEnd(8, 'f')}`;
}

/** Has the browser work out a colour in a space `parseCssColor` does not know, such as display-p3. */
function drawnColor(css: string): Rgba | null {
	const canvas = document.createElement('canvas');
	canvas.width = canvas.height = 1;
	const context = canvas.getContext('2d', { willReadFrequently: true });
	if (!context) return null;
	// One that is not a colour leaves the style as it was.
	const styleAfter = (before: string) => {
		context.fillStyle = before;
		context.fillStyle = css;
		return context.fillStyle;
	};
	if (styleAfter('#000000') !== styleAfter('#ffffff')) return null;
	context.fillRect(0, 0, 1, 1);
	const [r, g, b, alpha] = context.getImageData(0, 0, 1, 1).data;
	return { rgb: [r, g, b], alpha: alpha / 255 };
}

/** A CSS colour as `#rrggbbaa`, which is all xterm reads. */
export function terminalColor(css: string): string | undefined {
	const parsed = parseCssColor(css);
	const hex = parsed ? undefined : longHex(css);
	if (hex) return hex;
	const color = parsed ?? drawnColor(css);
	if (!color) return undefined;
	const alpha = Math.round(color.alpha * 255)
		.toString(16)
		.padStart(2, '0');
	return rgbToHex(color.rgb) + alpha;
}

/** The app's colours for a terminal in `element`, under the theme that is on it now. */
export function readTerminalTheme(element: HTMLElement): ITheme {
	const probe = document.createElement('span');
	probe.hidden = true;
	element.append(probe);
	const theme: ITheme = {};
	for (const [name, token] of Object.entries(COLOR_TOKENS)) {
		// Or a token that is not set could show the colour before it.
		probe.style.color = '';
		probe.style.color = `var(--terminal-${token})`;
		const color = terminalColor(getComputedStyle(probe).color);
		// Left out, xterm has a colour of its own for it.
		if (color) theme[name as keyof typeof COLOR_TOKENS] = color;
	}
	probe.remove();
	return theme;
}
