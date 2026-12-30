import { flushSync } from 'svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { TerminalCommand } from './terminalSession.svelte';
import type { SharedCommand, StreamListener } from './terminalStream';
import type { Library, TerminalSessionInfo, TerminalState } from './types';

const sent: (TerminalCommand | SharedCommand)[] = [];
const typed: unknown[] = [];
const streams: string[] = [];
let page: StreamListener<TerminalState>;
let online = true;
vi.mock('./terminalStream', () => ({
	connectToStream: (name: string, listener: StreamListener<TerminalState>) => {
		streams.push(name);
		if (name === 'terminal') page = listener;
		return {
			input: (data: unknown) => online && typed.push(data) > 0,
			command: (command: TerminalCommand) => online && sent.push(command) > 0,
			close: () => {},
		};
	},
}));

const running: TerminalSessionInfo = {
	id: 0,
	shell_label: 'bash',
	library_id: 'mine',
	library_name: 'mine',
	folder: '/mine',
	started_at: 0,
	running: true,
	stopped: false,
	exit_code: 0,
};
const library = (id: string, read_only = false): Library => ({ id, name: id, path: `/${id}`, read_only });
const none = new Uint8Array();

async function setup() {
	vi.stubGlobal('chrome', { webview: { postMessage: () => {} } });
	vi.resetModules();
	const { terminalSession } = await import('./terminalSession.svelte');
	const { studio } = await import('./studioState.svelte');
	const { workspaceLayout } = await import('./workspaceLayout.svelte');
	studio.config = { ...studio.config, libraries: [library('mine'), library('reference', true), library('second')] };
	const terminal = {
		size: () => ({ cols: 80, rows: 24 }),
		write: vi.fn(),
		clear: vi.fn(),
		replay: vi.fn(),
		end: vi.fn(),
		focus: vi.fn(),
	};
	terminalSession.attach(terminal);
	flushSync();
	const openModel = (library_id: string) => (studio.activeModel = { library_id } as typeof studio.activeModel);
	/** What SliderCAD sends to every new connection. */
	const connect = (session: TerminalSessionInfo | null = null, history = none) => {
		page.onState({ session });
		page.onHistory(history);
	};
	return { terminalSession, studio, workspaceLayout, terminal, openModel, connect };
}

/** Commands go out once the page is laid out. */
const laidOut = () => new Promise((resolve) => setTimeout(resolve));

async function started() {
	await laidOut();
	return sent.filter((command) => command.type === 'start');
}

