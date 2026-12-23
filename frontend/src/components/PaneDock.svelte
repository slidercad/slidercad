<script lang="ts">
	import { onDestroy } from 'svelte';
	import { flip } from 'svelte/animate';
	import { agentSession } from '../lib/agentSession.svelte';
	import { PANES } from '../lib/layout';
	import { startPaneDrag } from '../lib/paneDrag';
	import { withPaneShortcut } from '../lib/paneHints';
	import { PANE_ICONS } from '../lib/paneIcons';
	import { slideDuration } from '../lib/paneMotion';
	import { studio } from '../lib/studioState.svelte';
	import { workspaceLayout } from '../lib/workspaceLayout.svelte';
	import IconButton from './IconButton.svelte';
	import NoticeDot from './NoticeDot.svelte';

	/**
	 * The strip at the left of the window with an icon for every pane, lit while the pane is open: in front, or
	 * behind another's tab. A click brings a pane to the front, collapses the one that is there, or opens one
	 * that is collapsed, with those that were collapsed together with it. Dragging an icon moves its pane, or
	 * pushes the other icons aside. What is dropped here collapses.
	 */

	let cancelDrag: (() => void) | undefined;

	onDestroy(() => cancelDrag?.());
</script>

<div
	class="pane-dock"
	class:pane-dock--cards={studio.sectionStyle === 'cards'}
	role="toolbar"
	aria-label="Panes"
	aria-orientation="vertical"
>
	{#each workspaceLayout.dockIcons as pane (pane)}
		<div animate:flip={{ duration: slideDuration() }}>
			<IconButton
				id="pane-dock-{pane}"
				icon={PANE_ICONS[pane]}
				size="titlebar"
				class="pane-dock__icon"
				label={PANES[pane].title}
				title={withPaneShortcut(PANES[pane].title, pane, studio)}
				pressed={!workspaceLayout.isCollapsed(pane)}
				onclick={() => studio.togglePane(pane)}
				onpointerdown={(evt) => {
					if (evt.button === 0) cancelDrag = startPaneDrag(evt, [pane], { byIcon: true });
				}}
			>
				{#if pane === 'agent' && agentSession.unseen}
					<NoticeDot tone="info" />
				{/if}
			</IconButton>
		</div>
	{/each}
</div>
