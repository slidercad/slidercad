// Input types that hold no text, so the page's shortcuts still apply while one has focus.
const NON_TEXT_INPUTS = new Set(['range', 'checkbox', 'radio', 'button', 'submit', 'reset', 'color', 'file']);

/**
 * Whether the focused element edits text, so Ctrl+Z belongs to it rather than
 * to SliderCAD. A slider or checkbox someone just used keeps focus but has no
 * undo of its own.
 */
export function isTextEntry(el: Element | null): boolean {
	if (!el) return false;
	if (el.closest('textarea, [contenteditable="true"]')) return true;
	const input = el.closest('input');
	return input !== null && !NON_TEXT_INPUTS.has(input.type);
}
