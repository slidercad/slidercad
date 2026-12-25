import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { startPaneDrag } from './paneDrag';
import { workspaceLayout } from './workspaceLayout.svelte';

describe('a pane drag given up with Escape', () => {
	const click = vi.fn();
	let icon: HTMLButtonElement;
	const pointer = (type: string, clientX = 0) =>
		window.dispatchEvent(new PointerEvent(type, { pointerId: 1, clientX }));

	beforeEach(() => {
		vi.useFakeTimers();
		document.body.innerHTML = '<div class="workspace"></div><button></button>';
		(document.querySelector('.workspace') as HTMLElement).setPointerCapture = () => {};
		icon = document.querySelector('button')!;
		icon.addEventListener('click', click);
	});

	afterEach(() => {
		vi.useRealTimers();
		document.body.innerHTML = '';
	});

	it('is not also a click once the button is let go, however long that takes', () => {
		startPaneDrag(new PointerEvent('pointerdown', { pointerId: 1 }), ['params'], { byIcon: true });
		pointer('pointermove', 20);
		window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
		expect(workspaceLayout.drag).toBeNull();
		vi.advanceTimersByTime(1000);
		pointer('pointerup');
		icon.click();
		expect(click).not.toHaveBeenCalled();

		vi.advanceTimersByTime(0);
		icon.click();
		expect(click).toHaveBeenCalledTimes(1);
	});
});
