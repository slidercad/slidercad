import { tick } from 'svelte';
import { connectToAgent, type AgentConnection, type AgentState, type TerminalSize } from './agentStream';
import { studio } from './studioState.svelte';
import { workspaceLayout } from './workspaceLayout.svelte';

/** What the session needs of the terminal on the page. */
export interface AgentTerminal {
	/** Its size in the pane as that is laid out now. */
	size(): TerminalSize;
	write(output: Uint8Array): void;
	/** Clears the terminal, and whatever the last agent left set in it. */
	clear(): void;
	/** Shows what was printed before, without answering again what it asked the terminal. */
	replay(output: Uint8Array): void;
	/** Types text into the agent's prompt without sending it. */
	paste(text: string): void;
	focus(): void;
}

/** A request the user wants to give an agent that may not be running yet. */
interface Offer {
	text: string;
	libraryId: string;
}

/**
 * The AI Agent pane's one session. SliderCAD runs the agent, so it keeps working while the pane is
 * collapsed or the page reloads, and this only shows it.
 */
class AgentSession {
	private state = $state.raw<AgentState>({ looking: true, agents: [], preferred: '', session: null });
	/** Set from asking for a session until it runs or could not start. */
	starting = $state(false);
	/** Set when the agent rang or ended while its pane was not on screen. */
	unseen = $state(false);
	/** Waits here because an agent may first ask whether to trust the folder, which would swallow it. */
	offer = $state.raw<Offer | null>(null);

	looking = $derived(this.state.looking);
	agents = $derived(this.state.agents);
	session = $derived(this.state.session);
	error = $derived(this.starting ? '' : (this.state.error ?? ''));
	running = $derived(this.session?.running ?? false);

	/** The agent the user had last, if it is still there. */
	preferred = $derived(this.agents.find((agent) => agent.id === this.state.preferred));

	/**
	 * Where a new session works: the library of the open model, unless SliderCAD must not write there and
	 * there is another.
	 */
	library = $derived.by(() => {
		const libraries = studio.config.libraries ?? [];
		const byId = (id?: string) => libraries.find((library) => library.id === id);
		const open = byId(studio.activeModel?.library_id);
		const writable = open?.read_only ? undefined : open;
		return byId(this.offer?.libraryId) ?? writable ?? studio.writableLibraries[0] ?? open ?? libraries[0];
	});

	private terminal: AgentTerminal | undefined;
	private connection: AgentConnection | undefined;
	/** The user opened the pane, so their agent starts once it is known to be there. */
	private wanted = false;

	/** Connects a terminal to the agent. Call the result to disconnect it. */
	attach(terminal: AgentTerminal): () => void {
		this.terminal = terminal;
		const connection = connectToAgent({
			onState: (state) => this.receive(state),
			onHistory: (output) => {
				terminal.clear();
				terminal.replay(output);
				// Whatever was asked for before this connection may never have arrived.
				this.starting = false;
				if (this.running) void this.resize();
			},
			onOutput: (output) => terminal.write(output),
		});
		this.connection = connection;
		return () => {
			connection.close();
			this.terminal = this.connection = undefined;
		};
	}

	private receive(state: AgentState): void {
		const before = this.session;
		const isNew = state.session?.id !== before?.id;
		if (isNew) this.terminal?.clear();
		if (isNew || state.error) this.starting = false;
		if (!isNew && before?.running && !state.session?.running) this.notice();
		this.state = state;
		this.startWanted();
	}

	/** The user opened the pane: starts the agent they had last, unless there is a session to go back to. */
	open(): void {
		this.wanted = true;
		this.startWanted();
	}

	private startWanted(): void {
		if (!this.wanted || this.looking) return;
		this.wanted = false;
		// One that ended stays, to be read or continued, until there is something new to ask.
		const idle = !this.session || (!this.running && this.offer);
		if (idle && this.preferred) void this.start(this.preferred.id);
	}

	/** Starts an agent in place of the one that runs. */
	async start(agentId: string, { resume = false } = {}): Promise<void> {
		const { library, terminal, connection } = this;
		if (!library || !terminal || !connection || this.starting) return;
		this.starting = true;
		// The pane makes room for its toolbar first, so the agent starts at the size it will have.
		await tick();
		const command = { type: 'start', agent: agentId, library: library.id, continue: resume } as const;
		connection.command({ ...command, ...terminal.size() });
	}

	stop(): void {
		this.connection?.command({ type: 'stop' });
	}

	lookAgain(): void {
		this.connection?.command({ type: 'look' });
	}

	input(data: string | Uint8Array): void {
		this.connection?.input(data);
	}

	async resize(): Promise<void> {
		await tick();
		if (this.terminal) this.connection?.command({ type: 'resize', ...this.terminal.size() });
	}

	/** Marks the pane as having something new, unless the user is looking at it. */
	notice(): void {
		this.unseen = !workspaceLayout.isOnScreen('agent');
	}

	/** Types text into the agent's prompt, for the user to finish and send. */
	insert(text: string): void {
		this.terminal?.paste(text);
		this.terminal?.focus();
	}

	/** Shows the pane with a request for a library: in the prompt if an agent runs, or ready to insert. */
	ask(text: string, libraryId: string): void {
		studio.showTab('agent');
		if (this.running) {
			this.insert(text);
			return;
		}
		this.offer = { text, libraryId };
		this.open();
	}

	insertOffer(): void {
		if (this.offer) this.insert(this.offer.text);
		this.offer = null;
	}
}

export const agentSession = new AgentSession();
