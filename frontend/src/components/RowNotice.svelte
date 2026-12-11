<script lang="ts">
	import type { Snippet } from 'svelte';

	/**
	 * A line under a list row: what applies to it, with its buttons kept to the
	 * right while the message wraps beside them (a missing requirement, an update).
	 */
	interface Props {
		/** `warning` for a message about something the user may lose or lack. */
		tone?: 'neutral' | 'warning';
		children: Snippet;
		actions?: Snippet;
	}

	let { tone = 'neutral', children, actions }: Props = $props();
</script>

<div class="flex items-center gap-2">
	<p class="hint min-w-0 flex-1 break-words {tone === 'warning' ? 'hint--warning' : ''}">
		{@render children()}
	</p>
	{#if actions}
		<div class="flex shrink-0 items-center gap-1">
			{@render actions()}
		</div>
	{/if}
</div>
