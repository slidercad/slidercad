/**
 * Copies text to the clipboard. The Clipboard API can be missing or refuse (an
 * unfocused document, a WebView without the permission), so this falls back to
 * selecting the text in a hidden textarea and running the copy command.
 */
export async function copyText(text: string): Promise<void> {
	if (navigator.clipboard?.writeText) {
		try {
			await navigator.clipboard.writeText(text);
			return;
		} catch {
			// Fall through to the textarea fallback.
		}
	}
	const textarea = document.createElement('textarea');
	textarea.value = text;
	textarea.setAttribute('readonly', '');
	textarea.style.position = 'fixed';
	textarea.style.opacity = '0';
	textarea.style.pointerEvents = 'none';
	document.body.appendChild(textarea);
	textarea.select();
	try {
		document.execCommand('copy');
	} finally {
		textarea.remove();
	}
}
