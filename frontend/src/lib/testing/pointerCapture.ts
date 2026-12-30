import { vi } from 'vitest';

/** Gives an element the pointer capture that happy-dom does not have. */
export function supportPointerCapture(element: Element) {
	const captured = new Set<number>();
	element.setPointerCapture = (id) => void captured.add(id);
	element.hasPointerCapture = (id) => captured.has(id);
	const release = vi.fn((id: number) => void captured.delete(id));
	element.releasePointerCapture = release;
	return {
		release,
		/** The browser takes the pointer away from it. */
		lose: (pointerId: number) => {
			captured.delete(pointerId);
			element.dispatchEvent(new PointerEvent('lostpointercapture', { pointerId, bubbles: true }));
		},
	};
}
