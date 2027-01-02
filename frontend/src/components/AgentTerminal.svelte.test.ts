import { flushSync, mount, unmount } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { StreamListener } from '../lib/terminalStream';
import type { AgentState } from '../lib/types';

const { input, copied, page } = vi.hoisted(() => {
	// Only the desktop app's window has this pane, which is settled as the modules load.
	Object.assign(globalThis, { chrome: { webview: { postMessage: () => {} } } });
	return {
		input: [] as unknown[],
		copied: [] as string[],
		page: {} as { listener?: StreamListener<AgentState> },
	};
});

vi.mock('../lib/terminalStream', () => ({
	connectToStream: (_name: string, listener: StreamListener<AgentState>) => {
		page.listener = listener;
		return { input: (data: unknown) => input.push(data) > 0, command: () => true, close: () => {} };
	},
}));
vi.mock('../lib/clipboard', () => ({ copyText: async (text: string) => void copied.push(text) }));

import { FitAddon } from '@xterm/addon-fit';
import { Terminal } from '@xterm/xterm';
import { agentSession } from '../lib/agentSession.svelte';
import { workspaceLayout } from '../lib/workspaceLayout.svelte';
import AgentTerminal from './AgentTerminal.svelte';

const session = {
	id: 0,
	agent_id: 'claude',
	agent_label: 'Claude Code',
	can_continue: true,
	library_id: 'mine',
	library_name: 'Mine',
	folder: '/mine',
	started_at: 0,
	running: true,
	stopped: false,
	exit_code: 0,
};

