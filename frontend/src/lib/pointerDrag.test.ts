import { describe, expect, it, vi } from 'vitest';
import { followPointer } from './pointerDrag';

const pointer = (type: string, pointerId = 1) => window.dispatchEvent(new PointerEvent(type, { pointerId }));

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
