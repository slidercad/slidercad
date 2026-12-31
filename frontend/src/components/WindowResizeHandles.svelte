<script lang="ts">
	import { studio } from '../lib/studioState.svelte';
	import {
		shouldShowAllWindowResizeEdges,
		shouldShowWindowResizeHandles,
		startNativeWindowResize,
		type WindowResizeEdge,
	} from '../lib/windowResize';

	const visible = $derived(shouldShowWindowResizeHandles(studio.hasDesktop, studio.os, studio.windowMaximized));
	const allEdges = $derived(shouldShowAllWindowResizeEdges(studio.hasDesktop, studio.os, studio.windowMaximized));

	/** Beside the right and bottom edges and the grip, which are there wherever any are. */
	const OTHER_EDGES: { edge: WindowResizeEdge; class: string }[] = [
		{ edge: 'n-resize', class: 'window-resize__edge--top cursor-ns-resize' },
		{ edge: 'w-resize', class: 'window-resize__edge--left cursor-ew-resize' },
		{
			edge: 'nw-resize',
			class: 'window-resize__outer-corner window-resize__outer-corner--top-left cursor-nwse-resize',
		},
		{
			edge: 'ne-resize',
			class: 'window-resize__outer-corner window-resize__outer-corner--top-right cursor-nesw-resize',
		},
		{
			edge: 'sw-resize',
			class: 'window-resize__outer-corner window-resize__outer-corner--bottom-left cursor-nesw-resize',
		},
	];

	function beginResize(edge: WindowResizeEdge, evt: MouseEvent) {
		if (evt.button !== 0) return;
		evt.preventDefault();
		evt.stopPropagation();
		startNativeWindowResize(edge);
	}
</script>

{#if allEdges}
	{#each OTHER_EDGES as { edge, class: place } (edge)}
		<!-- svelte-ignore a11y_no_static_element_interactions -->
		<div class="fixed z-30 select-none {place}" aria-hidden="true" onmousedown={(e) => beginResize(edge, e)}></div>
	{/each}
{/if}

{#if visible}
	<!-- Right edge resize strip (stops above corner grip; below the titlebar unless there is a top right corner) -->
	<!-- svelte-ignore a11y_no_static_element_interactions -->
	<div
		class="window-resize__edge--right fixed z-30 cursor-ew-resize select-none"
		class:window-resize__edge--right-full={allEdges}
		aria-hidden="true"
		onmousedown={(e) => beginResize('e-resize', e)}
	></div>

	<!-- Bottom edge resize strip -->
	<!-- svelte-ignore a11y_no_static_element_interactions -->
	<div
		class="window-resize__edge--bottom fixed z-30 cursor-ns-resize select-none"
		aria-hidden="true"
		onmousedown={(e) => beginResize('s-resize', e)}
	></div>

	<!-- Bottom-right corner resize grip (the status bar leaves room for it) -->
	<!-- svelte-ignore a11y_no_static_element_interactions -->
	<div
		class="window-resize__corner fixed z-30 flex cursor-nwse-resize items-end justify-end p-[2px] text-base-content/35 transition-colors select-none hover:text-base-content/80"
		title="Drag to resize window"
		aria-hidden="true"
		onmousedown={(e) => beginResize('se-resize', e)}
	>
		<svg
			xmlns="http://www.w3.org/2000/svg"
			class="pointer-events-none h-2.5 w-2.5"
			viewBox="0 0 10 10"
			fill="none"
			stroke="currentColor"
			stroke-width="1.25"
			stroke-linecap="round"
			aria-hidden="true"
		>
			<line x1="9" y1="1.5" x2="1.5" y2="9" />
			<line x1="9" y1="5.25" x2="5.25" y2="9" />
		</svg>
	</div>
{/if}
