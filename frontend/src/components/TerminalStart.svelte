<script lang="ts">
	import { terminalSession } from '../lib/terminalSession.svelte';
	import LucideTerminal from '~icons/lucide/terminal';
	import ToolbarButton from './ToolbarButton.svelte';

	/** Starts the first shell of the Terminal pane, in the library picked above it. */
</script>

<div class="terminal-start">
	{#if terminalSession.starting}
		<div class="flex items-center gap-2" role="status">
			<span class="loading loading-xs loading-spinner text-primary-text"></span>
			<span>Starting…</span>
		</div>
	{:else}
		<ToolbarButton
			icon={LucideTerminal}
			label="Start Terminal"
			tone="primary"
			onclick={() => void terminalSession.start()}
		/>
	{/if}
</div>
