<script lang="ts">
	import { studio } from '../lib/studioState.svelte';
	import { terminalSession } from '../lib/terminalSession.svelte';
	import LucideTerminal from '~icons/lucide/terminal';
	import ToolbarButton from './ToolbarButton.svelte';

	/** Starts the first shell of the Terminal pane, in the library picked here. */

	let library = $derived(terminalSession.library);
	let libraries = $derived(studio.config.libraries);
</script>

<div class="terminal-start">
	{#if terminalSession.starting}
		<div class="flex items-center gap-2" role="status">
			<span class="loading loading-xs loading-spinner text-primary-text"></span>
			<span>Starting…</span>
		</div>
	{:else}
		{#if library && libraries.length > 1}
			<label class="terminal-start__library">
				<span>Start a terminal in</span>
				<select
					value={library.id}
					onchange={(e) => (terminalSession.pickedLibraryId = e.currentTarget.value)}
					class="select-bordered select w-auto text-xs select-xs"
				>
					{#each libraries as each (each.id)}
						<option value={each.id}>{each.name || each.id}</option>
					{/each}
				</select>
			</label>
		{:else}
			<p>
				Start a terminal in {#if library}<strong>{library.name || library.id}</strong>{:else}your home folder{/if}.
			</p>
		{/if}
		<ToolbarButton
			icon={LucideTerminal}
			label="Start Terminal"
			tone="primary"
			onclick={() => void terminalSession.start()}
		/>
	{/if}
</div>
