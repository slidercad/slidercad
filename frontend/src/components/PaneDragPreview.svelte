<script lang="ts">
	import { PANES } from '../lib/layout';
	import type { Area } from '../lib/paneDrop';
	import { workspaceLayout } from '../lib/workspaceLayout.svelte';

	/** While panes are dragged: their names at the pointer, and their place in the layout lit up, or the dock. */
	let drag = $derived(workspaceLayout.drag);
	let area = $derived(drag?.drop && 'area' in drag.drop ? drag.drop.area : undefined);
	/** Where the drag last lit up. It stays there, faded out, while a drop would do nothing. */
	let lastArea = $state.raw<Area | undefined>(undefined);
	let { x, y } = $derived(workspaceLayout.pointer);
	/** How far the pointer is from the right and bottom edges, which the name stays within. */
	let room = $derived(`--room-x: ${workspaceLayout.width - x}px; --room-y: ${workspaceLayout.height - y}px;`);

	$effect.pre(() => {
		if (!drag) lastArea = undefined;
		else if (area) lastArea = area;
	});

	function areaStyle({ left, top, width, height }: Area): string {
		return `left: ${left}px; top: ${top}px; width: ${width}px; height: ${height}px;`;
	}
</script>

{#if drag}
	{#if lastArea}
		<div
			class="pane-drop-area"
			class:pane-drop-area--hidden={!area}
			style={areaStyle(lastArea)}
			aria-hidden="true"
		></div>
	{/if}
	<div
		class="pane-drag-label"
		class:pane-drag-label--nowhere={!drag.drop}
		style="left: {x}px; top: {y}px; {room}"
		aria-hidden="true"
	>
		{drag.panes.map((pane) => PANES[pane].title).join(' and ')}
	</div>
{/if}
