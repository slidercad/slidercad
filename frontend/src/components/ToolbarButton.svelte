<script lang="ts">
	import type { Component } from 'svelte';
	import type { SVGAttributes } from 'svelte/elements';

	/**
	 * A small outlined text button in a list or panel header (Add Library, Check
	 * for updates). Height, border and text size are --toolbar-button-* tokens.
	 */
	interface Props {
		/** The visible text. */
		label: string;
		/** Tooltip and accessible name, when they should say more than the label. */
		title?: string;
		ariaLabel?: string;
		icon?: Component<SVGAttributes<SVGSVGElement>>;
		/** Rests faded until hovered, for a secondary action. */
		quiet?: boolean;
		disabled?: boolean;
		onclick: () => void;
	}

	let { label, title, ariaLabel, icon: Icon, quiet = false, disabled = false, onclick }: Props = $props();
</script>

<button
	type="button"
	class="btn h-(--toolbar-button-height) min-h-(--toolbar-button-height) shrink-0 gap-1 border-(--toolbar-button-border-color) btn-ghost px-(--toolbar-button-pad-x) text-(length:--toolbar-button-font-size) btn-xs [&_svg]:size-(--toolbar-button-icon-size) {quiet
		? 'opacity-(--toolbar-button-quiet-opacity) hover:opacity-100'
		: ''}"
	{title}
	aria-label={ariaLabel}
	{disabled}
	{onclick}
>
	{#if Icon}
		<Icon aria-hidden="true" />
	{/if}
	<span>{label}</span>
</button>
