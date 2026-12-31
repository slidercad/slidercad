<script lang="ts">
	import { onDestroy, tick, type Snippet } from 'svelte';
	import { PANES, placementStyle, type PaneId } from '../lib/layout';
	import { startPaneDrag } from '../lib/paneDrag';
	import { studio } from '../lib/studioState.svelte';
	import { workspaceLayout } from '../lib/workspaceLayout.svelte';
	import LucideMinus from '~icons/lucide/minus';
	import LucidePanelLeftClose from '~icons/lucide/panel-left-close';
	import LucidePanelRightClose from '~icons/lucide/panel-right-close';
	import IconButton from './IconButton.svelte';
	import PaneTabs from './PaneTabs.svelte';

	/**
	 * One of the workspace's panes, in its place in the workspace's grid. Its header has the tabs of the
	 * slot it is in, or its title when it has the slot to itself. Dragging a tab moves that pane, and
	 * dragging the header anywhere else moves the slot with all its tabs. A double-click on it collapses the
	 * slot, as does its button when the column has other slots, and the button in the highest header of a
	 * column collapses all of that. Behind another tab or collapsed, the pane stays mounted and laid out, so
	 * it keeps its scroll position.
	 */
	interface Props {
		pane: PaneId;
		id: string;
		/** Buttons at the right of the header. */
		actions?: Snippet;
		/** Rows under the title, inside the header. They may draw nothing. */
		toolbar?: Snippet;
		children: Snippet;
		element?: HTMLElement;
	}

	let { pane, id, actions, toolbar, children, element = $bindable() }: Props = $props();

	let tabs = $derived(workspaceLayout.tabsWith(pane));
	let onRight = $derived(workspaceLayout.sideOf(pane) === 'right');
	let hasColumnButton = $derived(workspaceLayout.isAtTop(pane));
	let isStacked = $derived(workspaceLayout.isStacked(pane));
	/** As many as any of its tabs has, so that every tab leaves the tabs the same room. */
	let reservedButtons = $derived(
		tabs.length > 1
			? Math.max(...tabs.map((tab) => PANES[tab].headerButtons)) + Number(isStacked) + Number(hasColumnButton)
			: 0,
	);
	let placement = $derived(workspaceLayout.placementOf(pane));
	let isSlotDragged = $derived(workspaceLayout.isDraggingSlot(pane));
	/** Its tab is dragged out from among the others, which stay as they are. */
	let isDraggedOut = $derived(
		!isSlotDragged
			&& !workspaceLayout.isTabReorder
			&& workspaceLayout.isOnScreen(pane)
			&& workspaceLayout.isDraggingPane(pane),
	);
	let cancelDrag: (() => void) | undefined;

	onDestroy(() => cancelDrag?.());

	async function showTab(tab: PaneId) {
		studio.showTab(tab);
		// Every pane draws the tabs in its own header, so focus follows to the same tab in the one now in front.
		await tick();
		document.getElementById(`pane-tab-${tab}`)?.focus();
	}

	/** Focus goes to the icon that opens this pane again. */
	async function focusIcon() {
		await tick();
		document.getElementById(`pane-dock-${pane}`)?.focus();
	}

	function collapse() {
		workspaceLayout.collapse(tabs);
		void focusIcon();
	}

	function collapseColumn() {
		workspaceLayout.collapseColumn(pane);
		void focusIcon();
	}

	/** Whether a press in the header's top row is on something of its own there, and not on the title or a tab. */
	function isOnControl(target: EventTarget | null): boolean {
		return target instanceof Element && target.closest('button:not([data-pane])') !== null;
	}

	function startDrag(evt: PointerEvent) {
		if (evt.button !== 0 || isOnControl(evt.target)) return;
		const tab = evt.target instanceof Element ? evt.target.closest<HTMLElement>('[data-pane]') : null;
		cancelDrag = startPaneDrag(evt, tab ? [tab.dataset.pane as PaneId] : tabs);
	}
</script>

<section
	{id}
	bind:this={element}
	data-workspace-pane={pane}
	aria-label={PANES[pane].title}
	class="workspace-pane bg-base-100"
	class:workspace-pane--hidden={!workspaceLayout.isOnScreen(pane)}
	class:workspace-pane--right={onRight}
	class:workspace-pane--dragging={isSlotDragged}
	class:workspace-pane--dragging-body={isDraggedOut}
	class:workspace-pane--lowest={placement.height === undefined}
	style={placementStyle(placement)}
>
	<div class="workspace-pane__content">
		<div class="nav-pane__header">
			<!-- svelte-ignore a11y_no_static_element_interactions -->
			<div
				class="nav-pane__title-row"
				onpointerdown={startDrag}
				ondblclick={(evt) => {
					if (!isOnControl(evt.target)) collapse();
				}}
			>
				{#if tabs.length > 1}
					<PaneTabs {tabs} front={pane} onSelect={(tab) => void showTab(tab)} />
				{:else}
					<span
						class="min-w-0 truncate text-xs font-semibold tracking-wider uppercase"
						title={PANES[pane].title}
						data-pane={pane}
					>
						{PANES[pane].title}
					</span>
				{/if}
				<div class="nav-pane__actions" style:--buttons={reservedButtons}>
					{@render actions?.()}
					{#if isStacked}
						<IconButton icon={LucideMinus} label="Hide Section" title="Hide section" onclick={collapse} />
					{/if}
					{#if hasColumnButton}
						<IconButton
							icon={onRight ? LucidePanelRightClose : LucidePanelLeftClose}
							label="Collapse Column"
							onclick={collapseColumn}
						/>
					{/if}
				</div>
			</div>
			<div class="nav-pane__toolbar">{@render toolbar?.()}</div>
		</div>
		{@render children()}
	</div>
</section>
