/** Past this many pixels nothing styled from the offset changes, so scrolling stops updating it. */
const MAX_OFFSET = 64;

/**
 * Attach to a scrolling element to give its CSS `--scroll-offset`: how far it has scrolled, in
 * pixels, up to MAX_OFFSET. CSS scroll timelines would do this without script, but not in every
 * system webview the app runs in.
 */
export function scrollOffset(node: HTMLElement): () => void {
	let current = -1;
	const update = () => {
		const next = Math.min(Math.max(node.scrollTop, 0), MAX_OFFSET);
		if (next === current) return;
		current = next;
		node.style.setProperty('--scroll-offset', `${next}px`);
	};
	update();
	node.addEventListener('scroll', update, { passive: true });
	return () => node.removeEventListener('scroll', update);
}
