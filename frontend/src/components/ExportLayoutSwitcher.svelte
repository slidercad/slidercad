<script lang="ts">
	import { layoutChoices } from '../lib/exportLayouts';
	import { studio } from '../lib/studioState.svelte';

	/**
	 * Shows the open model's parts assembled, or as one of its export layouts has them. It stays when a layout
	 * fails, as the way back to the others.
	 */
	let shown = $derived(studio.layouts.length > 0 && studio.activeModelRenderable && !studio.activeModelBroken);
</script>

{#if shown}
	<div class="export-layout-switcher">
		<div class="export-layout-switcher__group" role="group" aria-label="Export Layout">
			{#each layoutChoices(studio.layouts) as { key, label, description } (key)}
				<button
					type="button"
					class="export-layout-switcher__button"
					aria-pressed={studio.activeLayout === key}
					title={description || undefined}
					onclick={() => studio.selectLayout(key)}
				>
					{label}
				</button>
			{/each}
		</div>
	</div>
{/if}
