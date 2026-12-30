import { describe, expect, it } from 'vitest';
import { shouldUseWebglTerminal } from './terminalRenderer';

const MAC = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)';
const SAFARI = `${MAC} AppleWebKit/605.1.15 (KHTML, like Gecko)`;
const CHROME_ON_MAC = `${MAC} AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36`;
const FIREFOX_ON_MAC = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:140.0) Gecko/20100101 Firefox/140.0';
const IPAD = 'Mozilla/5.0 (iPad; CPU OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko)';
const WEBKITGTK =
	'Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15';
const WEBVIEW2 =
	'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Edg/140.0.0.0';

describe('shouldUseWebglTerminal', () => {
	it.each([
		['darwin', SAFARI, false],
		['darwin', undefined, false],
		['linux', WEBKITGTK, true],
		['linux', undefined, true],
		['windows', WEBVIEW2, true],
	])('goes by the system: %s', (os, userAgent, expected) => {
		expect(shouldUseWebglTerminal(os, userAgent)).toBe(expected);
	});

	it.each([
		['Safari', SAFARI, false],
		['iPad', IPAD, false],
		['Chrome on macOS', CHROME_ON_MAC, true],
		['Firefox on macOS', FIREFOX_ON_MAC, true],
		['WebKitGTK', WEBKITGTK, true],
		['WebView2', WEBVIEW2, true],
		['nothing', undefined, true],
	])('goes by the browser until the system is known: %s', (_name, userAgent, expected) => {
		expect(shouldUseWebglTerminal('', userAgent)).toBe(expected);
	});
});
