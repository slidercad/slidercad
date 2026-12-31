import { describe, expect, it, vi } from 'vitest';
import { shouldShowAllWindowResizeEdges, shouldShowWindowResizeHandles, startNativeWindowResize } from './windowResize';

describe('shouldShowWindowResizeHandles', () => {
	it('returns true on unmaximized desktop Windows and Linux', () => {
		expect(shouldShowWindowResizeHandles(true, 'windows', false)).toBe(true);
		expect(shouldShowWindowResizeHandles(true, 'linux', false)).toBe(true);
	});

	it('returns false when the window is maximized', () => {
		expect(shouldShowWindowResizeHandles(true, 'windows', true)).toBe(false);
		expect(shouldShowWindowResizeHandles(true, 'linux', true)).toBe(false);
	});

	it('returns false on macOS', () => {
		expect(shouldShowWindowResizeHandles(true, 'darwin', false)).toBe(false);
	});

	it('returns false in web/server mode', () => {
		expect(shouldShowWindowResizeHandles(false, 'linux', false)).toBe(false);
		expect(shouldShowWindowResizeHandles(false, 'windows', false)).toBe(false);
	});
});

describe('shouldShowAllWindowResizeEdges', () => {
	it.each([
		[true, 'linux', false, true],
		[true, 'linux', true, false],
		[false, 'linux', false, false],
		[true, 'windows', false, false],
		[true, 'darwin', false, false],
	])('desktop %s, %s, maximized %s: %s', (hasDesktop, os, maximized, shown) => {
		expect(shouldShowAllWindowResizeEdges(hasDesktop, os, maximized)).toBe(shown);
	});
});

describe('startNativeWindowResize', () => {
	it('posts wails:resize message to WebView2 bridge on Windows', () => {
		const postMessage = vi.fn();
		const ok = startNativeWindowResize('se-resize', { chrome: { webview: { postMessage } } });
		expect(ok).toBe(true);
		expect(postMessage).toHaveBeenCalledWith('wails:resize:se-resize');
	});

	it('posts wails:resize message to WebKitGTK bridge on Linux', () => {
		const postMessage = vi.fn();
		const ok = startNativeWindowResize('e-resize', {
			webkit: { messageHandlers: { external: { postMessage } } },
		});
		expect(ok).toBe(true);
		expect(postMessage).toHaveBeenCalledWith('wails:resize:e-resize');
	});

	it('returns false cleanly in plain browser mode', () => {
		expect(startNativeWindowResize('s-resize', {})).toBe(false);
		expect(startNativeWindowResize('se-resize', undefined)).toBe(false);
	});
});
