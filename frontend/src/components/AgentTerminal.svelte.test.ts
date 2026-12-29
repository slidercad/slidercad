import { flushSync, mount, unmount } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { StreamListener } from '../lib/terminalStream';
import type { AgentState } from '../lib/types';

const { input, copied, page } = vi.hoisted(() => {
	// Only the desktop app's window has this pane, which is settled as the modules load.
	Object.assign(globalThis, { chrome: { webview: { postMessage: () => {} } } });
	return { input: [] as unknown[], copied: [] as string[], page: {} as { listener?: StreamListener<AgentState> } };
});

vi.mock('../lib/terminalStream', () => ({
	connectToStream: (_name: string, listener: StreamListener<AgentState>) => {
		page.listener = listener;
		return { input: (data: unknown) => input.push(data), command: () => {}, close: () => {} };
	},
}));
// It needs WebGL, which the tests do not have.
vi.mock('@xterm/addon-webgl', () => ({
	WebglAddon: class {
		activate() {}
		dispose() {}
		onContextLoss() {}
	},
}));
vi.mock('../lib/clipboard', () => ({ copyText: async (text: string) => void copied.push(text) }));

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
		await unmount(component);
		component = mount(AgentTerminal, { target: document.body });
		flushSync();
		const { linkHandler } = (open.mock.contexts[0] as Terminal).options;
		const range = { start: { x: 1, y: 1 }, end: { x: 2, y: 1 } };
		const screen = document.querySelector<HTMLElement>('.pty-terminal__screen')!;
		linkHandler!.hover!(new MouseEvent('mousemove'), 'https://example.com/', range);
		expect(screen.title).toBe('https://example.com/');
		linkHandler!.leave!(new MouseEvent('mousemove'), 'https://example.com/', range);
		expect(screen.title).toBe('');
	});

	it('takes a bell for news, but not one from before the page was there', async () => {
		workspaceLayout.collapse(['agent']);
		await print('\x07', 'onHistory');
		expect(agentSession.unseen).toBe(false);
		await print('\x07');
		expect(agentSession.unseen).toBe(true);
	});
});
