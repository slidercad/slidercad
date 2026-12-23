/** Wails' own script, which its server has at this address in the desktop app's window. */
export const WAILS_RUNTIME_URL = '/wails/runtime.js';

/**
 * Whether the page is in the desktop app's window rather than in a browser, by what Wails puts in its
 * webview. Known at once, unlike `studio.hasDesktop`, which comes with the settings.
 */
export function inDesktopWindow(): boolean {
	if (typeof window === 'undefined') return false;
	const { webkit, chrome } = window as unknown as {
		webkit?: { messageHandlers?: { external?: { postMessage?: unknown } } };
		chrome?: { webview?: { postMessage?: unknown } };
	};
	return Boolean(webkit?.messageHandlers?.external?.postMessage || chrome?.webview?.postMessage);
}
