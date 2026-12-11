<script lang="ts">
	import { libraryBadges } from '../lib/libraryStatus';
	import { STATUS_BADGES } from '../lib/statusBadges';
	import { studio } from '../lib/studioState.svelte';
	import Badge from './Badge.svelte';

	/** A library's update state, shown at the right of its row in Manage Libraries. */
	let { libraryId }: { libraryId: string } = $props();

	let badges = $derived(libraryBadges(studio.libraryStatuses[libraryId]));
</script>

{#if badges.updateAvailable}
	<Badge tone={STATUS_BADGES.updateAvailable.tone} title="A newer version of this library is on GitHub">
		{STATUS_BADGES.updateAvailable.label}
	</Badge>
{/if}
{#if badges.modified}
	<Badge tone={STATUS_BADGES.modified.tone} title="Files differ from the version SliderCAD installed">
		{STATUS_BADGES.modified.label}
	</Badge>
{/if}
