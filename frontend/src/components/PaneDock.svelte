<script lang="ts">
	import { onDestroy, tick } from 'svelte';
	import { flip } from 'svelte/animate';
	import { PANE_IDS, PANES, type PaneId } from '../lib/layout';
	import { startPaneDrag } from '../lib/paneDrag';
	import { withPaneShortcut } from '../lib/paneHints';
	import { PANE_ICONS } from '../lib/paneIcons';
	import { slideDuration } from '../lib/paneMotion';
	import { hasNotice } from '../lib/paneNotices';
	import { studio } from '../lib/studioState.svelte';
	import { workspaceLayout } from '../lib/workspaceLayout.svelte';
	import LucideGripHorizontal from '~icons/lucide/grip-horizontal';
	import LucideSettings from '~icons/lucide/settings';
	import IconButton from './IconButton.svelte';
	import NoticeDot from './NoticeDot.svelte';

	/**
	 * The strip at the left of the window with an icon for every pane, which shows whether that is on screen,
	 * behind another's tab, or collapsed. Panes that share a slot or open together stay grouped in one frame,
	 * highlight together on hover, and move together when reordered in the dock. A click brings a pane to the
	 * front, collapses the one that is there, or opens one that is collapsed, with those that were collapsed
	 * together with it. Dragging an icon moves its pane, or reorders the dock. The handle above a group moves the
	 * whole group in the dock. What is dropped here collapses. At the bottom, apart from them, is the button for
	 * the settings. A pane that is hidden with the focus in it hands the focus to its icon.
	 */

	let settingsTitle = $derived(
		studio.hasPendingAppUpdate
			? `Settings (SliderCAD v${studio.appUpdate?.latest_version} available)`
			: studio.hasPendingSkillUpdate
				? 'Settings (agent skill update available)'
				: 'Settings',
	);
	let hoveredGroup = $state<string | null>(null);
	let cancelDrag: (() => void) | undefined;

	function paneState(pane: PaneId): 'visible' | 'tabbed' | 'collapsed' {
		if (workspaceLayout.isCollapsed(pane)) return 'collapsed';
		return workspaceLayout.isOnScreen(pane) ? 'visible' : 'tabbed';
	}

	/** Stable across intra-group icon reorders so the group frame and handle never remount or bounce. */
	function groupKey(group: PaneId[]): string {
		return [...group].sort().join(',');
	}

	/** The handle of a group, or its frame beside the icons, drags all of it. The icons drag themselves. */
	function dragGroup(evt: PointerEvent, group: PaneId[]): void {
		if (evt.button !== 0 || (evt.target instanceof Element && evt.target.closest('button'))) return;
		cancelDrag = startPaneDrag(evt, [...group], { byIcon: true, groupOnly: true });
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
		{#each workspaceLayout.dockIconGroups as group (groupKey(group))}
			{@const key = groupKey(group)}
			{@const grouped = group.length > 1}
			{@const groupCollapsed = grouped && group.every((member) => workspaceLayout.isCollapsed(member))}
			{@const groupHovered = grouped && hoveredGroup === key}
			{@const dragged = workspaceLayout.drag?.panes ?? []}
			{@const groupDragging = grouped && dragged.length > 1 && group.includes(dragged[0])}
			<div
				animate:flip={{ duration: slideDuration() }}
				role="presentation"
				class="pane-dock__group"
				class:pane-dock__group--framed={grouped}
				class:pane-dock__group--collapsed={groupCollapsed}
				class:pane-dock__group--hovered={groupHovered}
				class:pane-dock__group--dragging={groupDragging}
				onpointerdown={grouped ? (evt) => dragGroup(evt, group) : undefined}
				onpointerenter={grouped ? () => (hoveredGroup = key) : undefined}
				onpointerleave={grouped
					? () => {
							if (hoveredGroup === key) hoveredGroup = null;
						}
					: undefined}
			>
				{#if grouped}
					<div class="pane-dock__group-handle" role="presentation" title="Drag to reorder group">
						<LucideGripHorizontal aria-hidden="true" />
					</div>
				{/if}
				<div class="pane-dock__group-icons" role="presentation">
					{#each group as pane (pane)}
						{@const state = paneState(pane)}
						<div animate:flip={{ duration: slideDuration() }} role="presentation" class="pane-dock__item">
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
									workspaceLayout.dockIcons,
								)}
								pressed={state === 'visible'}
								data-pane-state={state}
								onclick={() => studio.togglePane(pane)}
								onpointerdown={(evt) => {
									if (evt.button === 0) cancelDrag = startPaneDrag(evt, [pane], { byIcon: true });
								}}
							>
								{#if hasNotice(pane)}
									<NoticeDot tone="info" />
								{/if}
							</IconButton>
						</div>
					{/each}
				</div>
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
