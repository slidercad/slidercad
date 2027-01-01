<script lang="ts">
	import type { PaneSearch } from '../lib/paneSearch.svelte';

	/** Where to type what to search a pane for. See PaneSearch for when to show it. */
	interface Props {
		search: PaneSearch;
		label: string;
		placeholder: string;
		title?: string;
	}

	let { search, label, placeholder, title }: Props = $props();
</script>

<input
	bind:this={search.input}
	type="search"
	aria-label={label}
	{placeholder}
	{title}
	bind:value={search.query}
	onkeydown={(event) => search.handleKey(event)}
	class="input-bordered input min-w-0 flex-1 input-xs"
/>
