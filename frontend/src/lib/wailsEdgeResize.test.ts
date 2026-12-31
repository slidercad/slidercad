import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { guardLinuxEdgeResize } from './wailsEdgeResize';

const page = window as unknown as {
	_wails?: { environment?: { OS: string }; setResizable?: (value: boolean) => void };
};

describe("the guard on Wails' edge resizing", () => {
	let script: HTMLScriptElement;
	let original: ReturnType<typeof vi.fn<(value: boolean) => void>>;
	let listeners: AbortController;

	/** Wails' script has run. */
	const loadRuntime = () => {
		page._wails = { ...page._wails, setResizable: original };
		script.dispatchEvent(new Event('load'));
	};
	/** Wails' host has run its own code in the page, which turns resizing on if the script is there. */
	const configure = (OS: string) => {
		page._wails = page._wails ?? {};
		page._wails.environment = { OS };
		page._wails.setResizable?.(true);
		window.dispatchEvent(new Event('wails:runtime-config-ready'));
	};

	beforeEach(() => {
		// The guard stays for as long as the page does, so each test takes its listeners away again.
		listeners = new AbortController();
		for (const target of [window, document, document.documentElement] as EventTarget[]) {
			const add = target.addEventListener.bind(target);
			vi.spyOn(target, 'addEventListener').mockImplementation((type, listener) =>
				add(type, listener, { signal: listeners.signal }),
			);
		}
		script = document.createElement('script');
		original = vi.fn<(value: boolean) => void>();
		guardLinuxEdgeResize(script);
	});

	afterEach(() => {
		listeners.abort();
		vi.restoreAllMocks();
		delete page._wails;
		document.body.style.cursor = '';
	});

	it('keeps it off on Linux when the script loads first', () => {
		loadRuntime();
		expect(original).not.toHaveBeenCalled();
		configure('linux');
		expect(original).toHaveBeenCalled();
		expect(original).not.toHaveBeenCalledWith(true);
	});

	it('keeps it off on Linux when the script loads last', () => {
		configure('linux');
		document.body.style.cursor = 'ew-resize';
		loadRuntime();
		expect(original.mock.calls).toEqual([[false]]);
		expect(document.body.style.cursor).toBe('');
	});

	it('turns it off again when Wails turned it on before the script was seen to load', () => {
		page._wails = { setResizable: original };
		configure('linux');
		expect(original.mock.calls).toEqual([[true], [false]]);
	});

	it('wraps it once, and keeps it off however often Wails turns it on', () => {
		loadRuntime();
		configure('linux');
		const guarded = page._wails!.setResizable!;
		script.dispatchEvent(new Event('load'));
		window.dispatchEvent(new Event('wails:runtime-config-ready'));
		expect(page._wails!.setResizable).toBe(guarded);

		original.mockClear();
		document.body.style.cursor = 'ns-resize';
		guarded(true);
		guarded(true);
		expect(original.mock.calls).toEqual([[false], [false]]);
		expect(document.body.style.cursor).toBe('');
	});

	it.each(['windows', 'darwin'])('leaves it alone on %s', (os) => {
		loadRuntime();
		configure(os);
		document.body.style.cursor = 'ew-resize';
		page._wails!.setResizable!(false);
		window.dispatchEvent(new Event('blur'));
		expect(original.mock.calls).toEqual([[true], [false]]);
		expect(document.body.style.cursor).toBe('ew-resize');
	});

	describe.each([
		['the window loses the focus', () => window.dispatchEvent(new Event('blur'))],
		['the pointer leaves the page', () => document.documentElement.dispatchEvent(new Event('mouseleave'))],
		[
			'the page is hidden',
			() => {
				vi.spyOn(document, 'hidden', 'get').mockReturnValue(true);
				document.dispatchEvent(new Event('visibilitychange'));
			},
		],
	])('when %s', (_, leave) => {
		it.each(['ew-resize', 'ns-resize', 'nwse-resize', 'nesw-resize'])('clears %s', (cursor) => {
			configure('linux');
			document.body.style.cursor = cursor;
			leave();
			expect(document.body.style.cursor).toBe('');
		});

		it('leaves any other cursor', () => {
			configure('linux');
			document.body.style.cursor = 'grabbing';
			leave();
			expect(document.body.style.cursor).toBe('grabbing');
		});
	});

	it('leaves the cursor when the page is shown again', () => {
		configure('linux');
		document.body.style.cursor = 'ew-resize';
		vi.spyOn(document, 'hidden', 'get').mockReturnValue(false);
		document.dispatchEvent(new Event('visibilitychange'));
		expect(document.body.style.cursor).toBe('ew-resize');
	});
});
