<script lang="ts">
	import { PANES } from '../lib/layout';
	import type { Area } from '../lib/paneDrop';
	import { workspaceLayout } from '../lib/workspaceLayout.svelte';

	/**
	 * While a pane is dragged: its name at the pointer, and the place it would take lit up, or a line among
	 * the tabs or the icons in the dock.
	 */
	let drag = $derived(workspaceLayout.drag);

	function areaStyle({ left, top, width, height }: Area): string {
		return `left: ${left}px; top: ${top}px; width: ${width}px; height: ${height}px;`;
	}
</script>

{#if drag}
	{#if drag.drop}
		<div
			class="pane-drop-area"
			class:pane-drop-area--line={drag.drop.line}
			style={areaStyle(drag.drop.area)}
			aria-hidden="true"
		></div>
	{/if}
	<div
		class="pane-drag-label"
		class:pane-drag-label--nowhere={!drag.drop}
		style="left: {drag.x}px; top: {drag.y}px;"
		aria-hidden="true"
	>
		{drag.panes.map((pane) => PANES[pane].title).join(' and ')}
	</div>
{/if}
