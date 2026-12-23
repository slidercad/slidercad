import { describe, expect, it } from 'vitest';
import { allPanesKeys, isAllPanesKey, paneForKey, withPaneShortcut } from './paneHints';

const press = (code: string, held: KeyboardEventInit) => paneForKey(new KeyboardEvent('keydown', { code, ...held }));

describe('pane shortcuts', () => {
	it('are Ctrl or ⌘ and a digit, with nothing else held', () => {
		expect(press('Digit1', { ctrlKey: true })).toBe('explorer');
		expect(press('Digit3', { metaKey: true })).toBe('readme');
		expect(press('Digit4', { ctrlKey: true })).toBeUndefined();
		expect(press('Digit1', {})).toBeUndefined();
		expect(press('Digit1', { ctrlKey: true, shiftKey: true })).toBeUndefined();
		expect(press('Digit0', { ctrlKey: true })).toBeUndefined();
		expect(isAllPanesKey(new KeyboardEvent('keydown', { code: 'Digit0', ctrlKey: true }))).toBe(true);
		expect(isAllPanesKey(new KeyboardEvent('keydown', { code: 'Digit0' }))).toBe(false);
	});

	it('are named only in the desktop app, since a browser has its own use for the keys', () => {
		expect(withPaneShortcut('Collapse', 'params', { hasDesktop: true, os: 'linux' })).toBe('Collapse (Ctrl+2)');
		expect(withPaneShortcut('Collapse', 'params', { hasDesktop: true, os: 'darwin' })).toBe('Collapse (⌘2)');
		expect(withPaneShortcut('Collapse', 'params', { hasDesktop: false, os: 'linux' })).toBe('Collapse');
		expect(allPanesKeys({ hasDesktop: true, os: 'darwin' })).toBe('⌘0');
		expect(allPanesKeys({ hasDesktop: false, os: 'linux' })).toBeUndefined();
	});
});
