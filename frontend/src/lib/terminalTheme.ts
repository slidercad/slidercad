import type { ITheme } from '@xterm/xterm';
import { rgbToHex } from './accentColors';
import { parseCssColor } from './cssColor';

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

/** A computed CSS colour as `#rrggbbaa`, which is all xterm reads. */
export function terminalColor(css: string): string | undefined {
	const color = parseCssColor(css);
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
	const colors = Object.entries(COLOR_TOKENS).map(([name, token]) => {
		probe.style.color = `var(--terminal-${token})`;
		return [name, terminalColor(getComputedStyle(probe).color)];
	});
	probe.remove();
	return Object.fromEntries(colors) as ITheme;
}
