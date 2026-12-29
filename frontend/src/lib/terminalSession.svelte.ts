import { endedWell, PaneSession } from './paneSession.svelte';
import { studio } from './studioState.svelte';
import type { TerminalState } from './types';

export type TerminalCommand = { type: 'start'; library: string };

/**
 * The Terminal pane's one session: the user's own shell, which SliderCAD chooses. It starts only when the user
 * opens the pane or asks for it there, and nothing but what they type and paste goes to it.
 */
class TerminalSession extends PaneSession<TerminalState, TerminalCommand> {
	/** The library the user picked for the next session, '' for the one it would have anyway. */
	pickedLibraryId = $state('');

	/**
	 * Where a new session starts: in the library of the open model, also when that is read-only, or else where
	 * the last one did. None without libraries, when it starts in the home folder.
	 */
	library = $derived(
		this.find(this.pickedLibraryId)
			?? this.find(studio.activeModel?.library_id)
			?? this.find(this.session?.library_id)
			?? studio.config.libraries[0],
	);

	constructor() {
		super('terminal', { session: null });
	}

	private find(id?: string) {
		return studio.config.libraries.find((library) => library.id === id);
	}

	protected override receive(state: TerminalState): void {
		if (state.session?.id !== this.session?.id) this.pickedLibraryId = '';
		super.receive(state);
	}

	/** One that failed stays, to be read. One that ended as it should left nothing to go back to. */
	protected startWanted(): void {
		if (!this.wanted || !this.connected) return;
		this.wanted = false;
		if (!this.session || (!this.running && endedWell(this.session))) void this.start();
	}

	/** Starts a shell in place of the one that runs, in the library given if there still is such a one. */
	async start(libraryId = ''): Promise<void> {
		if (this.starting) return;
		if (libraryId) this.pickedLibraryId = libraryId;
		if (this.connected) await this.launch({ type: 'start', library: this.library?.id ?? '' });
		else this.wanted = true;
	}
}

export const terminalSession = new TerminalSession();
