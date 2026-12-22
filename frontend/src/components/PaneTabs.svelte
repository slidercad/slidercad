<script lang="ts">
	import { PANES, type PaneId } from '../lib/layout';
	import { iconButtonClass } from '../lib/iconButton';
	import { TAB_MIN_WIDTH, tabsThatFit } from '../lib/tabFit';
	import LucideChevronsRight from '~icons/lucide/chevrons-right';
	import ContextMenu from './ContextMenu.svelte';
	import MenuItem from './MenuItem.svelte';

	/**
	 * The tabs of a slot, on one line in the header of the pane in front. When there is little room their
	 * labels are cut short, and those that still do not fit go into a menu at the end.
	 */
	interface Props {
		tabs: PaneId[];
		front: PaneId;
		onSelect: (tab: PaneId) => void;
	}

	let { tabs, front, onSelect }: Props = $props();

	/** The width of the menu's button, daisyUI's btn-xs. */
	const MORE_WIDTH = 24;

	let row: HTMLDivElement | undefined = $state();
	let moreButton: HTMLButtonElement | undefined = $state();
	let menu = $state<{ x: number; y: number } | null>(null);
	/** Sizes in px, none until the row has been drawn. */
	let measured = $state.raw<{ room: number; gap: number; widths: number[] } | null>(null);

	let leastWidths = $derived(measured?.widths.map((width) => Math.min(width, TAB_MIN_WIDTH)) ?? []);
	let shown = $derived.by(() => {
		if (measured?.widths.length !== tabs.length) return tabs;
		const { room, gap } = measured;
		return tabsThatFit(leastWidths, tabs.indexOf(front), room, gap, MORE_WIDTH).map((i) => tabs[i]);
	});
	let hidden = $derived(tabs.filter((tab) => !shown.includes(tab)));

	// Hidden tabs stay in the row, out of its flow, so that their labels can still be measured.
	$effect(() => {
		if (!row || tabs.length === 0) return;
		const element = row;
		const labels = [...element.querySelectorAll<HTMLElement>('.nav-pane__tab-label')];
		const observer = new ResizeObserver(() => {
			measured = {
				room: element.clientWidth,
				gap: parseFloat(getComputedStyle(element).columnGap) || 0,
				widths: labels.map((label) => label.scrollWidth),
			};
		});
		for (const observed of [element, ...labels]) observer.observe(observed);
		return () => observer.disconnect();
	});

	function toggleMenu() {
		const rect = moreButton?.getBoundingClientRect();
		menu = menu || !rect ? null : { x: rect.left, y: rect.bottom };
	}

	function select(tab: PaneId) {
		menu = null;
		onSelect(tab);
	}
</script>

<div bind:this={row} role="tablist" aria-label="Panes" class="nav-pane__tabs tabs-border tabs tabs-xs">
	{#each tabs as tab, i (tab)}
		{@const selected = tab === front}
		<button
			id={selected ? `pane-tab-${tab}` : undefined}
			type="button"
			role="tab"
			aria-selected={selected}
			class="tab text-xs font-semibold tracking-wider uppercase {selected ? 'tab-active' : ''}"
			class:nav-pane__tab--hidden={hidden.includes(tab)}
			style:min-width={leastWidths[i] === undefined ? undefined : `${leastWidths[i]}px`}
			title="Drag to move the {PANES[tab].noun}. Right-click for a menu."
			data-pane={tab}
			onclick={() => onSelect(tab)}
		>
			<span class="nav-pane__tab-label truncate">{PANES[tab].title}</span>
		</button>
	{/each}
	{#if hidden.length > 0}
		<button
			type="button"
			bind:this={moreButton}
			class={iconButtonClass({ quiet: true })}
			title="More panes"
			aria-label="More panes"
			aria-haspopup="menu"
			aria-expanded={menu !== null}
			onclick={toggleMenu}
		>
			<LucideChevronsRight aria-hidden="true" />
		</button>
	{/if}
</div>

{#if menu && hidden.length > 0}
	<ContextMenu open x={menu.x} y={menu.y} label="More panes" trigger={moreButton} onClose={() => (menu = null)}>
		{#each hidden as tab (tab)}
			<MenuItem label={PANES[tab].title} onclick={() => select(tab)} />
		{/each}
	</ContextMenu>
{/if}
