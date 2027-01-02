import { flushSync, mount, tick, unmount } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { AgentCommand } from '../lib/agentSession.svelte';
import type { SharedCommand, StreamListener } from '../lib/terminalStream';
import type { AgentState } from '../lib/types';

const { sent, page } = vi.hoisted(() => {
	// Only the desktop app's window has this pane, which is settled as the modules load.
	Object.assign(globalThis, { chrome: { webview: { postMessage: () => {} } } });
	return { sent: [] as (AgentCommand | SharedCommand)[], page: {} as { listener?: StreamListener<AgentState> } };
});

vi.mock('../lib/terminalStream', () => ({
	connectToStream: (_name: string, listener: StreamListener<AgentState>) => {
		page.listener = listener;
		return { input: () => true, command: (command: AgentCommand) => sent.push(command) > 0, close: () => {} };
	},
}));

const terminal = {
	size: () => ({ cols: 80, rows: 24 }),
	write: () => {},
	clear: () => {},
	replay: () => {},
	end: () => {},
	submit: () => Promise.resolve(true),
	focus: () => {},
};
vi.mock('./AgentTerminal.svelte', async () => {
	const { agentSession } = await import('../lib/agentSession.svelte');
	return { default: () => void agentSession.attach(terminal) };
});

import { agentSession } from '../lib/agentSession.svelte';
import * as api from '../lib/api';
import type { Arrangement, PaneId } from '../lib/layout';
import { studio } from '../lib/studioState.svelte';
import type { SkillsStatusResponse } from '../lib/types';
import { workspaceLayout } from '../lib/workspaceLayout.svelte';
import AgentPane from './AgentPane.svelte';

const claude = { id: 'claude', label: 'Claude Code', can_continue: true, reloads_skills: true };
const cursor = { id: 'cursor', label: 'Cursor', can_continue: false, reloads_skills: false };
const mine = { id: 'mine', name: 'Mine', path: '/mine' };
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
const state = (changes: Partial<AgentState>): AgentState => ({
	looking: false,
	agents: [claude, cursor],
	recent: [],
	session: null,
	...changes,
});

/** Three columns, which a narrow window folds the AI agent's out of. */
const sideBySide = (): Arrangement => ({
	left: [{ width: 280, slots: [{ height: 1, panes: ['explorer'] }] }],
	right: [
		{ width: 360, slots: [{ height: 1, panes: ['params', 'readme'] }] },
		{ width: 520, slots: [{ height: 1, panes: ['agent'] }] },
	],
});

