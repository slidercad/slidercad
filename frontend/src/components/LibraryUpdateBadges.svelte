<script lang="ts">
	import { libraryBadges } from '../lib/libraryStatus';
	import { studio } from '../lib/studioState.svelte';
	import Badge from './Badge.svelte';

	/** A library's update state, shown beside its model count in Manage Libraries. */
	let { libraryId }: { libraryId: string } = $props();

	let badges = $derived(libraryBadges(studio.libraryStatuses[libraryId]));
</script>

{#if badges.updateAvailable}
	<Badge tone="info">Update available</Badge>
{/if}
{#if badges.edited}
	<Badge tone="warning" title="Files differ from the version SliderCAD installed">Edited</Badge>
{/if}
