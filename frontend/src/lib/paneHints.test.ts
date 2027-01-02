import { afterEach, describe, expect, it, vi } from 'vitest';
import { allPanesKeys, isAllPanesKey, paneForKey, withPaneShortcut } from './paneHints';

const press = (code: string, held: KeyboardEventInit) => paneForKey(new KeyboardEvent('keydown', { code, ...held }));

describe('pane shortcuts', () => {
	afterEach(() => {
		vi.unstubAllGlobals();
		vi.resetModules();
	});

	it('include the panes only the desktop app has', async () => {
		vi.stubGlobal('chrome', { webview: { postMessage: () => {} } });
		vi.resetModules();
		const desktop = await import('./paneHints');
		const paneFor = (code: string) => desktop.paneForKey(new KeyboardEvent('keydown', { code, ctrlKey: true }));
		expect([paneFor('Digit4'), paneFor('Digit5'), paneFor('Digit6'), paneFor('Digit7')]).toEqual([
			'agent',
			'terminal',
			'git',
			'variables',
		]);
		expect(desktop.withPaneShortcut('Show Terminal', 'terminal', { hasDesktop: true, os: 'darwin' })).toBe(
			'Show Terminal (⌘5)',
		);
	});

	it('are Ctrl or ⌘ and a digit, with nothing else held', () => {
		expect(press('Digit1', { ctrlKey: true })).toBe('explorer');
		expect(press('Digit3', { metaKey: true })).toBe('readme');
		expect(press('Digit4', { ctrlKey: true })).toBe('variables');
		expect(press('Digit5', { ctrlKey: true })).toBeUndefined();
		expect(press('Digit6', { ctrlKey: true })).toBeUndefined();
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

	it('follow the current dock icon order', () => {
		const reordered = ['readme', 'explorer', 'params'] as const;
		expect(paneForKey(new KeyboardEvent('keydown', { code: 'Digit1', ctrlKey: true }), reordered)).toBe('readme');
		expect(paneForKey(new KeyboardEvent('keydown', { code: 'Digit2', ctrlKey: true }), reordered)).toBe('explorer');
		expect(withPaneShortcut('Show README', 'readme', { hasDesktop: true, os: 'linux' }, reordered)).toBe(
			'Show README (Ctrl+1)',
		);
		expect(withPaneShortcut('Show Explorer', 'explorer', { hasDesktop: true, os: 'darwin' }, reordered)).toBe(
			'Show Explorer (⌘2)',
		);
	});
});
