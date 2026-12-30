/**
 * Follows the pointer that pressed until it is let go. Every drag ends here: also when the system takes the
 * pointer away, or the window loses the focus and may never hear of the release. Returns what gives it up.
 *
 * `capture` is the element the caller captures the pointer with, now or later. It ends the drag by losing the
 * pointer, and lets go of it when the drag ends: WebKitGTK may otherwise keep it, and its cursor, there.
 */
export function followPointer(
	press: PointerEvent,
	onMove: (evt: PointerEvent) => void,
	onEnd: (cancelled: boolean) => void,
	capture?: Element | null,
): () => void {
	const listeners = new AbortController();
	const { signal } = listeners;
	const end = (cancelled: boolean) => {
		if (signal.aborted) return;
		listeners.abort();
		// happy-dom has no pointer capture.
		if (capture?.hasPointerCapture?.(press.pointerId)) capture.releasePointerCapture(press.pointerId);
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
	capture?.addEventListener(
		'lostpointercapture',
		(evt) => {
			// It bubbles: a touch is first captured by what was pressed, which loses it as `capture` takes over.
			if (evt.target === capture && (evt as PointerEvent).pointerId === press.pointerId) end(true);
		},
		{ signal },
	);
	// Not captured, which would also hear every element that loses the focus.
	window.addEventListener('blur', () => end(true), { signal });
	return () => end(true);
}

/** How far the pointer goes, in px, before a press is a drag and not a click. */
const DRAG_THRESHOLD = 5;

interface Drag {
	/** Has the pointer during the drag, which keeps this element's cursor wherever it goes. */
	capture?: Element | null;
	/** The pointer has gone further than a click. */
	onStart?: () => void;
	onMove: (evt: PointerEvent) => void;
	/** Only for a press that became a drag. */
	onEnd: (cancelled: boolean) => void;
}

/**
 * Makes a press a drag once the pointer has gone further than a click. Escape gives it up, and so does a
 * window that changes size. Letting go is then not also a click. Returns what cancels it.
 */
export function startDrag(press: PointerEvent, { capture, onStart, onMove, onEnd }: Drag): () => void {
	const listeners = new AbortController();
	const options = { signal: listeners.signal, capture: true };
	let dragging = false;

	const move = (e: PointerEvent) => {
		if (!dragging) {
			if (Math.hypot(e.clientX - press.clientX, e.clientY - press.clientY) < DRAG_THRESHOLD) return;
			dragging = true;
			capture?.setPointerCapture(press.pointerId);
			onStart?.();
		}
		onMove(e);
	};
	const end = (cancelled: boolean) => {
		listeners.abort();
		if (!dragging) return;
		dragging = false;
		onEnd(cancelled);
		ignoreClick();
	};
	const cancel = followPointer(press, move, end, capture);
	const giveUp = () => {
		if (!dragging) return;
		cancel();
		ignoreClickOnRelease();
	};
	const onKeyDown = (e: KeyboardEvent) => {
		if (!dragging) return;
		// The app does not get the key: a shortcut would change what the drag shows for now.
		e.preventDefault();
		e.stopPropagation();
		if (e.key === 'Escape') giveUp();
	};
	// WebKit selects the text the pointer passes over, even when the press was on text that cannot be selected.
	window.addEventListener('selectstart', (e) => e.preventDefault(), options);
	window.addEventListener('keydown', onKeyDown, options);
	// What it can be dropped on is no longer where it was.
	window.addEventListener('resize', giveUp, options);
	return cancel;
}

/** Letting go is not also a click on what was dragged. Call as it is let go. */
function ignoreClick(): void {
	const ignore = (e: MouseEvent) => e.stopPropagation();
	window.addEventListener('click', ignore, { capture: true, once: true });
	setTimeout(() => window.removeEventListener('click', ignore, { capture: true }));
}

/** The same, for a drag that ended while the button is still held. */
function ignoreClickOnRelease(): void {
	const listeners = new AbortController();
	const options = { signal: listeners.signal, capture: true };
	const release = () => {
		listeners.abort();
		ignoreClick();
	};
	window.addEventListener('pointerup', release, options);
	// A release that never came: the next press is a click of its own.
	window.addEventListener('pointerdown', () => listeners.abort(), options);
}
