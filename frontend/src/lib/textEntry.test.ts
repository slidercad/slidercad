import { describe, expect, it } from 'vitest';
import { isTextEntry } from './textEntry';

function el(html: string): Element {
	const host = document.createElement('div');
	host.innerHTML = html;
	return host.firstElementChild as Element;
}

describe('isTextEntry', () => {
	it('treats text boxes as text entry', () => {
		expect(isTextEntry(el('<input type="text">'))).toBe(true);
		expect(isTextEntry(el('<input type="number">'))).toBe(true);
		expect(isTextEntry(el('<textarea></textarea>'))).toBe(true);
		expect(isTextEntry(el('<div contenteditable="true"></div>'))).toBe(true);
	});

	it('leaves sliders, checkboxes and buttons to the page', () => {
		expect(isTextEntry(el('<input type="range">'))).toBe(false);
		expect(isTextEntry(el('<input type="checkbox">'))).toBe(false);
		expect(isTextEntry(el('<button>Go</button>'))).toBe(false);
		expect(isTextEntry(el('<select></select>'))).toBe(false);
		expect(isTextEntry(null)).toBe(false);
	});
});
