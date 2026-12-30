import { afterEach, describe, expect, it, vi } from 'vitest';
import { readTerminalTheme, terminalColor } from './terminalTheme';

describe('terminalColor', () => {
	afterEach(() => void vi.restoreAllMocks());

	it.each([
		['rgb(255, 0, 0)', '#ff0000ff'],
		['rgba(10, 20, 30, 0.5)', '#0a141e80'],
		['oklab(1 0 0)', '#ffffffff'],
		['oklch(0.628 0.2577 29.23)', '#ff0000ff'],
		['oklch(1 0 0 / 0.5)', '#ffffff80'],
		['color(srgb 0 0 1)', '#0000ffff'],
		['transparent', '#00000000'],
		['#fA0', '#ffaa00ff'],
		['#fa08', '#ffaa0088'],
		['#112233', '#112233ff'],
		['#11223344', '#11223344'],
	])('writes %s as xterm reads it', (css, expected) => {
		expect(terminalColor(css)).toBe(expected);
	});

	it('has none for what is not a colour, or cannot be worked out without a canvas', () => {
		vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(null);
		for (const css of ['', 'banana', '#12345', 'color(display-p3 1 0 0)']) {
			expect(terminalColor(css), css).toBeUndefined();
		}
	});

	it('has the browser work out a colour in another space', () => {
		const known = /^#|^color\(display-p3/;
		let style = '';
		const context = {
			get fillStyle() {
				return style;
			},
			set fillStyle(css: string) {
				if (known.test(css)) style = css;
			},
			fillRect: vi.fn(),
			getImageData: () => ({ data: Uint8ClampedArray.of(250, 10, 20, 255) }),
		};
		vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(context as never);
		expect(terminalColor('color(display-p3 1 0 0)')).toBe('#fa0a14ff');
		expect(terminalColor('banana')).toBeUndefined();
	});
});

describe('readTerminalTheme', () => {
	it('leaves out what is not set, and leaves nothing behind', () => {
		const element = document.createElement('div');
		document.body.append(element);
		element.style.setProperty('--terminal-black', 'rgb(1, 2, 3)');
		element.style.setProperty('--terminal-green', '#0f0');
		const theme = readTerminalTheme(element);
		expect(theme).toEqual({ black: '#010203ff', green: '#00ff00ff' });
		expect(Object.keys(theme)).toHaveLength(2);
		expect(element.childElementCount).toBe(0);
		element.remove();
	});
});
