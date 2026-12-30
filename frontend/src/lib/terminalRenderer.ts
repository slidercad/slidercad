/**
 * Whether a terminal draws with WebGL, which is faster, or with plain elements. In the webview of macOS the WebGL
 * one can stay blank with no error to tell by. `os` is '' until the app has said which it is.
 */
export function shouldUseWebglTerminal(os: string, userAgent = ''): boolean {
	return os === '' ? !isAppleWebKit(userAgent) : os !== 'darwin';
}

/** WebKitGTK on Linux names AppleWebKit too, and draws with WebGL well. */
function isAppleWebKit(userAgent: string): boolean {
	return (
		/AppleWebKit/.test(userAgent)
		&& /Macintosh|iPhone|iPad|iPod/.test(userAgent)
		&& !/Chrome|Chromium|Edg|Firefox/.test(userAgent)
	);
}
