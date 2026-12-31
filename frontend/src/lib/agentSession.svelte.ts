import { PaneSession } from './paneSession.svelte';
import { studio } from './studioState.svelte';
import type { AgentState } from './types';

export type AgentCommand = { type: 'look' } | { type: 'start'; agent: string; library: string; continue: boolean };

/** A request the agent has not had yet. */
interface Request {
	text: string;
	libraryId: string;
}

/** The AI Agent pane's one session. */
class AgentSession extends PaneSession<AgentState, AgentCommand> {
	/** Waits here while the agent starts, as it may first ask whether to trust the folder. */
	request = $state.raw<Request | null>(null);
	/** Set while it is typed into the prompt. */
	sending = $state(false);
	/** The agent and the library the user picked for the next session, '' for the ones it would have anyway. */
	pickedAgentId = $state('');
	pickedLibraryId = $state('');

	looking = $derived(this.state.looking);
	agents = $derived(this.state.agents);

	/** The agents the user has run and still has, the latest first. */
	recent = $derived(this.state.recent.flatMap((id) => this.agents.find((agent) => agent.id === id) ?? []));
	/** Every agent found, those the user has run before the others. */
	byLastUse = $derived([...new Set([...this.recent, ...this.agents])]);
	/** The agent that has a request, or would start for one. None before the user picked one. */
	current = $derived(
		this.agents.find((agent) => agent.id === (this.session?.agent_id ?? this.pickedAgentId)) ?? this.recent[0],
	);
	/** The agent that the pane offers to start, when there is any. */
	offered = $derived(this.current ?? this.agents[0]);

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

	constructor() {
		super('agent', { looking: true, agents: [], recent: [], session: null });
	}

	/** Starts the agent the user had last, unless there is a session to go back to. */
	protected startWanted(): void {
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
		const { library } = this;
		if (!library || !this.terminal) return;
		this.pickedLibraryId = '';
		await this.launch({ type: 'start', agent: agentId, library: library.id, continue: resume });
	}

	lookAgain(): void {
		this.connection?.command({ type: 'look' });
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
		if (!request || !terminal?.submit || this.sending) return;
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
