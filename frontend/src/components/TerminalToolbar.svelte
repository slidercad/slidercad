<script lang="ts">
	import { studio } from '../lib/studioState.svelte';
	import { terminalSession } from '../lib/terminalSession.svelte';
	import LucidePlus from '~icons/lucide/plus';
	import LucideTerminal from '~icons/lucide/terminal';
	import AgentPicker from './AgentPicker.svelte';
	import LibraryPicker from './LibraryPicker.svelte';
	import MenuItem from './MenuItem.svelte';

	/**
	 * The shell in the Terminal pane, whose menu starts over, and the library it started in, whose menu starts
	 * one in another. Before the first shell that menu only chooses. Without libraries that is the folder.
	 */

	let session = $derived(terminalSession.session);
	let libraries = $derived(studio.config.libraries);
	let library = $derived(session ? { id: session.library_id, name: session.library_name } : terminalSession.library);
	let place = $derived(library?.name || library?.id || 'Home folder');

	/** Picking where it already runs changes nothing. New Session is there to start over. */
	function pickLibrary(id: string) {
		if (!session) terminalSession.pickedLibraryId = id;
		else if (id !== session.library_id || !session.running) void terminalSession.start(id);
	}
</script>

<div class="terminal-toolbar">
	{#if session}
		<AgentPicker icon={LucideTerminal} label="Shell" value={session.shell_label}>
			<li>
				<MenuItem
					icon={LucidePlus}
					label="New Session"
					onclick={() => void terminalSession.start(session.library_id)}
				/>
			</li>
		</AgentPicker>
	{/if}
	{#if libraries.length > 0}
		<LibraryPicker
			{libraries}
			selected={library?.id}
			value={place}
			title={session?.folder ?? terminalSession.library?.path}
			itemTitle={session ? 'New session' : undefined}
			onPick={pickLibrary}
		/>
	{:else}
		<span class="path-text min-w-0 self-center truncate" title={session?.folder}>{session?.folder ?? place}</span>
	{/if}
</div>
