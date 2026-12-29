<script lang="ts">
	import { onDestroy, tick } from 'svelte';
	import { flip } from 'svelte/animate';
	import { agentSession } from '../lib/agentSession.svelte';
	import { PANE_IDS, PANES, type PaneId } from '../lib/layout';
	import { startPaneDrag } from '../lib/paneDrag';
	import { withPaneShortcut } from '../lib/paneHints';
	import { PANE_ICONS } from '../lib/paneIcons';
	import { slideDuration } from '../lib/paneMotion';
	import { studio } from '../lib/studioState.svelte';
	import { workspaceLayout } from '../lib/workspaceLayout.svelte';
	import LucideSettings from '~icons/lucide/settings';
	import IconButton from './IconButton.svelte';
	import NoticeDot from './NoticeDot.svelte';

	/**
	 * The strip at the left of the window with an icon for every pane, which shows whether that is on screen,
	 * behind another's tab, or collapsed. Those of panes that share a slot, or open together, stand in one
	 * frame while they are next to each other, and light up with the one pointed at wherever they are. A click brings a pane to the front, collapses the one that is there, or opens one
	 * that is collapsed, with those that were collapsed together with it. Dragging an icon moves its pane, or
	 * pushes the other icons aside. What is dropped here collapses. At the bottom, apart from them, is the
	 * button for the settings. A pane that is hidden with the focus in it hands the focus to its icon.
	 */

	let settingsTitle = $derived(
		studio.hasPendingAppUpdate
			? `Settings (SliderCAD v${studio.appUpdate?.latest_version} available)`
			: studio.hasPendingSkillUpdate
				? 'Settings (agent skill update available)'
				: 'Settings',
	);
	let hoveredPane = $state<PaneId | null>(null);
	let cancelDrag: (() => void) | undefined;

	function paneState(pane: PaneId): 'visible' | 'tabbed' | 'collapsed' {
		if (workspaceLayout.isCollapsed(pane)) return 'collapsed';
		return workspaceLayout.isOnScreen(pane) ? 'visible' : 'tabbed';
	}

	onDestroy(() => cancelDrag?.());

	// Before the workspace is updated, as the README is removed rather than hidden.
	$effect.pre(() => {
		const hidden = PANE_IDS.filter((pane) => !workspaceLayout.isOnScreen(pane));
		if (workspaceLayout.drag) return;
		const held = document.activeElement?.closest<HTMLElement>('[data-workspace-pane]');
		const pane = held?.dataset.workspacePane as PaneId | undefined;
		if (!held || !pane || !hidden.includes(pane)) return;
		void tick().then(() => {
			// Unless something else has taken it by now.
			if (document.activeElement === document.body || held.contains(document.activeElement)) {
				document.getElementById(`pane-dock-${pane}`)?.focus();
			}
		});
	});
</script>

<div class="pane-dock" class:pane-dock--cards={studio.sectionStyle === 'cards'}>
	<div class="pane-dock__panes" role="toolbar" aria-label="Panes" aria-orientation="vertical">
		{#each workspaceLayout.dockIcons as pane, i (pane)}
			{@const state = paneState(pane)}
			{@const group = workspaceLayout.dockGroupOf(pane)}
			{@const joinsPrevious = group.includes(workspaceLayout.dockIcons[i - 1])}
			{@const joinsNext = group.includes(workspaceLayout.dockIcons[i + 1])}
			<div
				animate:flip={{ duration: slideDuration() }}
				role="presentation"
				class="pane-dock__item"
				class:pane-dock__item--group-start={joinsNext && !joinsPrevious}
				class:pane-dock__item--group-mid={joinsNext && joinsPrevious}
				class:pane-dock__item--group-end={joinsPrevious && !joinsNext}
				class:pane-dock__item--group-mate={hoveredPane !== null
					&& hoveredPane !== pane
					&& group.includes(hoveredPane)}
				onpointerenter={() => (hoveredPane = pane)}
				onpointerleave={() => (hoveredPane = null)}
			>
				<IconButton
					id="pane-dock-{pane}"
					icon={PANE_ICONS[pane]}
					size="titlebar"
					class="pane-dock__icon"
					label={PANES[pane].title}
					title={withPaneShortcut(
						`${state === 'visible' ? 'Hide' : 'Show'} ${PANES[pane].title}`,
						pane,
						studio,
					)}
					pressed={state === 'visible'}
					data-pane-state={state}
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
	<IconButton
		label="Settings"
		title={settingsTitle}
		size="titlebar"
		class="pane-dock__icon"
		pressed={studio.settingsOpen}
		onclick={() => (studio.settingsOpen = true)}
	>
		{#if studio.hasPendingAppUpdate || studio.hasPendingSkillUpdate}
			<NoticeDot />
		{/if}
		<LucideSettings aria-hidden="true" />
	</IconButton>
</div>
