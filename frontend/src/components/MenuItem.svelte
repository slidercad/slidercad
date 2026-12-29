<script lang="ts">
	import type { Component, Snippet } from 'svelte';
	import type { SVGAttributes } from 'svelte/elements';
	import LucideCheck from '~icons/lucide/check';

	/**
	 * One row of a menu: the Explorer's context menu, or a pick-one list such as
	 * layout or theme. Spacing and icon size are --menu-item-* tokens.
	 */
	interface Props {
		label: string;
		/** A leading icon component, e.g. a Lucide icon import. */
		icon?: Component<SVGAttributes<SVGSVGElement>>;
		/** A leading icon that needs its own props; used instead of `icon`. */
		leading?: Snippet;
		/**
		 * Set for the options of a pick-one menu: the selected one is highlighted
		 * and checked. Leave unset for an action, which gets role="menuitem".
		 */
		selected?: boolean;
		/** Highlights destructive actions (such as Delete) in the error tone. */
		danger?: boolean;
		disabled?: boolean;
		title?: string;
		/** Anything after the label, such as a NoticeDot. */
		trailing?: Snippet;
		onclick: () => void;
	}

	let {
		label,
		icon: Icon,
		leading,
		selected,
		danger = false,
		disabled = false,
		title,
		trailing,
		onclick,
	}: Props = $props();

	let isChoice = $derived(selected !== undefined);
</script>

<button
	type="button"
	role={isChoice ? undefined : 'menuitem'}
	aria-current={selected ? 'true' : undefined}
	class="menu-list__item {selected ? 'menu-list__item--active' : ''} {danger ? 'menu-list__item--danger' : ''}"
	{disabled}
	{title}
	{onclick}
>
	{#if leading}
		{@render leading()}
	{:else if Icon}
		<Icon class="menu-list__icon" aria-hidden="true" />
	{/if}
	<span class="min-w-0 flex-1 truncate">{label}</span>
	{#if trailing}
		{@render trailing()}
	{/if}
	{#if selected}
		<LucideCheck class="menu-list__icon menu-list__icon--check" aria-hidden="true" />
	{/if}
</button>
