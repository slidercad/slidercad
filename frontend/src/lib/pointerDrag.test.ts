import { describe, expect, it, vi } from 'vitest';
import { followPointer, startDrag } from './pointerDrag';
import { supportPointerCapture } from './testing/pointerCapture';

const pointer = (type: string, pointerId = 1, clientX = 0) =>
	window.dispatchEvent(new PointerEvent(type, { pointerId, clientX }));

function follow() {
	const move = vi.fn();
	const end = vi.fn();
	followPointer(new PointerEvent('pointerdown', { pointerId: 1 }), move, end);
	return { move, end };
}

describe('a followed pointer', () => {
	it('moves until it is let go', () => {
		const { move, end } = follow();
		pointer('pointermove');
		pointer('pointerup');
		pointer('pointermove');
		expect(move).toHaveBeenCalledTimes(1);
		expect(end.mock.calls).toEqual([[false]]);
	});

	it('is not moved or ended by another one', () => {
		const { move, end } = follow();
		pointer('pointermove', 2);
		pointer('pointerup', 2);
		pointer('pointercancel', 2);
		expect(move).not.toHaveBeenCalled();
		expect(end).not.toHaveBeenCalled();
		pointer('pointercancel');
		expect(end.mock.calls).toEqual([[true]]);
	});

	it('is given up when the window loses the focus, as its release may then never come', () => {
		const { move, end } = follow();
		window.dispatchEvent(new Event('blur'));
		pointer('pointermove');
		expect(move).not.toHaveBeenCalled();
		expect(end.mock.calls).toEqual([[true]]);
	});
});

describe('a followed pointer that an element has captured', () => {
	function followCaptured() {
		const element = document.createElement('div');
		const capture = supportPointerCapture(element);
		element.setPointerCapture(1);
		const move = vi.fn();
		const end = vi.fn();
		const cancel = followPointer(new PointerEvent('pointerdown', { pointerId: 1 }), move, end, element);
		return { element, ...capture, move, end, cancel };
	}

	it.each([
		['let go', () => pointer('pointerup'), false],
		['taken away by the system', () => pointer('pointercancel'), true],
		['given up by the window', () => window.dispatchEvent(new Event('blur')), true],
	])('is released when it is %s', (_, finish, cancelled) => {
		const { release, end } = followCaptured();
		finish();
		expect(release.mock.calls).toEqual([[1]]);
		expect(end.mock.calls).toEqual([[cancelled]]);
	});

	it('is released when it is cancelled', () => {
		const { release, end, cancel } = followCaptured();
		cancel();
		cancel();
		expect(release.mock.calls).toEqual([[1]]);
		expect(end.mock.calls).toEqual([[true]]);
	});

	it('ends when the element loses it, which leaves nothing to release', () => {
		const { lose, release, move, end } = followCaptured();
		lose(2);
		expect(end).not.toHaveBeenCalled();
		lose(1);
		pointer('pointermove');
		expect(end.mock.calls).toEqual([[true]]);
		expect(move).not.toHaveBeenCalled();
		expect(release).not.toHaveBeenCalled();
	});

	it('goes on when something inside the element loses it, as what a touch pressed does', () => {
		const { element, end } = followCaptured();
		const pressed = element.appendChild(document.createElement('button'));
		pressed.dispatchEvent(new PointerEvent('lostpointercapture', { pointerId: 1, bubbles: true }));
		expect(end).not.toHaveBeenCalled();
		pointer('pointerup');
	});
});

describe('a drag with an element to capture the pointer', () => {
	function drag() {
		const element = document.createElement('div');
		const capture = supportPointerCapture(element);
		const onEnd = vi.fn();
		startDrag(new PointerEvent('pointerdown', { pointerId: 1 }), { capture: element, onMove: vi.fn(), onEnd });
		return { element, ...capture, onEnd };
	}

	it('captures it once it is more than a click, and releases it at the end', () => {
		const { element, release, onEnd } = drag();
		pointer('pointermove', 1, 2);
		expect(element.hasPointerCapture(1)).toBe(false);
		pointer('pointermove', 1, 20);
		expect(element.hasPointerCapture(1)).toBe(true);
		window.dispatchEvent(new Event('blur'));
		expect(release.mock.calls).toEqual([[1]]);
		expect(onEnd.mock.calls).toEqual([[true]]);
	});

	it('is given up when the element loses it', () => {
		const { lose, onEnd } = drag();
		pointer('pointermove', 1, 20);
		lose(1);
		expect(onEnd.mock.calls).toEqual([[true]]);
	});
});
