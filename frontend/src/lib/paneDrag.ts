import type { PaneId } from './layout';
import type { Area, Dock } from './paneDrop';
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

	const end = (cancel: boolean) => {
		listeners.abort();
		if (!dragging) return;
		dragging = false;
		workspaceLayout.endDrag(cancel);
		// Letting go is not also a click on the tab or icon that was dragged.
		const ignoreClick = (e: MouseEvent) => e.stopPropagation();
		window.addEventListener('click', ignoreClick, { capture: true, once: true });
		setTimeout(() => window.removeEventListener('click', ignoreClick, { capture: true }));
	};
	const onMove = (e: PointerEvent) => {
		if (!dragging) {
			if (Math.hypot(e.clientX - evt.clientX, e.clientY - evt.clientY) < DRAG_THRESHOLD) return;
			dragging = true;
			workspace.setPointerCapture(evt.pointerId);
		}
		workspaceLayout.dragTo(panes, e.clientX - origin.left, e.clientY - origin.top, tabs, dock);
	};
	const onKeyDown = (e: KeyboardEvent) => {
		if (!dragging || e.key !== 'Escape') return;
		e.preventDefault();
		e.stopPropagation();
		end(true);
	};
	window.addEventListener('pointermove', onMove, options);
	// WebKit selects the text the pointer passes over, even when the press was on text that cannot be selected.
	window.addEventListener('selectstart', (e) => e.preventDefault(), options);
	window.addEventListener('pointerup', () => end(false), options);
	window.addEventListener('pointercancel', () => end(true), options);
	window.addEventListener('keydown', onKeyDown, options);
	return () => end(true);
}

/** The tabs and titles on screen. */
function tabsIn(workspace: Element): HTMLElement[] {
	return [...workspace.querySelectorAll<HTMLElement>('.workspace-pane:not(.workspace-pane--hidden) [data-pane]')];
}
