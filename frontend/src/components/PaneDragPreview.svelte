<script lang="ts">
	import { PANES, type PaneId } from '../lib/layout';
	import type { Area, Drop } from '../lib/paneDrop';
	import { workspaceLayout } from '../lib/workspaceLayout.svelte';

	/** While panes are dragged: their names and what a drop does at the pointer, and where it does that lit up. */
	let drag = $derived(workspaceLayout.drag);
	let area = $derived(drag?.drop && 'area' in drag.drop ? drag.drop.area : undefined);
	/** What letting go now would do, unless that shows already, as another order of tabs or icons does. */
	let outcome = $derived(drag?.drop && area ? describe(drag.drop.to, drag.panes) : '');
	/** Whether that is a bar where the panes go in beside others, rather than all of what takes them. */
	let isBar = $derived(!!drag?.drop && goesBeside(drag.drop.to));
	/** What the drag last lit up. It stays there, faded out, while a drop would do nothing. */
	let last = $state.raw<{ area: Area; isBar: boolean } | undefined>(undefined);
	let { x, y } = $derived(workspaceLayout.pointer);
	/** How far the pointer is from the right and bottom edges, which the name stays within. */
	let room = $derived(`--room-x: ${workspaceLayout.width - x}px; --room-y: ${workspaceLayout.height - y}px;`);

	$effect.pre(() => {
		if (!drag) last = undefined;
		else if (area) last = { area, isBar };
	});

	function goesBeside(to: Drop['to']): boolean {
		return to.place === 'tab' ? to.before !== undefined : to.place !== 'dock';
	}

	function describe(to: Drop['to'], dragged: PaneId[]): string {
		if (to.place === 'icon') return '';
		if (to.place === 'dock') return 'Collapse';
		if (to.place === 'column') return 'New column';
		// By the pane in front there, unless that is the one dragged out from among its tabs.
		const front = workspaceLayout.frontOf(to.pane);
		const { title } = PANES[dragged.includes(front) ? to.pane : front];
		return `${{ tab: 'Tab with', above: 'Above', below: 'Below' }[to.place]} ${title}`;
	}

	function areaStyle({ left, top, width, height }: Area): string {
		return `left: ${left}px; top: ${top}px; width: ${width}px; height: ${height}px;`;
	}
</script>

{#if drag}
	{#if last}
		<div
			class="pane-drop-area"
			class:pane-drop-area--bar={last.isBar}
			class:pane-drop-area--hidden={!area}
			style={areaStyle(last.area)}
			aria-hidden="true"
		></div>
	{/if}
	<div
		class="pane-drag-label"
		class:pane-drag-label--nowhere={!drag.drop}
		style="left: {x}px; top: {y}px; {room}"
		aria-hidden="true"
	>
		{drag.panes.map((pane) => PANES[pane].title).join(' and ')}{outcome && ` · ${outcome}`}
	</div>
{/if}
