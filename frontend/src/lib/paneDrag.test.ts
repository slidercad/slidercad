import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { startPaneDrag } from './paneDrag';
import { supportPointerCapture } from './testing/pointerCapture';
import { workspaceLayout } from './workspaceLayout.svelte';

describe('a pane drag', () => {
	const click = vi.fn();
	let icon: HTMLButtonElement;
	const pointer = (type: string, clientX = 0) =>
		window.dispatchEvent(new PointerEvent(type, { pointerId: 1, clientX }));

	beforeEach(() => {
		click.mockClear();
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

	it.each([
		['Escape', () => new KeyboardEvent('keydown', { key: 'Escape' })],
		['a window that changes size', () => new Event('resize')],
	])('that %s ends is not also a click once the button is let go, however long that takes', (_, event) => {
		startPaneDrag(new PointerEvent('pointerdown', { pointerId: 1 }), ['params'], { byIcon: true });
		pointer('pointermove', 20);
		window.dispatchEvent(event());
		expect(workspaceLayout.drag).toBeNull();
		vi.advanceTimersByTime(1000);
		pointer('pointerup');
		icon.click();
		expect(click).not.toHaveBeenCalled();

		vi.advanceTimersByTime(0);
		icon.click();
		expect(click).toHaveBeenCalledTimes(1);
	});

	it('ends when the workspace loses the pointer', () => {
		const { lose } = supportPointerCapture(document.querySelector('.workspace')!);
		startPaneDrag(new PointerEvent('pointerdown', { pointerId: 1 }), ['params']);
		pointer('pointermove', 20);
		expect(workspaceLayout.drag).not.toBeNull();
		lose(1);
		expect(workspaceLayout.drag).toBeNull();
	});

	it('keeps the app from the keys that would change the panes it is moving', () => {
		const shortcut = vi.fn();
		window.addEventListener('keydown', shortcut);
		const press = () =>
			icon.dispatchEvent(
				new KeyboardEvent('keydown', { key: '0', ctrlKey: true, bubbles: true, cancelable: true }),
			);
		startPaneDrag(new PointerEvent('pointerdown', { pointerId: 1 }), ['params']);
		pointer('pointermove', 20);
		press();
		expect(shortcut).not.toHaveBeenCalled();
		pointer('pointerup');
		press();
		expect(shortcut).toHaveBeenCalledTimes(1);
		window.removeEventListener('keydown', shortcut);
	});
});
