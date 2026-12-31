import { flushSync, mount, unmount } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { studio } from '../lib/studioState.svelte';
import { startNativeWindowResize } from '../lib/windowResize';
import WindowResizeHandles from './WindowResizeHandles.svelte';

vi.mock('../lib/windowResize', async (importOriginal) => ({
	...(await importOriginal<typeof import('../lib/windowResize')>()),
	startNativeWindowResize: vi.fn(),
}));

describe('WindowResizeHandles', () => {
	let handles: Record<string, unknown>;

	const all = () => [...document.body.querySelectorAll<HTMLElement>('div[aria-hidden]')];
	/** Presses every handle, and gives each edge asked for with the cursor over it. */
	const pressAll = (button = 0) => {
		vi.mocked(startNativeWindowResize).mockClear();
		for (const handle of all()) handle.dispatchEvent(new MouseEvent('mousedown', { button, bubbles: true }));
		const edges = vi.mocked(startNativeWindowResize).mock.calls.map(([edge]) => edge);
		return Object.fromEntries(edges.map((edge, i) => [edge, all()[i].className.match(/cursor-(\S+)/)?.[1]]));
	};
	const setWindow = (os: string, maximized = false) => {
		studio.os = os;
		studio.windowMaximized = maximized;
		flushSync();
	};

	beforeEach(() => {
		studio.hasDesktop = true;
		handles = mount(WindowResizeHandles, { target: document.body });
	});

	afterEach(async () => {
		await unmount(handles);
		studio.hasDesktop = false;
		studio.os = '';
		studio.windowMaximized = false;
	});

	it('has every edge and corner on Linux', () => {
		setWindow('linux');
		expect(all()).toHaveLength(8);
		expect(pressAll()).toEqual({
			'n-resize': 'ns-resize',
			's-resize': 'ns-resize',
			'e-resize': 'ew-resize',
			'w-resize': 'ew-resize',
			'nw-resize': 'nwse-resize',
			'se-resize': 'nwse-resize',
			'ne-resize': 'nesw-resize',
			'sw-resize': 'nesw-resize',
		});
		expect(document.body.style.cursor).toBe('');
	});

	it('has the right and bottom ones on Windows, where the rest are native', () => {
		setWindow('windows');
		expect(all()).toHaveLength(3);
		expect(pressAll()).toEqual({ 'e-resize': 'ew-resize', 's-resize': 'ns-resize', 'se-resize': 'nwse-resize' });
	});

	it('has none on macOS', () => {
		setWindow('darwin');
		expect(all()).toHaveLength(0);
	});

	it.each(['linux', 'windows'])('has none while the window is maximized on %s', (os) => {
		setWindow(os);
		setWindow(os, true);
		expect(all()).toHaveLength(0);
	});

	it('only goes by the main button', () => {
		setWindow('linux');
		expect(pressAll(2)).toEqual({});
	});
});
