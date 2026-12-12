<script lang="ts">
	import type { Snippet } from 'svelte';

	/**
	 * A line under a list row: what applies to it, with its buttons side by side
	 * at the bottom right (a missing requirement, an update). A short message
	 * keeps them on its line; a long one takes the full width and they wrap below
	 * it, like a dialog's footer. Put the main action last.
	 */
	interface Props {
		/** `warning` for a message about something the user may lose or lack. */
		tone?: 'neutral' | 'warning';
		children: Snippet;
		actions?: Snippet;
	}

	let { tone = 'neutral', children, actions }: Props = $props();
</script>

<div class="flex flex-wrap items-end justify-end gap-x-2 gap-y-1">
	<p class="hint min-w-0 grow break-words {tone === 'warning' ? 'hint--warning' : ''}">
		{@render children()}
	</p>
	{#if actions}
		<div class="flex shrink-0 items-center gap-1">
			{@render actions()}
		</div>
	{/if}
</div>
