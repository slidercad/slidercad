/**
 * Follows the pointer that pressed until it is let go. Every drag ends here: also when the system takes the
 * pointer away, or the window loses the focus and may never hear of the release. Returns what gives it up.
 */
export function followPointer(
	press: PointerEvent,
	onMove: (evt: PointerEvent) => void,
	onEnd: (cancelled: boolean) => void,
): () => void {
	const listeners = new AbortController();
	const { signal } = listeners;
	const end = (cancelled: boolean) => {
		if (signal.aborted) return;
		listeners.abort();
		onEnd(cancelled);
	};
	const follow = (type: 'pointermove' | 'pointerup' | 'pointercancel', handle: (evt: PointerEvent) => void) =>
		window.addEventListener(
			type,
			(evt) => {
				if (evt.pointerId === press.pointerId) handle(evt);
			},
			{ signal, capture: true },
		);
	follow('pointermove', onMove);
	follow('pointerup', () => end(false));
	follow('pointercancel', () => end(true));
	// Not captured, which would also hear every element that loses the focus.
	window.addEventListener('blur', () => end(true), { signal });
	return () => end(true);
}
