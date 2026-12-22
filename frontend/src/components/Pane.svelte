<script lang="ts">
	import { tick, type Snippet } from 'svelte';
	import { PANES, placementStyle, type PaneId } from '../lib/layout';
	import { studio } from '../lib/studioState.svelte';
	import { shouldShowWindowResizeHandles } from '../lib/windowResize';
	import { workspaceLayout } from '../lib/workspaceLayout.svelte';
	import PaneMenu from './PaneMenu.svelte';

	/**
	 * One of the workspace's panes, in its place in the workspace's grid. Its header has the tabs of the
	 * slot it is in, or its title when it has the slot to itself. Behind another tab it stays mounted
	 * and laid out, so it keeps its scroll position.
	 */
	interface Props {
		pane: PaneId;
		id: string;
		/** Buttons at the right of the header. */
		actions?: Snippet;
		/** Rows under the title, inside the header. */
		toolbar?: Snippet;
		children: Snippet;
		element?: HTMLElement;
	}

	let { pane, id, actions, toolbar, children, element = $bindable() }: Props = $props();

	let tabs = $derived(workspaceLayout.tabsWith(pane));
	let atResizeGrip = $derived(
		workspaceLayout.grid.corner.includes(pane)
			&& shouldShowWindowResizeHandles(studio.hasDesktop, studio.os, studio.windowMaximized),
	);

	async function showTab(tab: PaneId) {
		studio.showTab(tab);
		// Every pane draws the tabs in its own header, so focus follows to the same tab in the one now in front.
		await tick();
		document.getElementById(`pane-tab-${tab}`)?.focus();
	}
</script>

<section
	{id}
	bind:this={element}
	aria-label={PANES[pane].title}
	class="workspace-pane bg-base-100"
	class:workspace-pane--behind={!workspaceLayout.isInFront(pane)}
	class:workspace-pane--corner={atResizeGrip}
	style={placementStyle(workspaceLayout.grid.panes[pane])}
>
	<div class="nav-pane__header shrink-0 space-y-2">
		<div class="flex min-h-6 items-center justify-between gap-1">
			{#if tabs.length > 1}
				<div role="tablist" aria-label="Panes" class="nav-pane__tabs tabs-border tabs tabs-xs">
					{#each tabs as tab (tab)}
						{@const selected = tab === pane}
						<button
							id={selected ? `pane-tab-${tab}` : undefined}
							type="button"
							role="tab"
							aria-selected={selected}
							class="tab text-xs font-semibold tracking-wider uppercase {selected ? 'tab-active' : ''}"
							onclick={() => void showTab(tab)}
						>
							<span class="truncate">{PANES[tab].title}</span>
						</button>
					{/each}
				</div>
			{:else}
				<span class="truncate text-xs font-semibold tracking-wider uppercase opacity-70">
					{PANES[pane].title}
				</span>
			{/if}
			<div class="flex shrink-0 items-center gap-0.5">
				{@render actions?.()}
				<PaneMenu {pane} />
			</div>
		</div>
		{@render toolbar?.()}
	</div>
	{@render children()}
</section>
