import { flushSync } from 'svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { AgentCommand } from './agentSession.svelte';
import type { AgentState } from './types';
import { collapsePanes } from './layout';
import type { Drop } from './paneDrop';
import type { SharedCommand, StreamListener } from './terminalStream';
import type { Library } from './types';

const sent: (AgentCommand | SharedCommand)[] = [];
let page: StreamListener<AgentState>;
let online = true;
vi.mock('./terminalStream', () => ({
	connectToStream: (_name: string, listener: StreamListener<AgentState>) => {
		page = listener;
		const send = (command: AgentCommand) => online && sent.push(command) > 0;
		return { input: () => online, command: send, close: () => {} };
	},
}));

const claude = { id: 'claude', label: 'Claude Code', can_continue: true, reloads_skills: true };
const codex = { id: 'codex', label: 'Codex', can_continue: true, reloads_skills: true };
const running = {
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
const found: AgentState = { looking: false, agents: [claude, codex], recent: ['claude'], session: null };
const library = (id: string, read_only = false): Library => ({ id, name: id, path: `/${id}`, read_only });

async function setup() {
	vi.stubGlobal('chrome', { webview: { postMessage: () => {} } });
	vi.resetModules();
	const { agentSession } = await import('./agentSession.svelte');
	const { studio } = await import('./studioState.svelte');
	const { workspaceLayout } = await import('./workspaceLayout.svelte');
	studio.config = { ...studio.config, libraries: [library('reference', true), library('mine'), library('second')] };
	const terminal = {
		size: () => ({ cols: 80, rows: 24 }),
		write: vi.fn(),
		clear: vi.fn(),
		replay: vi.fn(),
		end: vi.fn(),
		submit: vi.fn((_text: string, _wanted: () => boolean) => Promise.resolve(true)),
		focus: vi.fn(),
	};
	agentSession.attach(terminal);
	flushSync();
	return { agentSession, studio, workspaceLayout, terminal };
}

/** Commands go out once the page is laid out. */
const laidOut = () => new Promise((resolve) => setTimeout(resolve));

async function started() {
	await laidOut();
	return sent.filter((command) => command.type === 'start');
}

describe('agentSession', () => {
	beforeEach(() => {
		sent.length = 0;
		online = true;
		localStorage.clear();
	});

	it('starts the last agent once the user opens the pane, and not before', async () => {
		const { agentSession } = await setup();
		page.onState({ ...found, looking: true, agents: [] });
		page.onState(found);
		expect(await started()).toEqual([]);
		agentSession.open();
		expect(await started()).toEqual([
			{ type: 'start', agent: 'claude', library: 'mine', continue: false, cols: 80, rows: 24 },
		]);
	});

	it('waits for the agents to be found, and asks which when none was used before', async () => {
		const { agentSession } = await setup();
		agentSession.open();
		expect(await started()).toEqual([]);
		page.onState({ ...found, recent: [] });
		expect(await started()).toEqual([]);
		void agentSession.start('claude');
		expect(await started()).toHaveLength(1);
	});

	it('leaves a session that runs or ended as it is', async () => {
		const { agentSession } = await setup();
		page.onState({ ...found, session: running });
		agentSession.open();
		page.onState({ ...found, session: { ...running, running: false } });
		agentSession.open();
		expect(await started()).toEqual([]);
	});

	it('works in the library of the open model unless that is read-only', async () => {
		const { agentSession, studio } = await setup();
		const open = (library_id: string) => (studio.activeModel = { library_id } as typeof studio.activeModel);
		open('second');
		expect(agentSession.library?.id).toBe('second');
		open('reference');
		expect(agentSession.library?.id).toBe('mine');
		studio.config = { ...studio.config, libraries: [library('reference', true)] };
		expect(agentSession.library?.id).toBe('reference');
	});

	it('stays in the library of its session until the user picks another', async () => {
		const { agentSession, studio } = await setup();
		page.onState({ ...found, session: { ...running, library_id: 'second' } });
		studio.activeModel = { library_id: 'mine' } as typeof studio.activeModel;
		expect(agentSession.library?.id).toBe('second');
		void agentSession.start('claude', { libraryId: 'mine' });
		expect(await started()).toMatchObject([{ library: 'mine' }]);
		page.onState({ ...found, session: { ...running, id: 1 } });
		expect(agentSession.library?.id).toBe('mine');
	});

	it('continues a session in its own library, also while a request waits for another', async () => {
		const { agentSession } = await setup();
		page.onState({ ...found, session: { ...running, running: false } });
		agentSession.request = { text: 'Make a hook', libraryId: 'second' };
		void agentSession.start('claude', { resume: true });
		expect(await started()).toMatchObject([{ library: 'mine', continue: true }]);
	});

	it('does not take a library for later while an agent starts', async () => {
		const { agentSession } = await setup();
		page.onState(found);
		void agentSession.start('claude');
		void agentSession.start('claude', { libraryId: 'second' });
		expect(await started()).toHaveLength(1);
		expect(agentSession.library?.id).toBe('mine');
	});

	it('names the agents that were used, the latest first, and would ask the one that runs', async () => {
		const { agentSession } = await setup();
		page.onState({ ...found, recent: ['codex', 'gone', 'claude'] });
		expect(agentSession.recent.map(({ id }) => id)).toEqual(['codex', 'claude']);
		expect(agentSession.current?.id).toBe('codex');
		page.onState({ ...found, session: running });
		expect(agentSession.current?.id).toBe('claude');
	});

	it('clears the terminal for a new session and for a connection that repeats it', async () => {
		const { terminal } = await setup();
		page.onState({ ...found, session: running });
		expect(terminal.clear).toHaveBeenCalledTimes(1);
		page.onState({ ...found, session: { ...running, running: false, exit_code: 1 } });
		expect(terminal.clear).toHaveBeenCalledTimes(1);
		page.onState({ ...found, session: { ...running, id: 1 } });
		expect(terminal.clear).toHaveBeenCalledTimes(2);
		const history = Uint8Array.of(104, 105);
		page.onState({ ...found, session: { ...running, id: 1 } });
		page.onHistory(history);
		expect(terminal.replay).toHaveBeenCalledExactlyOnceWith(history);
		expect(terminal.clear).toHaveBeenCalledTimes(3);
		await laidOut();
		expect(sent[sent.length - 1]).toEqual({ type: 'resize', cols: 80, rows: 24 });
	});

	it('sends a request to a running agent, and keeps it for one that has to start', async () => {
		const { agentSession, terminal, workspaceLayout } = await setup();
		page.onState(found);
		agentSession.ask('Make a hook', 'second');
		expect(workspaceLayout.isOnScreen('agent')).toBe(true);
		expect(await started()).toMatchObject([{ library: 'second' }]);
		page.onState({ ...found, session: { ...running, library_id: 'second' } });
		expect(terminal.submit).not.toHaveBeenCalled();
		await agentSession.sendRequest();
		expect(terminal.submit).toHaveBeenLastCalledWith('Make a hook', expect.any(Function));
		expect(agentSession.request).toBeNull();

		agentSession.ask('Make a lid', 'mine');
		expect(terminal.submit).toHaveBeenLastCalledWith('Make a lid', expect.any(Function));
		expect(await started()).toHaveLength(1);
		expect(agentSession.request).toBeNull();
	});

	it('keeps a request that the agent did not take', async () => {
		const { agentSession, terminal } = await setup();
		page.onState({ ...found, session: running });
		terminal.submit.mockResolvedValueOnce(false);
		agentSession.ask('Make a hook', 'mine');
		await laidOut();
		expect(agentSession.request?.text).toBe('Make a hook');
		expect(agentSession.sending).toBe(false);
	});

	it('sends a request only to the session it was meant for', async () => {
		const { agentSession, terminal } = await setup();
		page.onState({ ...found, session: running });
		agentSession.ask('Make a hook', 'mine');
		const wanted = terminal.submit.mock.lastCall![1];
		expect(wanted()).toBe(true);
		page.onState({ ...found, session: { ...running, running: false } });
		expect(wanted()).toBe(false);
		page.onState({ ...found, session: { ...running, id: 1 } });
		expect(wanted()).toBe(false);
	});

	it('keeps a request made while another is sent', async () => {
		const { agentSession } = await setup();
		page.onState({ ...found, session: running });
		agentSession.ask('Make a hook', 'mine');
		agentSession.ask('Make a lid', 'mine');
		await laidOut();
		expect(agentSession.request?.text).toBe('Make a lid');
	});

	it('marks the pane when the agent ends out of sight', async () => {
		const { agentSession, workspaceLayout } = await setup();
		workspaceLayout.show('agent');
		page.onState({ ...found, session: running });
		agentSession.notice();
		expect(agentSession.unseen).toBe(false);
		workspaceLayout.collapse(['agent']);
		page.onState({ ...found, session: { ...running, running: false } });
		expect(agentSession.unseen).toBe(true);
	});

	it('marks no pane that is on screen, also while it is dragged to the dock', async () => {
		const { agentSession, workspaceLayout } = await setup();
		workspaceLayout.show('agent');
		const arrangement = collapsePanes(workspaceLayout.arrangement, ['agent']);
		workspaceLayout.drag = { panes: ['agent'], drop: { to: { place: 'dock' }, arrangement } as Drop };
		expect(workspaceLayout.isOnScreen('agent')).toBe(true);
		agentSession.notice();
		expect(agentSession.unseen).toBe(false);
		workspaceLayout.endDrag();
		expect(workspaceLayout.isOnScreen('agent')).toBe(false);
		agentSession.notice();
		expect(agentSession.unseen).toBe(true);
	});

	it('leaves the terminal to be read once the agent has failed, also after the page reloads', async () => {
		const { terminal } = await setup();
		page.onState({ ...found, session: running });
		page.onHistory(new Uint8Array());
		expect(terminal.end).not.toHaveBeenCalled();
		terminal.clear.mockClear();
		page.onState({ ...found, session: { ...running, running: false, exit_code: 1 } });
		expect(terminal.end).toHaveBeenCalledTimes(1);
		expect(terminal.clear).not.toHaveBeenCalled();
		page.onHistory(new Uint8Array());
		expect(terminal.end).toHaveBeenCalledTimes(2);
	});

	it.each([
		{ how: 'from the pane', stopped: true, exit_code: 129 },
		{ how: 'in its prompt', stopped: false, exit_code: 0 },
	])('clears the terminal of an agent ended $how, also after the page reloads', async ({ stopped, exit_code }) => {
		const { terminal } = await setup();
		page.onState({ ...found, session: running });
		terminal.clear.mockClear();
		page.onState({ ...found, session: { ...running, running: false, stopped, exit_code } });
		expect(terminal.clear).toHaveBeenCalledTimes(1);
		expect(terminal.end).toHaveBeenCalledTimes(1);
		terminal.replay.mockClear();
		page.onHistory(Uint8Array.of(104, 105));
		const last = (mock: { mock: { invocationCallOrder: number[] } }) => Math.max(...mock.mock.invocationCallOrder);
		expect(last(terminal.clear)).toBeGreaterThan(last(terminal.replay));
	});

	it('says so when a start does not reach SliderCAD, and can start again', async () => {
		const { agentSession } = await setup();
		page.onState(found);
		online = false;
		await agentSession.start('claude');
		expect(agentSession.starting).toBe(false);
		expect(agentSession.error).toContain('Could not reach the terminal stream');
		online = true;
		page.onOpen!();
		expect(agentSession.error).toBe('');
		void agentSession.start('claude');
		expect(await started()).toHaveLength(1);
	});

	it('shows what is wrong with the connection until that works again, also while an agent starts', async () => {
		const { agentSession } = await setup();
		page.onState(found);
		void agentSession.start('claude');
		for (const works of [() => page.onOpen!(), () => page.onState(found), () => page.onHistory(new Uint8Array())]) {
			page.onError!('Lost the connection');
			expect(agentSession.error).toBe('Lost the connection');
			works();
			expect(agentSession.error).toBe('');
		}
	});

	it('can start again after a start that failed', async () => {
		const { agentSession } = await setup();
		page.onState(found);
		void agentSession.start('claude');
		void agentSession.start('claude');
		expect(await started()).toHaveLength(1);
		page.onState({ ...found, error: 'The folder of Mine is missing: /mine' });
		expect(agentSession.error).toContain('missing');
		void agentSession.start('claude');
		expect(await started()).toHaveLength(2);
	});
});