describe('AgentPane', () => {
	let pane: Record<string, unknown>;
	const text = () => document.querySelector('#agent-pane')!.textContent!.replace(/\s+/g, ' ');
	const button = (name: string) =>
		[...document.querySelectorAll<HTMLButtonElement>('#agent-pane button')].find(
			(each) => (each.getAttribute('aria-label') ?? each.textContent?.trim()) === name,
		);
	const menuOf = (label: string) => document.querySelector(`#agent-pane [aria-label^="${label}: "] + ul`)!;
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
		agentSession.pickedAgentId = agentSession.pickedLibraryId = '';
		await unmount(pane);
		document.body.innerHTML = '';
	});

	it('offers the first agent found, and starts the one picked', async () => {
		receive({});
		expect(button('Start Claude Code')).toBeDefined();
		expect(document.querySelector('#agent-pane [aria-label="Library: Mine"]')).not.toBeNull();
		button('Cursor')!.click();
		await tick();
		expect(sent).toEqual([]);
		expect(document.querySelector('#agent-pane [aria-label="Agent: Cursor"]')).not.toBeNull();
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
		workspaceLayout.collapse(['agent']);
		flushSync();
		workspaceLayout.show('agent');
		flushSync();
		await tick();
		expect(sent).toMatchObject([{ type: 'start', agent: 'claude' }]);
	});

	it('changes the agent and the library from their menus, which have every agent found', async () => {
		const downloaded = { id: 'downloaded', name: 'Downloaded', path: '/downloaded', read_only: true };
		studio.config = {
			...studio.config,
			libraries: [mine, downloaded, { id: 'work', name: 'Work', path: '/work' }],
		};
		receive({ session, recent: ['claude'] });
		expect(button('Downloaded')).toBeUndefined();
		button('Claude Code')!.click();
		button('Mine')!.click();
		await tick();
		expect(sent).toEqual([]);
		button('Work')!.click();
		await tick();
		expect(sent).toMatchObject([{ type: 'start', agent: 'claude', library: 'work' }]);
		receive({ session: { ...session, id: 1, library_id: 'work', library_name: 'Work' }, recent: ['claude'] });

		button('Cursor')!.click();
		await tick();
		expect(sent[1]).toMatchObject({ type: 'start', agent: 'cursor', library: 'work' });
		button('Look for Agents')!.click();
		expect(sent[2]).toEqual({ type: 'look' });
	});

	it('starts the first session in the library picked', async () => {
		studio.config = { ...studio.config, libraries: [mine, { id: 'work', name: 'Work', path: '/work' }] };
		receive({});
		expect(document.querySelector('#agent-pane [aria-label="Library: Mine"]')).not.toBeNull();
		button('Work')!.click();
		await tick();
		expect(sent).toEqual([]);
		expect(document.querySelector('#agent-pane [aria-label="Library: Work"]')).not.toBeNull();
		button('Start Claude Code')!.click();
		await tick();
		expect(sent).toMatchObject([{ type: 'start', agent: 'claude', library: 'work' }]);
	});

	it('offers the agent used last, and starts another that is picked when the pane is opened again', async () => {
		receive({ recent: ['cursor'] });
		expect(button('Start Cursor')).toBeDefined();
		button('Claude Code')!.click();
		workspaceLayout.collapse(['agent']);
		flushSync();
		workspaceLayout.show('agent');
		flushSync();
		await tick();
		expect(sent).toMatchObject([{ type: 'start', agent: 'claude' }]);
	});

	it('says which program an agent is, and which one failed', () => {
		const program = { version: '2.1.0 (Claude Code)', path: '~/.local/bin/claude' };
		const details = '2.1.0 (Claude Code) · ~/.local/bin/claude';
		const agents = [{ ...claude, ...program }, cursor];
		receive({ agents });
		expect(button('Start Claude Code')!.title).toBe(details);
		expect(button('Claude Code')!.title).toBe(details);
		expect(button('Cursor')!.hasAttribute('title')).toBe(false);

		const ran = { ...session, agent_version: program.version, agent_path: program.path };
		receive({ agents, session: ran });
		expect(document.querySelector<HTMLElement>('[aria-label="Agent: Claude Code"]')!.title).toBe(
			`Claude Code · ${details}`,
		);
		expect(button('Claude Code')!.title).toBe(`New session · ${details}`);
		expect(button('Cursor')!.title).toBe('New session');
		expect(text()).not.toContain(details);

		receive({ agents, session: { ...ran, running: false, exit_code: 2 } });
		expect(document.querySelector('#agent-pane .alert .hint')!.textContent).toBe(details);
		receive({ agents, session: { ...session, running: false, exit_code: 2 } });
		expect(document.querySelector('#agent-pane .alert .hint')).toBeNull();
	});

	it('says how to get an agent when there is none', () => {
		receive({ agents: [] });
		expect(text()).toContain('No AI agent found');
		expect(document.querySelector('#agent-pane .terminal-toolbar')).toBeNull();
		button('Look for Agents')!.click();
		expect(sent).toEqual([{ type: 'look' }]);
	});

	describe('an old version of the skill', () => {
		const opened = Date.parse('2026-12-23T08:58:35Z');
		const skills = (status: 'update_available' | 'up_to_date', installed_at: string) => {
			const copy = { path: '', display_path: '', detected: true, reads_shared: false, status, installed_at };
			return {
				embedded_hash: 'new',
				targets: ['claude', 'cursor'].map((id) => ({ ...copy, id, label: id })),
			} as SkillsStatusResponse;
		};
		const old = () => skills('update_available', '2026-12-21T18:42:00Z');
		const updated = () => skills('up_to_date', '2026-12-23T09:00:15Z');
		const install = vi.spyOn(api, 'installSkills');
		const outOfDate = 'SliderCAD skill is out of date';
		const startNew = 'SliderCAD skill updated. Start a new session to use it.';

		beforeEach(() => {
			install.mockReset();
			studio.skillsStatus = old();
		});
		afterEach(() => {
			vi.useRealTimers();
			studio.skillsStatus = null;
		});

		it('is updated from the pane, which is all that an agent needs that notices the change', async () => {
			vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
			receive({ session: { ...session, started_at: opened }, recent: ['claude'] });
			expect(text()).toContain(`Claude Code's ${outOfDate}`);
			install.mockResolvedValue({ ok: true, results: [], status: updated() });
			button('Update')!.click();
			await vi.waitFor(() => expect(text()).not.toContain(outOfDate));
			expect(install).toHaveBeenCalledWith(['claude', 'cursor']);
			expect(text()).toContain('SliderCAD skill updated. Claude Code uses it from your next message.');
			expect(text()).not.toContain(startNew);
			vi.advanceTimersByTime(6000);
			flushSync();
			expect(text()).not.toContain('skill updated');
		});

		it('takes a new session for an agent that does not notice', async () => {
			const running = { ...session, agent_id: 'cursor', agent_label: 'Cursor', started_at: opened };
			receive({ session: running, recent: ['cursor'] });
			install.mockResolvedValue({ ok: true, results: [], status: updated() });
			button('Update')!.click();
			await vi.waitFor(() => expect(text()).toContain(startNew));
			expect(text().match(/skill updated/g)).toHaveLength(1);
			button('New Session')!.click();
			await tick();
			expect(sent).toMatchObject([{ type: 'start', agent: 'cursor', continue: false }]);
			receive({ session: { ...running, id: 1, started_at: Date.parse('2026-12-23T09:01:00Z') } });
			expect(text()).not.toContain(startNew);
		});

		it('says why an update failed, and stays closed once dismissed', async () => {
			receive({ session, recent: ['claude'] });
			install.mockRejectedValue(new Error('the folder is read-only'));
			vi.spyOn(api, 'getSkillsStatus').mockResolvedValue(old());
			button('Update')!.click();
			await vi.waitFor(() => expect(text()).toContain('Could not update the skill: the folder is read-only'));
			expect(text()).toContain(outOfDate);
			document
				.querySelectorAll<HTMLButtonElement>('[aria-label="Dismiss notification"]')
				.forEach((b) => b.click());
			flushSync();
			expect(text()).not.toContain('skill');
		});

		it('is not mentioned before the user has picked an agent', () => {
			receive({});
			expect(text()).not.toContain(outOfDate);
		});
	});

	it('starts over from the menu while the agent runs, and from the pane once it has ended', async () => {
		const menu = () => menuOf('Agent').textContent;
		receive({ session });
		expect(menu()).toContain('Resume Last Session');
		button('New Session')!.click();
		await tick();
		expect(sent).toMatchObject([{ type: 'start', agent: 'claude', continue: false }]);

		receive({ session: { ...session, id: 1 } });
		expect(document.querySelector('.pty-terminal--failed')).toBeNull();
		button('End session')!.click();
		expect(sent[1]).toEqual({ type: 'stop' });
		receive({ session: { ...session, id: 1, running: false, exit_code: 2 } });
		expect(text()).toContain('Claude Code ended with an error (code 2).');
		expect(button('End session')).toBeUndefined();
		expect(document.querySelector('.pty-terminal--failed')).not.toBeNull();
		expect(menu()).not.toContain('Session');
		expect(button('New Session')).toBeDefined();
		button('Resume Last Session')!.click();
		await tick();
		expect(sent[2]).toMatchObject({ type: 'start', agent: 'claude', continue: true });
	});

	it('offers to go on in place of the terminal, with no warning, once the user has ended the agent', () => {
		receive({ session: { ...session, running: false, stopped: true, exit_code: 129 } });
		const next = document.querySelector('.terminal-start')!;
		expect(next.textContent).toContain('Claude Code has ended.');
		expect([...next.querySelectorAll('button')].map((each) => each.textContent!.trim())).toEqual([
			'Resume Last Session',
			'New Session',
		]);
		expect(document.querySelector('#agent-pane .alert')).toBeNull();
		// Shown, it would lie over the buttons and take their clicks.
		expect(document.querySelector('.pty-terminal--idle')).not.toBeNull();
		receive({ session: { ...session, can_continue: false, running: false } });
		expect(button('Resume Last Session')).toBeUndefined();
		expect(button('New Session')).toBeDefined();
	});

	it('has the library in use in its menu, also when it may write to none', () => {
		studio.config = { ...studio.config, libraries: [{ ...mine, read_only: true }] };
		receive({ recent: ['claude'], session });
		expect(menuOf('Library').textContent!.trim()).toBe('Mine');
	});

	it('starts nothing when a wider window gives it a place of its own', async () => {
		workspaceLayout.width = 1000;
		workspaceLayout.setArrangement(sideBySide());
		workspaceLayout.bringToFront('params');
		receive({ recent: ['claude'] });
		sent.length = 0;

		expect(workspaceLayout.isOnScreen('agent')).toBe(false);
		workspaceLayout.width = 1920;
		await tick();
		await tick();
		expect(workspaceLayout.isOnScreen('agent')).toBe(true);
		expect(sent).toEqual([]);
	});

	it('starts nothing when it only comes into view with other panes', async () => {
		workspaceLayout.width = 1920;
		receive({ recent: ['claude'] });
		const comesUp = async (how: () => void) => {
			flushSync();
			expect(workspaceLayout.isOnScreen('agent')).toBe(false);
			sent.length = 0;
			how();
			flushSync();
			await new Promise((resolve) => setTimeout(resolve)); // a start would have been sent by now
			expect(workspaceLayout.isOnScreen('agent')).toBe(true);
			expect(sent).toEqual([]);
		};
		const [explorer] = sideBySide().left;
		const behindParams = { width: 360, slots: [{ height: 1, panes: ['params', 'agent'] as PaneId[] }] };
		workspaceLayout.setArrangement({ left: [explorer], right: [behindParams] });
		workspaceLayout.bringToFront('params');
		await comesUp(() => workspaceLayout.collapse(['params']));

		workspaceLayout.setArrangement(sideBySide());
		workspaceLayout.toggleAll();
		await comesUp(() => workspaceLayout.toggleAll());

		workspaceLayout.collapse(['params', 'readme', 'agent']);
		await comesUp(() => workspaceLayout.show('params'));

		workspaceLayout.collapse(['agent']);
		studio.showTab('agent');
		flushSync();
		await tick();
		expect(sent).toMatchObject([{ type: 'start', agent: 'claude' }]);
	});

	it('opens Ask for the open model, or for a new model when none is open', () => {
		studio.activeModel = null;
		studio.agentPrompt = null;
		receive({});

		button('Ask')!.click();
		flushSync();
		expect(studio.agentPrompt).toEqual({ kind: 'new-model', libraryId: 'mine' });

		studio.activeModel = {
			id: 'mine/bracket',
			local_id: 'bracket',
			library_id: 'mine',
			library_name: 'Mine',
			folders: [],
			folder_labels: [],
			name: 'Bracket',
			path: '/mine/bracket/bracket.py',
			rel_path: 'bracket/bracket.py',
			parametric: true,
			description: '',
			params_class: 'BracketParams',
			entrypoint: 'create',
			dir: '/mine/bracket',
		};
		flushSync();

		button('Ask')!.click();
		flushSync();
		expect(studio.agentPrompt).toEqual({ kind: 'open-model', modelId: 'mine/bracket', libraryId: 'mine' });

		studio.activeModel = null;
		studio.agentPrompt = null;
	});
});
