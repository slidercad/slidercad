import { tick } from 'svelte';
import { connectToStream, type StreamConnection, type StreamName, type TerminalSize } from './terminalStream';
import { workspaceLayout } from './workspaceLayout.svelte';

/** What a session needs of the terminal on the page. */
export interface PageTerminal {
	/** Its size in the pane as that is laid out now. */
	size(): TerminalSize;
	write(output: Uint8Array): void;
	/** Clears the terminal, and whatever the last program left set in it. */
	clear(): void;
	/** Shows what was printed before, without answering again what it asked the terminal. */
	replay(output: Uint8Array): void;
	/** Leaves what is there to be read, once the program has ended. */
	end(): void;
	/**
	 * Types text and sends it once it shows in the prompt. False when it does not, or is no longer `wanted`,
	 * and is not sent. Only the AI agent's terminal has it: nothing else is typed for the user.
	 */
	submit?(text: string, wanted: () => boolean): Promise<boolean>;
	focus(): void;
}

interface SessionInfo {
	id: number;
	running: boolean;
	stopped: boolean;
	exit_code: number;
}

interface PaneState {
	session: SessionInfo | null;
	error?: string;
}

/** Whether a program ended because it was told to, here or in its own prompt, and not through an error. */
export function endedWell(session: { stopped: boolean; exit_code: number }): boolean {
	return session.stopped || session.exit_code === 0;
}

/**
 * The one session of a pane with a terminal. SliderCAD runs the program, so it keeps working while the pane is
 * collapsed or the page reloads, and this only shows it.
 */
export abstract class PaneSession<State extends PaneState, Command extends { type: string }> {
	protected state: State;
	/** Set from asking for a session until it runs or could not start. */
	starting = $state(false);
	/** Set when the program rang or ended while its pane was not on screen. */
	unseen = $state(false);

	session: State['session'] = $derived.by(() => this.state.session);
	/** What is wrong with the connection to SliderCAD, until that works again. */
	private streamError = $state('');
	error = $derived.by(() => this.streamError || (this.starting ? '' : (this.state.error ?? '')));
	running = $derived(this.session?.running ?? false);

	/** The session is over, and it is not known yet that another comes. */
	private ended = $derived(this.session !== null && !this.running && !this.starting);
	/** It ended with an error, so what it printed stays to be read. */
	failed = $derived(this.ended && this.session !== null && !endedWell(this.session));
	/** Nothing in the terminal to see, so what starts a session is in its place. */
	idle = $derived(!this.session || (this.ended && !this.failed));

	protected terminal: PageTerminal | undefined;
	protected connection: StreamConnection<Command> | undefined;
	/** Whether SliderCAD has said all there is to know about a session from before this connection. */
	protected connected = false;
	/** The user asked for a session, by opening the pane, that could not start yet. */
	protected wanted = false;

	constructor(
		readonly pane: StreamName,
		initial: State,
	) {
		this.state = $state.raw(initial);
	}

	/** Starts the session that is `wanted`, if that is possible by now and there is none to go back to. */
	protected abstract startWanted(): void;

	/** Connects a terminal to the program. Call the result to disconnect it. */
	attach(terminal: PageTerminal): () => void {
		this.terminal = terminal;
		const connection = connectToStream<State, Command>(this.pane, {
			onOpen: () => (this.streamError = ''),
			onError: (message) => (this.streamError = message),
			onState: (state) => {
				this.streamError = '';
				this.receive(state);
			},
			onHistory: (output) => {
				this.streamError = '';
				terminal.clear();
				terminal.replay(output);
				// Whatever was asked for before this connection may never have arrived.
				this.starting = false;
				if (this.running) void this.resize();
				else if (this.session) this.endTerminal(this.session);
				this.connected = true;
				this.startWanted();
			},
			onOutput: (output) => terminal.write(output),
		});
		this.connection = connection;
		return () => {
			connection.close();
			this.terminal = this.connection = undefined;
			this.connected = false;
			this.streamError = '';
		};
	}

	protected receive(state: State): void {
		const before = this.session;
		const isNew = state.session?.id !== before?.id;
		if (isNew) this.terminal?.clear();
		if (isNew || state.error) this.starting = false;
		if (!isNew && before?.running && !state.session?.running) {
			this.endTerminal(state.session);
			this.notice();
		}
		this.state = state;
		this.startWanted();
	}

	/**
	 * Some programs clear their screen as they end and some leave it, prompt and all. It is cleared for every
	 * one that ended as it should. What one printed that failed stays, as it may say why.
	 */
	private endTerminal(session: SessionInfo | null): void {
		if (session && endedWell(session)) this.terminal?.clear();
		this.terminal?.end();
	}

	/** The user opened the pane. */
	open(): void {
		this.wanted = true;
		this.startWanted();
	}

	/** Asks for a session in place of the one that runs, at the terminal's size. */
	protected async launch(command: Command): Promise<void> {
		const { terminal, connection } = this;
		if (!terminal || !connection) return;
		this.starting = true;
		// The pane makes room for its toolbar first, so the program starts at the size it will have.
		await tick();
		if (connection.command({ ...command, ...terminal.size() })) return;
		this.starting = false;
		this.streamError = 'Could not reach the terminal stream. Try again in a moment.';
	}

	stop(): void {
		this.connection?.command({ type: 'stop' });
	}

	input(data: string | Uint8Array): void {
		this.connection?.input(data);
	}

	async resize(): Promise<void> {
		await tick();
		if (this.terminal) this.connection?.command({ type: 'resize', ...this.terminal.size() });
	}

	/** Marks the pane as having something new, unless the user has it open. */
	notice(): void {
		this.unseen = !workspaceLayout.isOnScreen(this.pane);
	}
}
