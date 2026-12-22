<script lang="ts">
	import { PANES } from '../lib/layout';
	import { iconStrip, type Area } from '../lib/paneDrop';
	import { studio } from '../lib/studioState.svelte';
	import { workspaceLayout } from '../lib/workspaceLayout.svelte';

	/**
	 * While a pane is dragged: its name at the pointer, and the place it would take lit up, or a line among
	 * the tabs or icons. An icon can also go to a side that has none, where a strip then shows.
	 */
	let drag = $derived(workspaceLayout.drag);
	let strips = $derived(
		drag && workspaceLayout.isCollapsed(drag.panes[0])
			? (['left', 'right'] as const).filter((side) => workspaceLayout.collapsedSlots(side).length === 0)
			: [],
	);

	function areaStyle({ left, top, width, height }: Area): string {
		return `left: ${left}px; top: ${top}px; width: ${width}px; height: ${height}px;`;
	}
</script>

{#if drag}
	{#each strips as side (side)}
		<div
			class="pane-drop-strip"
			class:pane-drop-strip--cards={studio.sectionStyle === 'cards'}
			style={areaStyle(iconStrip(side, workspaceLayout))}
			aria-hidden="true"
		></div>
	{/each}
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
