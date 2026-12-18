<script lang="ts">
	import type { LayoutMode } from '../lib/layout';

	/**
	 * A diagram of one of SliderCAD's own pane layouts. Drawn here rather than
	 * taken from an icon set, which has nothing for these exact arrangements.
	 */
	let { mode, class: className = '' }: { mode: LayoutMode; class?: string } = $props();
</script>

<svg
	xmlns="http://www.w3.org/2000/svg"
	class={className}
	fill="none"
	viewBox="0 0 24 24"
	stroke="currentColor"
	stroke-width="2"
	stroke-linecap="round"
	stroke-linejoin="round"
	aria-hidden="true"
>
	<rect x="3" y="4" width="18" height="16" rx="2" />
	{#if mode === 'stacked'}
		<line x1="10" y1="4" x2="10" y2="20" />
		<line x1="3" y1="12" x2="10" y2="12" />
	{:else if mode === 'side-by-side'}
		<line x1="8" y1="4" x2="8" y2="20" />
		<line x1="13" y1="4" x2="13" y2="20" />
	{:else}
		<line x1="8" y1="4" x2="8" y2="20" />
		<line x1="16" y1="4" x2="16" y2="20" />
	{/if}
</svg>
