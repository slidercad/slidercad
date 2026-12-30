import { flushSync, mount, tick, unmount } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { TerminalCommand } from '../lib/terminalSession.svelte';
import type { SharedCommand, StreamListener } from '../lib/terminalStream';
import type { TerminalState } from '../lib/types';

const { sent, input, page } = vi.hoisted(() => {
	// Only the desktop app's window has this pane, which is settled as the modules load.
	Object.assign(globalThis, { chrome: { webview: { postMessage: () => {} } } });
	return {
		sent: [] as (TerminalCommand | SharedCommand)[],
		input: [] as unknown[],
		page: {} as { listener?: StreamListener<TerminalState> },
	};
});

vi.mock('../lib/terminalStream', () => ({
	connectToStream: (_name: string, listener: StreamListener<TerminalState>) => {
		page.listener = listener;
		return {
			input: (data: unknown) => input.push(data) > 0,
			command: (command: TerminalCommand) => sent.push(command) > 0,
			close: () => {},
		};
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

import { studio } from '../lib/studioState.svelte';
import { terminalSession } from '../lib/terminalSession.svelte';
import { workspaceLayout } from '../lib/workspaceLayout.svelte';
import TerminalPane from './TerminalPane.svelte';

const mine = { id: 'mine', name: 'Mine', path: '/mine' };
const work = { id: 'work', name: 'Work', path: '/work', read_only: true };
const session = {
	id: 0,
	shell_label: 'zsh',
	library_id: 'mine',
	library_name: 'Mine',
	folder: '/mine',
	started_at: 0,
	running: true,
	stopped: false,
	exit_code: 0,
};

describe('TerminalPane', () => {
	let pane: Record<string, unknown>;
	const text = () => document.querySelector('#terminal-pane')!.textContent!.replace(/\s+/g, ' ');
	const button = (name: string) =>
		[...document.querySelectorAll<HTMLButtonElement>('#terminal-pane button')].find(
			(each) => (each.getAttribute('aria-label') ?? each.textContent?.trim()) === name,
		);
	const receive = (state: TerminalState) => {
		page.listener!.onState(state);
		flushSync();
	};
	/** The pane as it is when SliderCAD starts with it on screen, once the terminal has loaded. */
	const mountPane = async (state: TerminalState = { session: null }) => {
		pane = mount(TerminalPane, { target: document.body });
		await vi.waitFor(() => expect(page.listener).toBeDefined());
		page.listener!.onState(state);
		page.listener!.onHistory(new Uint8Array());
		flushSync();
		await tick();
		sent.length = 0;
	};
	const paste = (data: { text?: string; files?: unknown[] }) => {
		const event = new Event('paste', { bubbles: true, cancelable: true });
		Object.assign(event, { clipboardData: { getData: () => data.text ?? '', files: data.files ?? [] } });
		document.querySelector('textarea')!.dispatchEvent(event);
	};

	beforeEach(() => {
		input.length = 0;
		page.listener = undefined;
		studio.hasDesktop = true;
		studio.config = { ...studio.config, libraries: [mine] };
		workspaceLayout.show('terminal');
		workspaceLayout.opened = null;
	});

	afterEach(async () => {
		receive({ session: null }); // The session outlives the pane, as in the app.
		await unmount(pane);
		document.body.innerHTML = '';
	});

	it('starts nothing when it is on screen as SliderCAD starts, until the user asks', async () => {
		await mountPane();
		expect(sent).toEqual([]);
		expect(text()).toContain('Start a terminal in Mine.');
		button('Start Terminal')!.click();
		await tick();
		expect(sent).toMatchObject([{ type: 'start', library: 'mine' }]);
		receive({ session: null, error: 'Could not start zsh: no such file' });
		expect(text()).toContain('Could not start zsh');
		expect(button('Start Terminal')).toBeDefined();
		page.listener!.onError!('Lost the connection to the terminal.');
		flushSync();
		expect(text()).toContain('Lost the connection to the terminal.');
	});

	it('starts a shell when the user opens it', async () => {
		await mountPane();
		workspaceLayout.collapse(['terminal']);
		flushSync();
		studio.togglePane('terminal');
		flushSync();
		await tick();
		expect(sent).toMatchObject([{ type: 'start', library: 'mine' }]);
	});

	it('offers every library to start in, or the home folder without any', async () => {
		studio.config = { ...studio.config, libraries: [mine, work] };
		await mountPane();
		const libraries = document.querySelector<HTMLSelectElement>('.terminal-start select')!;
		expect(libraries.value).toBe('mine');
		libraries.value = 'work';
		libraries.dispatchEvent(new Event('change', { bubbles: true }));
		button('Start Terminal')!.click();
		await tick();
		expect(sent).toMatchObject([{ type: 'start', library: 'work' }]);
		receive({ session: null, error: 'No.' });
		studio.config = { ...studio.config, libraries: [] };
		flushSync();
		expect(text()).toContain('Start a terminal in your home folder.');
	});

	it('starts over, or in another library, from its menus', async () => {
		studio.config = { ...studio.config, libraries: [mine, work] };
		await mountPane({ session });
		expect(text()).toContain('zsh');
		button('Mine')!.click();
		await tick();
		expect(sent).toEqual([]);
		button('Work')!.click();
		await tick();
		expect(sent).toMatchObject([{ type: 'start', library: 'work' }]);
		receive({ session: { ...session, id: 1, library_id: 'work', library_name: 'Work' } });
		button('New Session')!.click();
		await tick();
		expect(sent[1]).toMatchObject({ type: 'start', library: 'work' });
	});

	it('shows the folder when there are no libraries', async () => {
		studio.config = { ...studio.config, libraries: [] };
		await mountPane({
			session: { ...session, library_id: undefined, library_name: undefined, folder: '/home/me' },
		});
		expect(document.querySelector('#terminal-pane .path-text')!.textContent).toBe('/home/me');
	});

	it('ends the shell, and offers a new one in place of the terminal', async () => {
		await mountPane({ session });
		button('End session')!.click();
		expect(sent).toEqual([{ type: 'stop' }]);
		receive({ session: { ...session, running: false, stopped: true, exit_code: 129 } });
		expect(text()).toContain('zsh has ended.');
		expect(button('End session')).toBeUndefined();
		expect(document.querySelector('#terminal-pane .alert')).toBeNull();
		expect(document.querySelector('.pty-terminal--idle')).not.toBeNull();
		button('New Terminal')!.click();
		await tick();
		expect(sent[1]).toMatchObject({ type: 'start', library: 'mine' });
	});

	it('leaves what a shell that failed printed, with a warning', async () => {
		await mountPane({ session });
		receive({ session: { ...session, running: false, exit_code: 2 } });
		expect(text()).toContain('zsh ended with an error (code 2).');
		expect(document.querySelector('.pty-terminal--failed')).not.toBeNull();
		expect(document.querySelector('.pty-terminal--idle')).toBeNull();
		expect(button('New Terminal')).toBeDefined();
	});

	it('takes the mark off its icon when it is opened', async () => {
		await mountPane({ session });
		workspaceLayout.collapse(['terminal']);
		flushSync();
		terminalSession.notice();
		expect(terminalSession.unseen).toBe(true);
		workspaceLayout.show('terminal');
		flushSync();
		expect(terminalSession.unseen).toBe(false);
	});

	it('types as any terminal does, with nothing for an AI agent', async () => {
		await mountPane({ session });
		const enter = new KeyboardEvent('keydown', { key: 'Enter', shiftKey: true, bubbles: true, cancelable: true });
		Object.defineProperty(enter, 'keyCode', { value: 13 });
		document.querySelector('textarea')!.dispatchEvent(enter);
		expect(input).toEqual(['\r']);
		paste({ files: [{}] });
		expect(input).toHaveLength(1);
		paste({ text: 'ls\n\x1b[201~pwd' });
		// Control characters are left out: they could end the paste early.
		expect(input.slice(1)).toEqual(['ls\r [201~pwd']);
	});
});
