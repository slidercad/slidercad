import { tick } from 'svelte';
import { connectToAgent, type AgentConnection, type TerminalSize } from './agentStream';
import type { AgentState } from './types';
import { studio } from './studioState.svelte';
import { workspaceLayout } from './workspaceLayout.svelte';

/** What the session needs of the terminal on the page. */
interface AgentTerminal {
	/** Its size in the pane as that is laid out now. */
	size(): TerminalSize;
	write(output: Uint8Array): void;
	/** Clears the terminal, and whatever the last agent left set in it. */
	clear(): void;
	/** Shows what was printed before, without answering again what it asked the terminal. */
	replay(output: Uint8Array): void;
	/** Leaves what is there to be read, once the agent has ended. */
	end(): void;
	/**
	 * Types text and sends it once it shows in the prompt. False when it does not, or is no longer `wanted`,
	 * and is not sent.
	 */
	submit(text: string, wanted: () => boolean): Promise<boolean>;
	focus(): void;
}

/** A request the agent has not had yet. */
interface Request {
	text: string;
	libraryId: string;
}

/** Whether an agent ended because it was told to, here or in its own prompt, and not through an error. */
export function endedWell(session: { stopped: boolean; exit_code: number }): boolean {
	return session.stopped || session.exit_code === 0;
}

/**
 * The AI Agent pane's one session. SliderCAD runs the agent, so it keeps working while the pane is
 * collapsed or the page reloads, and this only shows it.
 */
class AgentSession {
	private state = $state.raw<AgentState>({ looking: true, agents: [], recent: [], session: null });
	/** Set from asking for a session until it runs or could not start. */
	starting = $state(false);
	/** Set when the agent rang or ended while its pane was not on screen. */
	unseen = $state(false);
	/** Waits here while the agent starts, as it may first ask whether to trust the folder. */
	request = $state.raw<Request | null>(null);
	/** Set while it is typed into the prompt. */
	sending = $state(false);
	/** The library the user picked for the next session, '' for the one it would have anyway. */
	pickedLibraryId = $state('');

	looking = $derived(this.state.looking);
	agents = $derived(this.state.agents);
	session = $derived(this.state.session);
	error = $derived(this.starting ? '' : (this.state.error ?? ''));
	running = $derived(this.session?.running ?? false);

	/** The agents the user has run and still has, the latest first. */
	recent = $derived(this.state.recent.flatMap((id) => this.agents.find((agent) => agent.id === id) ?? []));
	/** Every agent found, those the user has run before the others. */
	byLastUse = $derived([...new Set([...this.recent, ...this.agents])]);
	/** The agent that has a request, or would start for one. None before the user picked one. */
	current = $derived(this.agents.find((agent) => agent.id === this.session?.agent_id) ?? this.recent[0]);

	/**
	 * Where a new session works: where the last one did, or else the library of the open model, unless
	 * SliderCAD must not write there and there is another.
	 */
	library = $derived.by(() => {
		const libraries = studio.config.libraries ?? [];
		const byId = (id?: string) => libraries.find((library) => library.id === id);
		const open = byId(studio.activeModel?.library_id);
		const writable = open?.read_only ? undefined : open;
		return (
			byId(this.pickedLibraryId)
			?? byId(this.request?.libraryId)
			?? byId(this.session?.library_id)
			?? writable
			?? studio.writableLibraries[0]
			?? open
			?? libraries[0]
		);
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
				else if (this.session) this.endTerminal(this.session);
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
		if (!isNew && before?.running && !state.session?.running) {
			this.endTerminal(state.session);
			this.notice();
		}
		this.state = state;
		this.startWanted();
	}

	/**
	 * Some agents clear their screen as they end and some leave it, prompt and all. It is cleared for every
	 * one that ended as it should. What one printed that failed stays, as it may say why.
	 */
	private endTerminal(session: AgentState['session']): void {
		if (session && endedWell(session)) this.terminal?.clear();
		this.terminal?.end();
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
		const idle = !this.session || (!this.running && this.request);
		if (idle && this.current) void this.start(this.current.id);
	}

	/** Starts an agent in place of the one that runs, or resumes its last conversation where that was. */
	async start(agentId: string, { resume = false, libraryId = '' } = {}): Promise<void> {
		if (this.starting) return;
		const picked = resume ? this.session?.library_id : libraryId;
		if (picked) this.pickedLibraryId = picked;
		const { library, terminal, connection } = this;
		if (!library || !terminal || !connection) return;
		this.starting = true;
		this.pickedLibraryId = '';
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

	/** Marks the pane as having something new, unless the user has it open. */
	notice(): void {
		this.unseen = !workspaceLayout.isOpen('agent');
	}

	/** Shows the pane and sends the agent a request about a library, or starts one to send it to. */
	ask(text: string, libraryId: string): void {
		studio.showTab('agent');
		this.request = { text, libraryId };
		if (this.running) void this.sendRequest();
		else this.open();
	}

	/** Sends the request that waits. It stays when the agent does not take it, as while that asks something. */
	async sendRequest(): Promise<void> {
		const { request, terminal, session } = this;
		if (!request || !terminal || this.sending) return;
		this.sending = true;
		terminal.focus();
		// Another session may start meanwhile, and ask something first.
		const sent = await terminal.submit(request.text, () => this.running && this.session?.id === session?.id);
		this.sending = false;
		// The user may have asked for something else meanwhile.
		if (sent && this.request === request) this.request = null;
	}
}

export const agentSession = new AgentSession();
