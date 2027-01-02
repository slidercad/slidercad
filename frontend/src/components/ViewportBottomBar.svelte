<script lang="ts">
	import { studio } from '../lib/studioState.svelte';
	import ExportLayoutSwitcher from './ExportLayoutSwitcher.svelte';
	import ReferenceMenu from './ReferenceMenu.svelte';
	import ViewportSelectionBadge from './ViewportSelectionBadge.svelte';

	/**
	 * The controls over the bottom of the 3D view, for what it shows of the open model. It is there only when
	 * one of them is, as the details of a failure or warning open above it.
	 */

	let showSelection = $derived(studio.selectedElement !== null && studio.hasMesh && !studio.activeModelBroken);
	/** It stays when a layout fails, as the way back to the others. */
	let showLayouts = $derived(studio.layouts.length > 0 && studio.activeModelRenderable && !studio.activeModelBroken);
	let showReference = $derived(studio.activeModelHasPreview && !studio.activeModelBroken && !studio.activeLayout);
</script>

{#if showSelection || showLayouts || showReference}
	<div class="viewport-bottom-bar @container">
		{#if showSelection}
			<div class="viewport-bottom-bar__start">
				<ViewportSelectionBadge />
			</div>
		{/if}
		{#if showLayouts}
			<div class="viewport-bottom-bar__center">
				<ExportLayoutSwitcher />
			</div>
		{/if}
		{#if showReference}
			<div class="viewport-bottom-bar__end">
				<ReferenceMenu />
			</div>
		{/if}
	</div>
{/if}
