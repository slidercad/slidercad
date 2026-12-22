<script lang="ts">
	import { PANES } from '../lib/layout';
	import { workspaceLayout } from '../lib/workspaceLayout.svelte';

	/** While a pane is dragged: its name at the pointer, and the place it would take lit up, or a line among the tabs. */
	let drag = $derived(workspaceLayout.drag);
</script>

{#if drag}
	{#if drag.drop}
		{@const { left, top, width, height } = drag.drop.area}
		<div
			class="pane-drop-area"
			class:pane-drop-area--line={drag.drop.line}
			style="left: {left}px; top: {top}px; width: {width}px; height: {height}px;"
			aria-hidden="true"
		></div>
	{/if}
	<div
		class="pane-drag-label"
		class:pane-drag-label--nowhere={!drag.drop}
		style="left: {drag.x}px; top: {drag.y}px;"
		aria-hidden="true"
	>
		{PANES[drag.pane].title}
	</div>
{/if}
