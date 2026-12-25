import type { PaneId } from './layout';
import type { Area, Dock } from './paneDrop';
import { followPointer } from './pointerDrag';
import { workspaceLayout } from './workspaceLayout.svelte';

/** How far the pointer goes, in px, before a press is a drag and not a click. */
const DRAG_THRESHOLD = 5;

/**
 * Lets a press on a pane's title, tab or icon in the dock drag that pane, or on the rest of a header all the
 * panes there, once the pointer has gone further than a click. Returns what cancels it.
 */
export function startPaneDrag(evt: PointerEvent, panes: PaneId[], { byIcon = false } = {}): () => void {
	const workspace = document.querySelector('.workspace')!;
	const origin = workspace.getBoundingClientRect();
	const areaOf = (element: Element): Area => {
		const { left, top, width, height } = element.getBoundingClientRect();
		return { left: left - origin.left, top: top - origin.top, width, height };
	};
	const tabs = tabsIn(workspace).map((tab) => ({ pane: tab.dataset.pane as PaneId, area: areaOf(tab) }));
	const dock: Dock = {
		// All of the window beside the workspace, however little of it the icons take.
		area: { left: -origin.left, top: 0, width: origin.left, height: origin.height },
		icons: workspaceLayout.dockOrder.flatMap((pane) => {
			const icon = document.getElementById(`pane-dock-${pane}`);
			return icon ? [{ pane, area: areaOf(icon) }] : [];
		}),
		isSource: byIcon,
	};
	const listeners = new AbortController();
	const options = { signal: listeners.signal, capture: true };
	let dragging = false;

	const onMove = (e: PointerEvent) => {
		if (!dragging) {
			if (Math.hypot(e.clientX - evt.clientX, e.clientY - evt.clientY) < DRAG_THRESHOLD) return;
			dragging = true;
			workspace.setPointerCapture(evt.pointerId);
		}
		workspaceLayout.dragTo(panes, e.clientX - origin.left, e.clientY - origin.top, tabs, dock);
	};
	const cancel = followPointer(evt, onMove, (cancelled) => {
		listeners.abort();
		if (!dragging) return;
		dragging = false;
		workspaceLayout.endDrag(cancelled);
		ignoreClick();
	});
	const giveUp = () => {
		if (!dragging) return;
		cancel();
		ignoreClickOnRelease();
	};
	const onKeyDown = (e: KeyboardEvent) => {
		if (!dragging) return;
		// The app does not get the key: a shortcut would change the panes as the drag shows them for now.
		e.preventDefault();
		e.stopPropagation();
		if (e.key === 'Escape') giveUp();
	};
	// WebKit selects the text the pointer passes over, even when the press was on text that cannot be selected.
	window.addEventListener('selectstart', (e) => e.preventDefault(), options);
	window.addEventListener('keydown', onKeyDown, options);
	// The tabs and icons are no longer where they were when it started.
	window.addEventListener('resize', giveUp, options);
	return cancel;
}

/** Letting go is not also a click on the tab or icon that was dragged. Call as it is let go. */
function ignoreClick(): void {
	const ignore = (e: MouseEvent) => e.stopPropagation();
	window.addEventListener('click', ignore, { capture: true, once: true });
	setTimeout(() => window.removeEventListener('click', ignore, { capture: true }));
}

/** The same, for a drag that ended while the button is still held. */
function ignoreClickOnRelease(): void {
	const listeners = new AbortController();
	const options = { signal: listeners.signal, capture: true };
	const release = () => {
		listeners.abort();
		ignoreClick();
	};
	window.addEventListener('pointerup', release, options);
	// A release that never came: the next press is a click of its own.
	window.addEventListener('pointerdown', () => listeners.abort(), options);
}

/** The tabs and titles on screen. */
function tabsIn(workspace: Element): HTMLElement[] {
	return [...workspace.querySelectorAll<HTMLElement>('.workspace-pane:not(.workspace-pane--hidden) [data-pane]')];
}
