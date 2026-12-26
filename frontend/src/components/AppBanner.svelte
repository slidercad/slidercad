<script lang="ts">
	import type { Snippet } from 'svelte';

	/** A strip across the window, under the header, for a notice about the whole app. */
	interface Props {
		children: Snippet;
	}

	let { children }: Props = $props();
</script>

<div class="shrink-0 border-b border-base-300 bg-base-200/70 px-3 py-1.5">
	{@render children()}
</div>
