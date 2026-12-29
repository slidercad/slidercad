<script lang="ts">
	import type { Component, Snippet } from 'svelte';
	import type { SVGAttributes } from 'svelte/elements';
	import { iconButtonClass, type IconButtonSize } from '../lib/iconButton';

	/**
	 * An icon-only button: toolbars, title bars and list rows. `label` is both the
	 * tooltip and the accessible name. Pass `icon` for a plain icon, or children
	 * for anything else (a conditional icon, a NoticeDot); any SVG inside is sized
	 * by the --icon-button-* tokens.
	 */
	interface Props {
		id?: string;
		label: string;
		/** Tooltip, when it should say more than the accessible name (e.g. a shortcut). */
		title?: string;
		icon?: Component<SVGAttributes<SVGSVGElement>>;
		size?: IconButtonSize;
		danger?: boolean;
		quiet?: boolean;
		/** For toggles: whether the button is on. */
		pressed?: boolean;
		disabled?: boolean;
		/** One-off additions, such as an active colour. */
		class?: string;
		children?: Snippet;
		onclick: () => void;
		onpointerdown?: (evt: PointerEvent) => void;
		[data: `data-${string}`]: string | undefined;
	}

	let {
		id,
		label,
		title,
		icon: Icon,
		size = 'xs',
		danger = false,
		quiet = false,
		pressed,
		disabled = false,
		class: className = '',
		children,
		onclick,
		onpointerdown,
		...data
	}: Props = $props();
</script>

<button
	{id}
	type="button"
	class="{iconButtonClass({ size, danger, quiet })} {className}"
	title={title ?? label}
	aria-label={label}
	aria-pressed={pressed}
	{disabled}
	{onclick}
	{onpointerdown}
	{...data}
>
	{#if Icon}
		<Icon aria-hidden="true" />
	{/if}
	{@render children?.()}
</button>