describe('terminalSession', () => {
	beforeEach(() => {
		sent.length = typed.length = streams.length = 0;
		online = true;
		localStorage.clear();
	});

	it('starts a shell once the user opens the pane, and not before', async () => {
		const { terminalSession, connect } = await setup();
		connect();
		expect(streams).toEqual(['terminal']);
		expect(await started()).toEqual([]);
		terminalSession.open();
		expect(await started()).toEqual([{ type: 'start', library: 'mine', cols: 80, rows: 24 }]);
	});

	it('waits to hear of a session from before the page reloaded, and goes back to it', async () => {
		const { terminalSession, connect } = await setup();
		terminalSession.open();
		void terminalSession.start();
		expect(await started()).toEqual([]);
		connect(running);
		expect(await started()).toEqual([]);
	});

	it('starts once, however often it is asked while it connects and starts', async () => {
		const { terminalSession, connect } = await setup();
		terminalSession.open();
		void terminalSession.start();
		connect();
		expect(terminalSession.starting).toBe(true);
		terminalSession.open();
		void terminalSession.start('second');
		expect(await started()).toHaveLength(1);
		page.onState({ session: running });
		expect(terminalSession.starting).toBe(false);
	});

	it('leaves a shell that runs or failed as it is, but opens a new one after a clean end', async () => {
		const { terminalSession, connect } = await setup();
		connect(running);
		terminalSession.open();
		page.onState({ session: { ...running, running: false, exit_code: 1 } });
		terminalSession.open();
		expect(await started()).toEqual([]);
		page.onState({ session: { ...running, id: 1 } });
		page.onState({ session: { ...running, id: 1, running: false } });
		expect(await started()).toEqual([]);
		terminalSession.open();
		expect(await started()).toHaveLength(1);
	});

	it('starts in the library of the open model, also a read-only one', async () => {
		const { terminalSession, openModel, connect } = await setup();
		openModel('reference');
		connect();
		terminalSession.open();
		expect(await started()).toMatchObject([{ library: 'reference' }]);
	});

	it('prefers the library the user picked, for one session', async () => {
		const { terminalSession, openModel, connect } = await setup();
		openModel('mine');
		connect();
		terminalSession.pickedLibraryId = 'second';
		void terminalSession.start();
		expect(await started()).toMatchObject([{ library: 'second' }]);
		page.onState({ session: { ...running, library_id: 'second' } });
		expect(terminalSession.library?.id).toBe('mine');
	});

	it('goes by the last session when no model is open, then by the first library', async () => {
		const { terminalSession, studio, connect } = await setup();
		connect();
		expect(terminalSession.library?.id).toBe('mine');
		page.onState({ session: { ...running, library_id: 'second' } });
		expect(terminalSession.library?.id).toBe('second');
		studio.config = { ...studio.config, libraries: [library('reference', true)] };
		expect(terminalSession.library?.id).toBe('reference');
	});

	it('leaves the folder to SliderCAD when there is no library', async () => {
		const { terminalSession, studio, connect } = await setup();
		studio.config = { ...studio.config, libraries: [] };
		connect();
		terminalSession.open();
		expect(await started()).toMatchObject([{ library: '' }]);
	});

	it('stops the shell and passes on its size', async () => {
		const { terminalSession, connect } = await setup();
		connect(running);
		await laidOut();
		sent.length = 0;
		terminalSession.stop();
		await terminalSession.resize();
		expect(sent).toEqual([{ type: 'stop' }, { type: 'resize', cols: 80, rows: 24 }]);
	});

	it('shows again what was printed when it reconnects, and tells the shell its size', async () => {
		const { terminal, connect } = await setup();
		connect(running);
		terminal.clear.mockClear();
		terminal.replay.mockClear();
		const history = Uint8Array.of(104, 105);
		connect(running, history);
		expect(terminal.replay).toHaveBeenCalledExactlyOnceWith(history);
		expect(terminal.clear).toHaveBeenCalledTimes(1);
		await laidOut();
		expect(sent[sent.length - 1]).toEqual({ type: 'resize', cols: 80, rows: 24 });
	});

	it.each([
		{ how: 'by exit', stopped: false, exit_code: 0 },
		{ how: 'from the pane', stopped: true, exit_code: 129 },
	])('clears the terminal of a shell ended $how', async ({ stopped, exit_code }) => {
		const { terminalSession, terminal, connect } = await setup();
		connect(running);
		terminal.clear.mockClear();
		page.onState({ session: { ...running, running: false, stopped, exit_code } });
		expect(terminal.clear).toHaveBeenCalledTimes(1);
		expect(terminal.end).toHaveBeenCalledTimes(1);
		expect([terminalSession.idle, terminalSession.failed]).toEqual([true, false]);
	});

	it('leaves the terminal of a shell that failed to be read', async () => {
		const { terminalSession, terminal, connect } = await setup();
		connect(running);
		terminal.clear.mockClear();
		page.onState({ session: { ...running, running: false, exit_code: 2 } });
		expect(terminal.clear).not.toHaveBeenCalled();
		expect(terminal.end).toHaveBeenCalledTimes(1);
		expect([terminalSession.idle, terminalSession.failed]).toEqual([false, true]);
	});

	it('says why a start failed, keeps the library picked, and can start again', async () => {
		const { terminalSession, connect } = await setup();
		connect();
		void terminalSession.start('second');
		await laidOut();
		page.onState({ session: null, error: 'The folder of second is missing: /second' });
		expect(terminalSession.error).toContain('missing');
		void terminalSession.start();
		expect(terminalSession.error).toBe('');
		expect(await started()).toMatchObject([{ library: 'second' }, { library: 'second' }]);
	});

	it('does not wait forever for a shell it could not ask for', async () => {
		const { terminalSession, connect } = await setup();
		connect();
		online = false;
		await terminalSession.start();
		expect(terminalSession.starting).toBe(false);
		expect(terminalSession.error).toContain('Could not reach the terminal stream');
	});

	it('marks the pane when the shell rings or ends out of sight', async () => {
		const { terminalSession, workspaceLayout, connect } = await setup();
		workspaceLayout.show('terminal');
		connect(running);
		terminalSession.notice();
		expect(terminalSession.unseen).toBe(false);
		workspaceLayout.collapse(['terminal']);
		terminalSession.notice();
		expect(terminalSession.unseen).toBe(true);
		terminalSession.unseen = false;
		page.onState({ session: { ...running, running: false } });
		expect(terminalSession.unseen).toBe(true);
	});

	it('gets nothing from Ask', async () => {
		const { terminalSession, workspaceLayout, connect } = await setup();
		const { agentSession } = await import('./agentSession.svelte');
		connect(running);
		await laidOut();
		sent.length = 0;
		agentSession.ask('Make a hook', 'mine');
		await laidOut();
		expect([sent, typed]).toEqual([[], []]);
		expect(terminalSession.starting).toBe(false);
		expect(workspaceLayout.isOnScreen('terminal')).toBe(false);
	});
});
