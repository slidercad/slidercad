<script lang="ts">
	import type { Component, Snippet } from 'svelte';
	import type { SVGAttributes } from 'svelte/elements';
	import { dropdownMenu } from '../lib/dropdownMenu';
	import LucideChevronDown from '~icons/lucide/chevron-down';

	/** What the session of a pane with a terminal runs with or in, by its icon and name, which open a menu to change it. */
	interface Props {
		icon: Component<SVGAttributes<SVGSVGElement>>;
		/** What it picks, such as "Library". */
		label: string;
		/** The one in use. */
		value: string;
		title?: string;
		/** The menu's rows, each an `<li>`. */
		children: Snippet;
	}

	let { icon: Icon, label, value, title = label, children }: Props = $props();

	let picker: HTMLElement;
	let menu: HTMLElement;
	let shift = $state(0);

	/** Moves the menu to the left where the pane is too narrow for it, which would cut it off. */
	function keepInPane() {
		if (menu.offsetWidth === 0) return;
		const room = picker.parentElement!.getBoundingClientRect().right - picker.getBoundingClientRect().left;
		shift = Math.min(0, room - menu.offsetWidth);
	}
</script>

<div bind:this={picker} class="agent-picker dropdown" onfocusin={keepInPane} {@attach dropdownMenu}>
	<!-- Not a <button>: WebKit does not focus one on a click, so the menu would not open. -->
	<div tabindex="0" role="button" class="agent-picker__trigger" {title} aria-label="{label}: {value}">
		<Icon class="agent-picker__icon" aria-hidden="true" />
		<span class="min-w-0 truncate">{value}</span>
		<LucideChevronDown class="agent-picker__chevron" aria-hidden="true" />
	</div>
	<ul
		bind:this={menu}
		class="menu-list dropdown-content max-h-80 w-56 overflow-y-auto"
		style:margin-inline-start="{shift}px"
	>
		{@render children()}
	</ul>
</div>
