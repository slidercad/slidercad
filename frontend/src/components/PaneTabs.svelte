<script lang="ts">
	import { flip } from 'svelte/animate';
	import { PANES, sum, type PaneId } from '../lib/layout';
	import { PANE_ICONS } from '../lib/paneIcons';
	import { slideDuration } from '../lib/paneMotion';
	import { hasNotice } from '../lib/paneNotices';
	import { workspaceLayout } from '../lib/workspaceLayout.svelte';
	import NoticeDot from './NoticeDot.svelte';

	/**
	 * The tabs of a slot, on one line in the header of the pane in front. When there is no room for all of
	 * their names, all of them are icons. The header leaves the same room whichever is in front, so
	 * switching between them changes nothing here but which is underlined.
	 */
	interface Props {
		tabs: PaneId[];
		front: PaneId;
		onSelect: (tab: PaneId) => void;
	}

	let { tabs, front, onSelect }: Props = $props();

	/**
	 * The tabs, as an array that is replaced only when one comes, goes or moves. `tabs` is a new one at every
	 * step of a resize, and drawing from that would have them slide after their pane each time.
	 */
	let order = $derived(tabs.join(' '));
	let steadyTabs = $derived(order.split(' ') as PaneId[]);

	/** The whole pane is dimmed then, with its tabs. */
	let isSlotDragged = $derived(workspaceLayout.isDraggingSlot(front));

	let row: HTMLDivElement | undefined = $state();
	/** Sizes in px, none until the row has been drawn. */
	let measured = $state.raw<{ room: number; gap: number; names: number[] } | null>(null);

	let asIcons = $derived(
		measured !== null && sum(measured.names) + measured.gap * (measured.names.length - 1) > measured.room,
	);

	// Names that are not shown stay in their tabs, out of the flow, so that they can still be measured.
	$effect(() => {
		if (!row || steadyTabs.length === 0) return;
		const element = row;
		const labels = [...element.querySelectorAll<HTMLElement>('.nav-pane__tab-label')];
		const observer = new ResizeObserver(() => {
			measured = {
				room: element.clientWidth,
				gap: parseFloat(getComputedStyle(element).columnGap) || 0,
				names: labels.map((label) => label.scrollWidth),
			};
		});
		for (const observed of [element, ...labels]) observer.observe(observed);
		return () => observer.disconnect();
	});
</script>

<div
	bind:this={row}
	role="tablist"
	aria-label="Panes"
	class="nav-pane__tabs tabs-border tabs tabs-xs"
	class:nav-pane__tabs--icons={asIcons}
>
	{#each steadyTabs as tab (tab)}
		{@const selected = tab === front}
		{@const Icon = PANE_ICONS[tab]}
		<button
			animate:flip={{ duration: slideDuration() }}
			id={selected ? `pane-tab-${tab}` : undefined}
			type="button"
			role="tab"
			aria-selected={selected}
			aria-label={PANES[tab].title}
			class="tab text-xs font-semibold tracking-wider uppercase {selected ? 'tab-active' : ''}"
			class:nav-pane__tab--dragging={!isSlotDragged && workspaceLayout.isDraggingPane(tab)}
			title={PANES[tab].title}
			data-pane={tab}
			onclick={() => onSelect(tab)}
		>
			{#if asIcons}
				<Icon class="nav-pane__tab-icon" aria-hidden="true" />
			{/if}
			<span class="nav-pane__tab-label truncate">
				{PANES[tab].title}
			</span>
			{#if hasNotice(tab)}
				<NoticeDot tone="info" />
			{/if}
		</button>
	{/each}
</div>
