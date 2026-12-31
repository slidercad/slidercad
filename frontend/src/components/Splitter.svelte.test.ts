import { flushSync, mount, unmount } from 'svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { supportPointerCapture } from '../lib/testing/pointerCapture';
import Splitter from './Splitter.svelte';

describe('Splitter', () => {
	let splitter: Record<string, unknown> | undefined;

	function mountSplitter(orientation: 'vertical' | 'horizontal') {
		const resize = vi.fn();
		const onEnd = vi.fn();
		const onReset = vi.fn();
		splitter = mount(Splitter, {
			target: document.body,
			props: { orientation, pane: 'the Explorer', onStart: () => resize, onEnd, onReset },
		});
		flushSync();
		const line = document.querySelector<HTMLElement>('[role="separator"]')!;
		const press = (key: string, more: KeyboardEventInit = {}) => {
			const event = new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true, ...more });
			line.dispatchEvent(event);
			return event.defaultPrevented;
		};
		return { line, press, resize, onEnd, onReset };
	}

	afterEach(async () => {
		if (splitter) await unmount(splitter);
		document.body.innerHTML = '';
	});

	it.each([
		['vertical', 'ArrowLeft', 'ArrowRight', 'ArrowDown'],
		['horizontal', 'ArrowUp', 'ArrowDown', 'ArrowRight'],
	] as const)('resizes with the arrow keys when %s', (orientation, less, more, across) => {
		const { line, press, resize, onEnd, onReset } = mountSplitter(orientation);
		expect(line.tabIndex).toBe(0);
		expect(line.getAttribute('aria-label')).toBe('Resize Explorer');
		expect(line.getAttribute('aria-orientation')).toBe(orientation);
		expect(press(less)).toBe(true);
		expect(press(more)).toBe(true);
		expect(resize.mock.calls).toEqual([[-16], [16]]);
		expect(onEnd).toHaveBeenCalledTimes(2);
		// Keys for something else, such as Alt and an arrow for back and forward.
		expect(press(across)).toBe(false);
		expect(press(less, { altKey: true })).toBe(false);
		expect(press('Enter')).toBe(true);
		expect(onReset).toHaveBeenCalledOnce();
		expect(resize).toHaveBeenCalledTimes(2);
	});

	it('lets go of the pointer when it goes away during a drag', async () => {
		const { line, resize, onEnd } = mountSplitter('vertical');
		const { release } = supportPointerCapture(line);
		line.dispatchEvent(new PointerEvent('pointerdown', { pointerId: 1, bubbles: true }));
		await unmount(splitter!);
		splitter = undefined;
		window.dispatchEvent(new PointerEvent('pointermove', { pointerId: 1, clientX: 20 }));
		expect(resize).not.toHaveBeenCalled();
		expect(onEnd).toHaveBeenCalledTimes(1);
		expect(release).toHaveBeenCalledWith(1);
	});

	it.each([
		['the window loses the focus', () => window.dispatchEvent(new Event('blur')), 1],
		['it loses the pointer', (lose: (pointerId: number) => void) => lose(1), 0],
	])('stops being dragged when %s', (_, stop, releases) => {
		const { line, onEnd } = mountSplitter('vertical');
		const { release, lose } = supportPointerCapture(line);
		line.dispatchEvent(new PointerEvent('pointerdown', { pointerId: 1, bubbles: true }));
		flushSync();
		expect(line.classList.contains('dragging')).toBe(true);
		stop(lose);
		flushSync();
		expect(line.classList.contains('dragging')).toBe(false);
		expect(onEnd).toHaveBeenCalledTimes(1);
		expect(release).toHaveBeenCalledTimes(releases);
	});
});
