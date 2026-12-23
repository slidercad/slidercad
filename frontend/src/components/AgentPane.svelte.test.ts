import { flushSync, mount, tick, unmount } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { AgentCommand, AgentListener, AgentState } from '../lib/agentStream';

const { sent, page } = vi.hoisted(() => {
	// Only the desktop app's window has this pane, which is settled as the modules load.
	Object.assign(globalThis, { chrome: { webview: { postMessage: () => {} } } });
	return { sent: [] as AgentCommand[], page: {} as { listener?: AgentListener } };
});

vi.mock('../lib/agentStream', () => ({
	connectToAgent: (listener: AgentListener) => {
		page.listener = listener;
		return { input: () => {}, command: (command: AgentCommand) => sent.push(command), close: () => {} };
	},
}));

const terminal = {
	size: () => ({ cols: 80, rows: 24 }),
	write: () => {},
	clear: () => {},
	replay: () => {},
	submit: () => Promise.resolve(true),
	focus: () => {},
};
vi.mock('./AgentTerminal.svelte', async () => {
	const { agentSession } = await import('../lib/agentSession.svelte');
	return { default: () => void agentSession.attach(terminal) };
});

import { studio } from '../lib/studioState.svelte';
import { workspaceLayout } from '../lib/workspaceLayout.svelte';
import AgentPane from './AgentPane.svelte';

const claude = { id: 'claude', label: 'Claude Code', can_continue: true };
const cursor = { id: 'cursor', label: 'Cursor', can_continue: false };
const mine = { id: 'mine', name: 'Mine', path: '/mine' };
const session = {
	id: 0,
	agent_id: 'claude',
	agent_label: 'Claude Code',
	can_continue: true,
	library_id: 'mine',
	library_name: 'Mine',
	folder: '/mine',
	running: true,
	stopped: false,
	exit_code: 0,
};
const state = (changes: Partial<AgentState>): AgentState => ({
	looking: false,
	agents: [claude, cursor],
	recent: [],
	session: null,
	...changes,
});

describe('AgentPane', () => {
	let pane: Record<string, unknown>;
	const text = () => document.querySelector('#agent-pane')!.textContent!.replace(/\s+/g, ' ');
	const button = (name: string) =>
		[...document.querySelectorAll<HTMLButtonElement>('#agent-pane button')].find(
			(each) => (each.getAttribute('aria-label') ?? each.textContent?.trim()) === name,
		);
	const receive = (changes: Partial<AgentState>) => {
		page.listener!.onState(state(changes));
		flushSync();
	};

	beforeEach(async () => {
		sent.length = 0;
		page.listener = undefined;
		studio.hasDesktop = true;
		studio.config = { ...studio.config, libraries: [mine] };
		workspaceLayout.show('agent');
		pane = mount(AgentPane, { target: document.body });
		await vi.waitFor(() => expect(page.listener).toBeDefined());
		page.listener!.onHistory(new Uint8Array());
	});

	afterEach(async () => {
		receive({}); // The session outlives the pane, as in the app.
		await unmount(pane);
		document.body.innerHTML = '';
	});

	it('offers the agents found, and starts the one picked', async () => {
		receive({});
		expect(text()).toContain('Start your AI agent in Mine');
		button('Start Cursor')!.click();
		await tick();
		expect(sent).toEqual([
			{ type: 'start', agent: 'cursor', library: 'mine', continue: false, cols: 80, rows: 24 },
		]);
		receive({ error: 'Could not start Cursor: no such file' });
		expect(text()).toContain('Could not start Cursor');
	});

	it('starts nothing by itself when it is on screen as SliderCAD starts', async () => {
		receive({ recent: ['claude'] });
		await tick();
		expect(sent).toEqual([]);
		workspaceLayout.collapse('agent');
		flushSync();
		workspaceLayout.show('agent');
		flushSync();
		await tick();
		expect(sent).toMatchObject([{ type: 'start', agent: 'claude' }]);
	});

	it('changes the agent and the library from its menu, which has only the agents that were used', async () => {
		const downloaded = { id: 'downloaded', name: 'Downloaded', path: '/downloaded', read_only: true };
		studio.config = {
			...studio.config,
			libraries: [mine, downloaded, { id: 'work', name: 'Work', path: '/work' }],
		};
		receive({ session, recent: ['claude'] });
		expect(button('Cursor')).toBeUndefined();
		expect(button('Downloaded')).toBeUndefined();
		button('Claude Code')!.click();
		button('Mine')!.click();
		await tick();
		expect(sent).toEqual([]);
		button('Work')!.click();
		await tick();
		expect(sent).toMatchObject([{ type: 'start', agent: 'claude', library: 'work' }]);
		receive({ session: { ...session, id: 1, library_id: 'work', library_name: 'Work' }, recent: ['claude'] });

		button('Other Agents…')!.click();
		flushSync();
		const libraries = document.querySelector<HTMLSelectElement>('.agent-start select')!;
		expect(libraries.value).toBe('work');
		libraries.value = 'mine';
		libraries.dispatchEvent(new Event('change', { bubbles: true }));
		button('Start Cursor')!.click();
		await tick();
		expect(sent[1]).toMatchObject({ type: 'start', agent: 'cursor', library: 'mine' });
		expect(document.querySelector('.agent-start')).toBeNull();
	});

	it('asks for a change to the open model as it is on screen, unless its library is read-only', () => {
		studio.activeModel = { name: 'Bin', path: '/mine/bin.py', library_id: 'mine' } as typeof studio.activeModel;
		receive({ session });
		button('Edit Model…')!.click();
		expect(studio.agentPrompt).toEqual({
			libraryId: 'mine',
			model: { name: 'Bin', path: '/mine/bin.py', values: 'its default values' },
		});
		studio.agentPrompt = null;
		studio.config = { ...studio.config, libraries: [{ ...mine, read_only: true }] };
		flushSync();
		expect(button('Edit Model…')!.disabled).toBe(true);
		studio.activeModel = null;
	});

	it('says how to get an agent when there is none', () => {
		receive({ agents: [] });
		expect(text()).toContain('No AI agent found');
		button('Look for Agents')!.click();
		expect(sent).toEqual([{ type: 'look' }]);
	});

	it('stops a session, and offers to go on once it has ended', async () => {
		receive({ session });
		button('Stop')!.click();
		expect(sent).toEqual([{ type: 'stop' }]);
		receive({ session: { ...session, running: false, exit_code: 2 } });
		expect(text()).toContain('Claude Code ended with an error (code 2).');
		expect(button('Stop')!.disabled).toBe(true);
		button('Continue')!.click();
		await tick();
		expect(sent[1]).toMatchObject({ type: 'start', agent: 'claude', continue: true });
	});
});
