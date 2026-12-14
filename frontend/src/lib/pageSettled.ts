/** The next painted frame, or a short timeout where none comes (a background tab, a headless browser). */
const nextFrame = () =>
	new Promise<void>((resolve) => {
		requestAnimationFrame(() => resolve());
		setTimeout(resolve, 100);
	});

let settled: Promise<void> | null = null;

/**
 * Resolves once the page has loaded, its fonts are ready and two frames have painted, so styles
 * and layout are final. A first measurement taken earlier can read colours from a page that is
 * still applying its stylesheets.
 */
export function afterPageSettles(): Promise<void> {
	settled ??= (async () => {
		if (document.readyState !== 'complete') {
			await new Promise<void>((resolve) => window.addEventListener('load', () => resolve(), { once: true }));
		}
		await document.fonts.ready;
		await nextFrame();
		await nextFrame();
	})();
	return settled;
}
