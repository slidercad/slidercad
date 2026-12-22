<script lang="ts">
	import { onDestroy, tick, type Snippet } from 'svelte';
	import { PANES, placementStyle, type PaneId } from '../lib/layout';
	import { startPaneDrag } from '../lib/paneDrag';
	import { withPaneShortcut } from '../lib/paneHints';
	import { studio } from '../lib/studioState.svelte';
	import { isTextEntry } from '../lib/textEntry';
	import { shouldShowWindowResizeHandles } from '../lib/windowResize';
	import { workspaceLayout } from '../lib/workspaceLayout.svelte';
	import LucidePanelLeftClose from '~icons/lucide/panel-left-close';
	import LucidePanelRightClose from '~icons/lucide/panel-right-close';
	import IconButton from './IconButton.svelte';
	import PaneMoveMenu from './PaneMoveMenu.svelte';
	import PaneTabs from './PaneTabs.svelte';

	/**
	 * One of the workspace's panes, in its place in the workspace's grid. Its header has the tabs of the
	 * slot it is in, or its title when it has the slot to itself. Dragging the title or a tab moves that
	 * pane, and right-clicking the header offers the same places. Its button, or a double-click on the
	 * header, collapses the slot with all its tabs. Behind another tab or collapsed, the pane stays mounted and laid out, so
	 * it keeps its scroll position.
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
	let collapseLabel = $derived(`Collapse ${tabs.map((tab) => PANES[tab].title).join(' and ')}`);
	/** As many as any of its tabs has, so that every tab leaves the tabs the same room. */
	let reservedButtons = $derived(tabs.length > 1 ? Math.max(...tabs.map((tab) => PANES[tab].headerButtons)) : 0);
	let atResizeGrip = $derived(
		workspaceLayout.hasWindowCorner
			&& workspaceLayout.grid.corner.includes(pane)
			&& shouldShowWindowResizeHandles(studio.hasDesktop, studio.os, studio.windowMaximized),
	);
	let menu = $state<{ pane: PaneId; x: number; y: number; focused: Element | null } | null>(null);
	let cancelDrag: (() => void) | undefined;

	onDestroy(() => cancelDrag?.());

	/** The pane an event in the header is about: the one whose tab it is on, or this one. */
	function paneOf(target: EventTarget | null): PaneId {
		const tab = target instanceof Element ? target.closest<HTMLElement>('[data-pane]') : null;
		return (tab?.dataset.pane as PaneId | undefined) ?? pane;
	}

	async function showTab(tab: PaneId) {
		studio.showTab(tab);
		// Every pane draws the tabs in its own header, so focus follows to the same tab in the one now in front.
		await tick();
		document.getElementById(`pane-tab-${tab}`)?.focus();
	}

	async function collapse() {
		workspaceLayout.collapse(pane);
		await tick();
		document.getElementById(`pane-rail-${pane}`)?.focus();
	}

	/** Whether a press in the header's top row is on something of its own there, and not on the title or a tab. */
	function isOnControl(target: EventTarget | null): boolean {
		return target instanceof Element && target.closest('button:not([data-pane]), [role="menu"]') !== null;
	}

	function openMenu(evt: MouseEvent) {
		if (evt.defaultPrevented || (evt.target instanceof Element && isTextEntry(evt.target))) return;
		evt.preventDefault();
		menu = { pane: paneOf(evt.target), x: evt.clientX, y: evt.clientY, focused: document.activeElement };
	}

	function closeMenu() {
		if (menu?.focused instanceof HTMLElement) menu.focused.focus();
		menu = null;
	}

	function startDrag(evt: PointerEvent) {
		if (evt.button === 0 && !isOnControl(evt.target)) cancelDrag = startPaneDrag(evt, [paneOf(evt.target)]);
	}
</script>

<section
	{id}
	bind:this={element}
	aria-label={PANES[pane].title}
	class="workspace-pane bg-base-100"
	class:workspace-pane--hidden={!workspaceLayout.isOnScreen(pane)}
	class:workspace-pane--corner={atResizeGrip}
	style={placementStyle(workspaceLayout.placementOf(pane))}
>
	<!-- svelte-ignore a11y_no_static_element_interactions -->
	<div class="nav-pane__header flex shrink-0 flex-col gap-2" oncontextmenu={openMenu}>
		<div
			class="nav-pane__title-row"
			onpointerdown={startDrag}
			ondblclick={(evt) => {
				if (!isOnControl(evt.target)) void collapse();
			}}
		>
			{#if tabs.length > 1}
				<PaneTabs {tabs} front={pane} onSelect={(tab) => void showTab(tab)} />
			{:else}
				<span
					class="min-w-0 truncate text-xs font-semibold tracking-wider uppercase opacity-70"
					title={PANES[pane].title}
					data-pane={pane}
				>
					{PANES[pane].title}
				</span>
			{/if}
			<div class="nav-pane__actions" style:--buttons={reservedButtons}>
				{@render actions?.()}
				<IconButton
					id="pane-collapse-{pane}"
					icon={workspaceLayout.sideOf(pane) === 'left' ? LucidePanelLeftClose : LucidePanelRightClose}
					label={collapseLabel}
					title={withPaneShortcut(collapseLabel, pane, studio)}
					onclick={() => void collapse()}
				/>
			</div>
		</div>
		{@render toolbar?.()}
	</div>
	{@render children()}
</section>

{#if menu}
	<PaneMoveMenu pane={menu.pane} x={menu.x} y={menu.y} onCollapse={() => void collapse()} onClose={closeMenu} />
{/if}
