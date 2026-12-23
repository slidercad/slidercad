<script lang="ts">
	import { onDestroy, tick } from 'svelte';
	import { agentSession } from '../lib/agentSession.svelte';
	import { PANES, type PaneId, type Side } from '../lib/layout';
	import { startPaneDrag } from '../lib/paneDrag';
	import { paneIconHint } from '../lib/paneHints';
	import { PANE_ICONS } from '../lib/paneIcons';
	import { studio } from '../lib/studioState.svelte';
	import { workspaceLayout } from '../lib/workspaceLayout.svelte';
	import LucideGripHorizontal from '~icons/lucide/grip-horizontal';
	import IconButton from './IconButton.svelte';
	import NoticeDot from './NoticeDot.svelte';

	/**
	 * The strip at a side of the window with a box for each slot collapsed there, or nothing while none is.
	 * A box has an icon for each of the slot's tabs. A click on one opens the slot where it was, with that
	 * tab in front, and dragging one moves only its pane: among the icons, or back on screen. The grip of a
	 * box with several moves them together.
	 */
	let { side }: { side: Side } = $props();

	let slots = $derived(workspaceLayout.collapsedSlots(side));
	let cancelDrag: (() => void) | undefined;

	onDestroy(() => cancelDrag?.());

	async function open(pane: PaneId) {
		studio.showTab(pane);
		await tick();
		document.getElementById(`pane-collapse-${pane}`)?.focus();
	}
</script>

{#if slots.length > 0}
	<div
		class="pane-rail pane-rail--{side}"
		class:pane-rail--cards={studio.sectionStyle === 'cards'}
		role="group"
		aria-label="Collapsed panes"
	>
		{#each slots as panes (panes.join())}
			<div class="pane-rail__box">
				{#if panes.length > 1}
					<!-- svelte-ignore a11y_no_static_element_interactions -->
					<div
						class="pane-rail__grip"
						onpointerdown={(evt) => {
							if (evt.button === 0) cancelDrag = startPaneDrag(evt, panes);
						}}
					>
						<LucideGripHorizontal aria-hidden="true" />
					</div>
				{/if}
				{#each panes as pane (pane)}
					<IconButton
						id="pane-rail-{pane}"
						icon={PANE_ICONS[pane]}
						size="titlebar"
						label="Show {PANES[pane].title}"
						title={paneIconHint(pane, panes, studio)}
						onclick={() => void open(pane)}
						onpointerdown={(evt) => {
							if (evt.button === 0) cancelDrag = startPaneDrag(evt, [pane]);
						}}
					>
						{#if pane === 'agent' && agentSession.unseen}
							<NoticeDot tone="info" />
						{/if}
					</IconButton>
				{/each}
			</div>
		{/each}
	</div>
{/if}
