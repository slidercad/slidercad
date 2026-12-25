import { createRawSnippet, flushSync, mount, unmount } from 'svelte';
import { expect, it, vi } from 'vitest';
import DialogShell from './DialogShell.svelte';

// WebKit has no closedby, so DialogShell watches for a press outside itself.
it('takes a press outside as Escape where the browser does not', async () => {
	HTMLDialogElement.prototype.showModal ??= function (this: HTMLDialogElement) {
		this.open = true;
	};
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
