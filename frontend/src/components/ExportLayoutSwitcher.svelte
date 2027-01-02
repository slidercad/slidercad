<script lang="ts">
	import { layoutChoices } from '../lib/exportLayouts';
	import { studio } from '../lib/studioState.svelte';

	/** Shows the open model's parts assembled, or as one of its export layouts has them. */
</script>

<div class="viewport-overlay export-layout-switcher" role="group" aria-label="Export Layout">
	{#each layoutChoices(studio.layouts) as { key, label, description } (key)}
		<button
			type="button"
			class="viewport-overlay__button viewport-overlay__button--choice"
			aria-pressed={studio.activeLayout === key}
			title={description || undefined}
			onclick={() => studio.selectLayout(key)}
		>
			{label}
		</button>
	{/each}
</div>
