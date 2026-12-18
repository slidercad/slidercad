<script lang="ts">
	import { studio } from '../lib/studioState.svelte';
	import ModelReadme from './ModelReadme.svelte';
	import ReadmeActions from './ReadmeActions.svelte';
</script>

<section
	id="readme-pane"
	aria-label="README"
	class="flex h-full min-h-0 w-full min-w-0 flex-col overflow-hidden bg-base-100"
>
	<div class="nav-pane__header shrink-0 border-b border-(--pane-line-color)">
		<div class="flex min-h-6 items-center justify-between gap-1">
			<span class="truncate text-xs font-semibold tracking-wider uppercase opacity-70"> README </span>
			<ReadmeActions />
		</div>
	</div>
	{#if studio.activeModel}
		<ModelReadme model={studio.activeModel} />
	{:else}
		<div class="nav-pane__notice text-xs opacity-60">No model selected.</div>
	{/if}
</section>
