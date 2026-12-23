import { flushSync } from 'svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { AgentCommand, AgentListener, AgentState } from './agentStream';
import type { Library } from './types';

const sent: AgentCommand[] = [];
let page: AgentListener;
vi.mock('./agentStream', () => ({
	connectToAgent: (listener: AgentListener) => {
		page = listener;
		return { input: () => {}, command: (command: AgentCommand) => sent.push(command), close: () => {} };
	},
}));

const claude = { id: 'claude', label: 'Claude Code', can_continue: true };
const running = {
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
const found: AgentState = { looking: false, agents: [claude], preferred: 'claude', session: null };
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
		paste: vi.fn(),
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
		page.onState({ ...found, preferred: '' });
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

	it('clears the terminal for a new session and for a connection that repeats it', async () => {
		const { terminal } = await setup();
		page.onState({ ...found, session: running });
		expect(terminal.clear).toHaveBeenCalledTimes(1);
		page.onState({ ...found, session: { ...running, running: false } });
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

	it('puts a request in the prompt of a running agent, and keeps it for one that has to start', async () => {
		const { agentSession, terminal, workspaceLayout } = await setup();
		page.onState(found);
		agentSession.ask('Make a hook', 'second');
		expect(workspaceLayout.isOnScreen('agent')).toBe(true);
		expect(await started()).toMatchObject([{ library: 'second' }]);
		expect(terminal.paste).not.toHaveBeenCalled();
		page.onState({ ...found, session: { ...running, library_id: 'second' } });
		agentSession.insertOffer();
		expect(terminal.paste).toHaveBeenLastCalledWith('Make a hook');
		expect(agentSession.offer).toBeNull();

		agentSession.ask('Make a lid', 'mine');
		expect(terminal.paste).toHaveBeenLastCalledWith('Make a lid');
		expect(await started()).toHaveLength(1);
	});

	it('marks the pane when the agent ends out of sight', async () => {
		const { agentSession, workspaceLayout } = await setup();
		workspaceLayout.show('agent');
		page.onState({ ...found, session: running });
		agentSession.notice();
		expect(agentSession.unseen).toBe(false);
		workspaceLayout.collapse('agent');
		page.onState({ ...found, session: { ...running, running: false } });
		expect(agentSession.unseen).toBe(true);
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
