import { createRawSnippet, flushSync, mount, unmount } from 'svelte';
import { describe, expect, it, vi } from 'vitest';
import { supportPointerCapture } from '../lib/testing/pointerCapture';
import { supportDialogs } from '../lib/testing/studio';
import DialogShell from './DialogShell.svelte';

// WebKit has no closedby, so DialogShell watches for a press outside itself.
it('takes a press outside as Escape where the browser does not', async () => {
	supportDialogs();
	const onclose = vi.fn();
	const oncancel = vi.fn();
	const children = createRawSnippet(() => ({ render: () => '<p>Body</p>' }));
	const dialog = mount(DialogShell, {
		target: document.body,
		props: { open: true, title: 'Test', onclose, oncancel, children },
	});
	flushSync();
	const element = document.querySelector('dialog')!;
	for (const type of ['pointerdown', 'pointerup']) {
		element.dispatchEvent(new PointerEvent(type, { bubbles: true, clientX: 500, clientY: 500 }));
	}
	expect(oncancel).toHaveBeenCalledOnce();
	expect(onclose).not.toHaveBeenCalled();
	await unmount(dialog);
	document.body.innerHTML = '';
});

describe('dragging it by its header', () => {
	function mountDraggable() {
		supportDialogs();
		const children = createRawSnippet(() => ({ render: () => '<p>Body</p>' }));
		const dialog = mount(DialogShell, {
			target: document.body,
			props: { open: true, title: 'Test', draggable: true, onclose: vi.fn(), children },
		});
		flushSync();
		const element = document.querySelector('dialog')!;
		const header = element.querySelector<HTMLElement>('[role="presentation"]')!;
		const pointer = (type: string, clientX: number, pointerId = 1) => {
			header.dispatchEvent(new PointerEvent(type, { bubbles: true, pointerId, clientX, clientY: 0 }));
			flushSync();
		};
		return { dialog, element, pointer, ...supportPointerCapture(header) };
	}

	it.each([
		['it is let go', ({ pointer }: ReturnType<typeof mountDraggable>) => pointer('pointerup', 30), 1],
		['the window loses the focus', () => window.dispatchEvent(new Event('blur')), 1],
		['the header loses the pointer', ({ lose }: ReturnType<typeof mountDraggable>) => lose(1), 0],
	])('stops when %s', async (_, stop, releases) => {
		const mounted = mountDraggable();
		const { dialog, element, pointer, release } = mounted;
		pointer('pointerdown', 10);
		pointer('pointermove', 90, 2);
		expect(element.style.transform).toBe('');
		pointer('pointermove', 30);
		expect(element.style.transform).toBe('translate(20px, 0px)');
		stop(mounted);
		pointer('pointermove', 50);
		expect(element.style.transform).toBe('translate(20px, 0px)');
		expect(release).toHaveBeenCalledTimes(releases);
		await unmount(dialog);
	});

	it('lets go of the pointer when it goes away', async () => {
		const { dialog, pointer, release } = mountDraggable();
		pointer('pointerdown', 10);
		await unmount(dialog);
		expect(release).toHaveBeenCalledWith(1);
	});
});
