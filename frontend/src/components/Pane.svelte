<script lang="ts">
	import { onDestroy, tick, type Snippet } from 'svelte';
	import { PANES, placementStyle, type PaneId } from '../lib/layout';
	import { studio } from '../lib/studioState.svelte';
	import { isTextEntry } from '../lib/textEntry';
	import { shouldShowWindowResizeHandles } from '../lib/windowResize';
	import { workspaceLayout } from '../lib/workspaceLayout.svelte';
	import PaneMoveMenu from './PaneMoveMenu.svelte';
	import PaneTabs from './PaneTabs.svelte';

	/**
	 * One of the workspace's panes, in its place in the workspace's grid. Its header has the tabs of the
	 * slot it is in, or its title when it has the slot to itself. Dragging the title or a tab moves that
	 * pane, and right-clicking the header offers the same moves. Behind another tab it stays mounted and
	 * laid out, so it keeps its scroll position.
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

	/** How far the pointer goes, in px, before a press is a drag and not a click. */
	const DRAG_THRESHOLD = 5;

	let tabs = $derived(workspaceLayout.tabsWith(pane));
	let atResizeGrip = $derived(
		workspaceLayout.grid.corner.includes(pane)
			&& shouldShowWindowResizeHandles(studio.hasDesktop, studio.os, studio.windowMaximized),
	);
	let menu = $state<{ pane: PaneId; x: number; y: number; focused: Element | null } | null>(null);
	let dragging = $state(false);
	let stopDrag: (() => void) | null = null;

	onDestroy(() => stopDrag?.());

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
		const target = evt.target as Element;
		if (evt.button !== 0 || target.closest('button:not([data-pane]), [role="menu"]')) return;
		const row = evt.currentTarget as HTMLElement;
		const moved = paneOf(target);
		const workspace = row.closest('.workspace')!.getBoundingClientRect();
		const listeners = new AbortController();
		const options = { signal: listeners.signal, capture: true };

		const end = (cancel: boolean) => {
			listeners.abort();
			stopDrag = null;
			if (!dragging) return;
			dragging = false;
			workspaceLayout.endDrag(cancel);
			// Letting go is not also a click on the tab that was dragged.
			const ignoreClick = (e: MouseEvent) => e.stopPropagation();
			window.addEventListener('click', ignoreClick, { capture: true, once: true });
			setTimeout(() => window.removeEventListener('click', ignoreClick, { capture: true }));
		};
		stopDrag = () => end(true);

		const onMove = (e: PointerEvent) => {
			if (!dragging) {
				if (Math.hypot(e.clientX - evt.clientX, e.clientY - evt.clientY) < DRAG_THRESHOLD) return;
				dragging = true;
				row.setPointerCapture(evt.pointerId);
			}
			workspaceLayout.dragPane(moved, e.clientX - workspace.left, e.clientY - workspace.top);
		};
		const onKeyDown = (e: KeyboardEvent) => {
			if (!dragging || e.key !== 'Escape') return;
			e.preventDefault();
			e.stopPropagation();
			end(true);
		};
		window.addEventListener('pointermove', onMove, options);
		window.addEventListener('pointerup', () => end(false), options);
		window.addEventListener('pointercancel', () => end(true), options);
		window.addEventListener('keydown', onKeyDown, options);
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
	<!-- svelte-ignore a11y_no_static_element_interactions -->
	<div class="nav-pane__header flex shrink-0 flex-col gap-2" oncontextmenu={openMenu}>
		<div class="nav-pane__title-row" class:nav-pane__title-row--dragging={dragging} onpointerdown={startDrag}>
			{#if tabs.length > 1}
				<PaneTabs {tabs} front={pane} onSelect={(tab) => void showTab(tab)} />
			{:else}
				<span
					class="min-w-0 flex-1 truncate text-xs font-semibold tracking-wider uppercase opacity-70"
					title="Drag to move the {PANES[pane].noun}. Right-click for a menu."
				>
					{PANES[pane].title}
				</span>
			{/if}
			{#if actions}
				<div class="flex shrink-0 items-center gap-0.5">{@render actions()}</div>
			{/if}
		</div>
		{@render toolbar?.()}
	</div>
	{@render children()}
</section>

{#if menu}
	<PaneMoveMenu pane={menu.pane} x={menu.x} y={menu.y} onClose={closeMenu} />
{/if}
