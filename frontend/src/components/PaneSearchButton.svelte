<script lang="ts">
	import type { PaneSearch } from '../lib/paneSearch.svelte';
	import { studio } from '../lib/studioState.svelte';
	import LucideSearch from '~icons/lucide/search';
	import IconButton from './IconButton.svelte';

	/** Opens and closes the search of a pane, in its header. PaneSearchField is where to type. */
	let { search }: { search: PaneSearch } = $props();
</script>

<IconButton
	icon={LucideSearch}
	label="Search"
	title={studio.os === 'darwin' ? 'Search (⌘F)' : 'Search (Ctrl+F)'}
	pressed={search.isOpen}
	class={search.isOpen ? 'bg-base-content/10 text-primary-text' : ''}
	onclick={() => search.toggle()}
/>
