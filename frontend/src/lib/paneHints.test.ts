import { describe, expect, it } from 'vitest';
import { paneForKey, withPaneShortcut } from './paneHints';

const press = (code: string, held: KeyboardEventInit) => paneForKey(new KeyboardEvent('keydown', { code, ...held }));

describe('pane shortcuts', () => {
	it('are Ctrl or ⌘ and a digit, with nothing else held', () => {
		expect(press('Digit1', { ctrlKey: true })).toBe('explorer');
		expect(press('Digit3', { metaKey: true })).toBe('readme');
		expect(press('Digit4', { ctrlKey: true })).toBeUndefined();
		expect(press('Digit1', {})).toBeUndefined();
		expect(press('Digit1', { ctrlKey: true, shiftKey: true })).toBeUndefined();
	});

	it('are named only in the desktop app, since a browser has its own use for the keys', () => {
		expect(withPaneShortcut('Collapse', 'params', { hasDesktop: true, os: 'linux' })).toBe('Collapse (Ctrl+2)');
		expect(withPaneShortcut('Collapse', 'params', { hasDesktop: true, os: 'darwin' })).toBe('Collapse (⌘2)');
		expect(withPaneShortcut('Collapse', 'params', { hasDesktop: false, os: 'linux' })).toBe('Collapse');
	});
});