describe('AgentTerminal', () => {
	let component: Record<string, unknown>;
	const reachedApp = vi.fn();

	const receive = (running: boolean) => {
		page.listener!.onState({ looking: false, agents: [], recent: [], session: { ...session, running } });
		flushSync();
	};
	/** Prints as the agent does, and waits until it shows. */
	const print = async (text: string, how: 'onOutput' | 'onHistory' = 'onOutput') => {
		page.listener![how](new TextEncoder().encode(text));
		await new Promise((resolve) => setTimeout(resolve, 50));
	};
	const press = (key: string, modifiers: KeyboardEventInit = {}) => {
		const event = new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true, ...modifiers });
		Object.defineProperty(event, 'keyCode', { value: key.toUpperCase().charCodeAt(0) });
		document.querySelector('textarea')!.dispatchEvent(event);
	};

	const select = (text: string) => {
		vi.spyOn(Terminal.prototype, 'hasSelection').mockReturnValue(true);
		vi.spyOn(Terminal.prototype, 'getSelection').mockReturnValue(text);
	};

	beforeEach(() => {
		input.length = copied.length = 0;
		reachedApp.mockClear();
		workspaceLayout.show('agent');
		component = mount(AgentTerminal, { target: document.body });
		flushSync();
		receive(true);
		window.addEventListener('keydown', reachedApp);
	});
	afterEach(async () => {
		window.removeEventListener('keydown', reachedApp);
		vi.restoreAllMocks();
		await unmount(component);
		document.body.innerHTML = '';
	});

	/** Mounts the terminal again, for what is settled then. */
	const remount = async () => {
		await unmount(component);
		component = mount(AgentTerminal, { target: document.body });
		flushSync();
	};

	it('keeps from the app the keys the terminal has no use for', () => {
		press('S', { ctrlKey: true, shiftKey: true });
		press('s', { ctrlKey: true });
		expect(reachedApp).not.toHaveBeenCalled();
		press(',', { ctrlKey: true });
		expect(reachedApp).toHaveBeenCalledTimes(1);
	});

	it('copies what is selected, and leaves the clipboard as it is when nothing is', () => {
		press('C', { ctrlKey: true, shiftKey: true });
		expect(copied).toEqual([]);
		select('some text');
		press('C', { ctrlKey: true, shiftKey: true });
		expect(copied).toEqual(['some text']);
	});

	it('leaves the app its keys once the agent has ended, also with text selected to copy', async () => {
		receive(false);
		await print('');
		select('some text');
		press('s', { ctrlKey: true });
		expect(reachedApp).toHaveBeenCalledTimes(1);
		press('c', { ctrlKey: true });
		expect(copied).toEqual(['some text']);
	});

	it('says where a link goes that has other text', async () => {
		const open = vi.spyOn(Terminal.prototype, 'open');
		await remount();
		const { linkHandler } = (open.mock.contexts[0] as Terminal).options;
		const range = { start: { x: 1, y: 1 }, end: { x: 2, y: 1 } };
		const screen = document.querySelector<HTMLElement>('.pty-terminal__screen')!;
		linkHandler!.hover!(new MouseEvent('mousemove'), 'https://example.com/', range);
		expect(screen.title).toBe('https://example.com/');
		linkHandler!.leave!(new MouseEvent('mousemove'), 'https://example.com/', range);
		expect(screen.title).toBe('');
	});

	it('takes the size of the pane only while that has one, and draws again when it is shown', async () => {
		const fit = vi.spyOn(FitAddon.prototype, 'fit').mockImplementation(() => {});
		const refresh = vi.spyOn(Terminal.prototype, 'refresh');
		await remount();
		await agentSession.resize();
		expect(fit).not.toHaveBeenCalled();

		vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(400);
		vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockReturnValue(300);
		workspaceLayout.collapse(['agent']);
		flushSync();
		fit.mockClear();
		refresh.mockClear();
		workspaceLayout.show('agent');
		flushSync();
		expect(fit).toHaveBeenCalledTimes(1);
		expect(refresh).toHaveBeenCalledWith(0, 23);

		receive(false);
		refresh.mockClear();
		receive(true);
		expect(refresh).toHaveBeenCalledWith(0, 23);
	});

	it('has a font size also when the style does not say', async () => {
		const styleOf = window.getComputedStyle.bind(window);
		vi.spyOn(window, 'getComputedStyle').mockImplementation((element) => {
			const style = styleOf(element);
			if (!element.matches('.pty-terminal__screen')) return style;
			return new Proxy(style, {
				get: (from, name) => (name === 'fontSize' ? '' : Reflect.get(from, name, from)),
			});
		});
		const open = vi.spyOn(Terminal.prototype, 'open');
		await remount();
		expect((open.mock.contexts[0] as Terminal).options.fontSize).toBe(12);
	});

	it('takes a bell for news, but not one from before the page was there', async () => {
		workspaceLayout.collapse(['agent']);
		await print('\x07', 'onHistory');
		expect(agentSession.unseen).toBe(false);
		await print('\x07');
		expect(agentSession.unseen).toBe(true);
	});

	describe('the symbols font', () => {
		const load = vi.fn();
		const warn = vi.fn();

		beforeEach(() => {
			load.mockReset();
			vi.spyOn(console, 'warn').mockImplementation(warn.mockReset());
			Object.defineProperty(document, 'fonts', { configurable: true, value: { load } });
		});
		// The one happy-dom has, if any, is on the prototype.
		afterEach(() => void Reflect.deleteProperty(document, 'fonts'));

		/** Mounts a terminal whose font is still loading. */
		const mountLoading = async () => {
			let font!: { resolve: (faces: unknown[]) => void; reject: (err: Error) => void };
			load.mockReturnValue(new Promise((resolve, reject) => (font = { resolve, reject })));
			const open = vi.spyOn(Terminal.prototype, 'open');
			await remount();
			return { font, shown: open.mock.contexts[0] as Terminal };
		};

		it('loads with the terminal, which then measures its characters and draws again', async () => {
			let symbolWidth = 8;
			let symbolMeasurements = 0;
			vi.spyOn(HTMLElement.prototype, 'offsetWidth', 'get').mockImplementation(function (this: HTMLElement) {
				if (!this.classList.contains('xterm-char-measure-element')) return 0;
				if (this.textContent?.startsWith('\ue0b0')) {
					symbolMeasurements++;
					return symbolWidth * 32;
				}
				return 7 * 32;
			});

			const { font } = await mountLoading();
			expect(load).toHaveBeenCalledExactlyOnceWith('12px "Symbols Nerd Font Mono"', '\ue0b0');

			const symbolSpan = () =>
				Array.from(document.querySelectorAll<HTMLSpanElement>('.xterm-rows span')).find((el) =>
					el.textContent?.includes('\ue0b0'),
				);
			await print('\ue0b0');
			expect(symbolMeasurements).toBeGreaterThan(0);
			const beforeSpacing = symbolSpan()?.style.letterSpacing;
			expect(beforeSpacing).toBeTruthy();

			const measuredBefore = symbolMeasurements;
			symbolWidth = 12;
			font.resolve([]);
			await vi.waitFor(() => expect(symbolMeasurements).toBeGreaterThan(measuredBefore));
			await vi.waitFor(() => {
				const afterSpacing = symbolSpan()?.style.letterSpacing;
				expect(afterSpacing).toBeTruthy();
				expect(parseFloat(afterSpacing!)).toBe(parseFloat(beforeSpacing!) - 4);
			});
		});

		it('leaves a terminal alone that is gone by the time it has loaded', async () => {
			const { font, shown } = await mountLoading();
			await remount();
			font.resolve([]);
			await print('');
			expect(shown.options.fontWeightBold).toBe('bold');
		});

		it('is done without when it does not load, or the page cannot load fonts', async () => {
			const { font } = await mountLoading();
			font.reject(new Error('no font'));
			await vi.waitFor(() => expect(warn).toHaveBeenCalledTimes(1));
			for (const fonts of [{}, undefined]) {
				Object.defineProperty(document, 'fonts', { configurable: true, value: fonts });
				await remount();
				expect(document.querySelector('.xterm')).not.toBeNull();
			}
		});
	});
});
