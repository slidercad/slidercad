import { describe, expect, it, vi } from 'vitest';
import { terminalKey } from './terminalKeys';

const press = (keys: string, { mac = false, hasSelection = false, shiftEnterNewline = false } = {}) => {
	const parts = keys.split('+');
	const key = parts.pop()!;
	const event = new KeyboardEvent('keydown', {
		key,
		code: /\d/.test(key) ? `Digit${key}` : '',
		ctrlKey: parts.includes('Ctrl'),
		metaKey: parts.includes('Cmd'),
		altKey: parts.includes('Alt'),
		shiftKey: parts.includes('Shift'),
	});
	return terminalKey(event, { mac, hasSelection, shiftEnterNewline });
};

describe('terminalKey', () => {
	it('leaves the agent the keys the app would use elsewhere', () => {
		for (const keys of ['a', 'Escape', 'F5', 'Ctrl+z', 'Ctrl+s', 'Ctrl+f', 'Ctrl+r', 'Alt+ArrowLeft', 'Enter']) {
			expect(press(keys), keys).toBe('terminal');
		}
	});

	it('keeps the way out of the terminal', () => {
		expect(press('Ctrl+1')).toBe('app');
		expect(press('Ctrl+0')).toBe('app');
		expect(press('Ctrl+,')).toBe('app');
		expect(press('Cmd+1', { mac: true })).toBe('app');
		expect(press('Cmd+s', { mac: true })).toBe('app');
	});

	it('copies a selection and otherwise interrupts', () => {
		expect(press('Ctrl+c')).toBe('terminal');
		expect(press('Ctrl+c', { hasSelection: true })).toBe('copy');
		expect(press('Ctrl+Shift+C')).toBe('copy');
		expect(press('Cmd+c', { mac: true, hasSelection: true })).toBe('copy');
		expect(press('Ctrl+c', { mac: true, hasSelection: true })).toBe('terminal');
	});

	it('pastes with the keys of the system', () => {
		expect(press('Ctrl+v')).toBe('paste');
		expect(press('Ctrl+Shift+V')).toBe('paste');
		expect(press('Cmd+v', { mac: true })).toBe('paste');
		expect(press('Ctrl+v', { mac: true })).toBe('terminal');
	});

	it('leaves every key to an input method that is composing', () => {
		const event = new KeyboardEvent('keydown', { key: 'Enter', shiftKey: true, isComposing: true });
		expect(terminalKey(event, { mac: true, hasSelection: false })).toBe('terminal');
	});

	it('gives Shift+Enter a new line only where that is asked for', () => {
		expect(press('Shift+Enter', { shiftEnterNewline: true })).toBe('newline');
		expect(press('Shift+Enter')).toBe('terminal');
	});

	it('keeps the keys of the panes with a terminal, in the desktop app that has them', async () => {
		expect(press('Ctrl+5')).toBe('terminal');
		vi.stubGlobal('chrome', { webview: { postMessage: () => {} } });
		vi.resetModules();
		const desktop = await import('./terminalKeys');
		const held = { key: '5', code: 'Digit5' };
		const windows = new KeyboardEvent('keydown', { ...held, ctrlKey: true });
		expect(desktop.terminalKey(windows, { mac: false, hasSelection: false })).toBe('app');
		const mac = new KeyboardEvent('keydown', { ...held, metaKey: true });
		expect(desktop.terminalKey(mac, { mac: true, hasSelection: false })).toBe('app');
		vi.unstubAllGlobals();
		vi.resetModules();
	});
});
