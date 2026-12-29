<script lang="ts">
	import { studio } from '../lib/studioState.svelte';
	import { terminalSession } from '../lib/terminalSession.svelte';
	import LucideLayers from '~icons/lucide/layers';
	import LucidePlus from '~icons/lucide/plus';
	import LucideTerminal from '~icons/lucide/terminal';
	import AgentPicker from './AgentPicker.svelte';
	import MenuItem from './MenuItem.svelte';

	/**
	 * The shell in the Terminal pane, whose menu starts over, and the library it started in, whose menu starts
	 * one in another. Without libraries that is the folder. The first shell has no name before it runs.
	 */

	let session = $derived(terminalSession.session);
	let libraries = $derived(studio.config.libraries);
	/** Where the session started, or the first one is about to. */
	let place = $derived(
		session
			? session.library_name || session.library_id || 'Home folder'
			: terminalSession.library?.name || terminalSession.library?.id || 'Home folder',
	);

	/** Picking where it already runs changes nothing. New Session is there to start over. */
	function change(libraryId: string) {
		if (libraryId !== session?.library_id || !session.running) void terminalSession.start(libraryId);
	}
</script>

<div class="terminal-toolbar">
	<AgentPicker icon={LucideTerminal} label="Shell" value={session?.shell_label ?? 'Shell'}>
		<li>
			<MenuItem
				icon={LucidePlus}
				label="New Session"
				onclick={() => void terminalSession.start(session?.library_id)}
			/>
		</li>
	</AgentPicker>
	{#if libraries.length > 0}
		<AgentPicker icon={LucideLayers} label="Library" value={place} title={session?.folder}>
			{#each libraries as library (library.id)}
				<li>
					<MenuItem
						icon={LucideLayers}
						label={library.name || library.id}
						title="New session"
						selected={library.id === session?.library_id}
						onclick={() => change(library.id)}
					/>
				</li>
			{/each}
		</AgentPicker>
	{:else}
		<span class="path-text min-w-0 self-center truncate" title={session?.folder}>{session?.folder ?? place}</span>
	{/if}
</div>
