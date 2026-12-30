import type { PaneId } from './layout';
import type { Area, Dock } from './paneDrop';
import { startDrag } from './pointerDrag';
import { workspaceLayout } from './workspaceLayout.svelte';

/**
 * Lets a press on a pane's title, tab or icon in the dock drag that pane, or on the rest of a header all the
 * panes there, once the pointer has gone further than a click. With `groupOnly` the panes are a group of icons
 * that only moves within the dock. Returns what cancels it.
 */
export function startPaneDrag(
	evt: PointerEvent,
	panes: PaneId[],
	{ byIcon = false, groupOnly = false } = {},
): () => void {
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
		icons: workspaceLayout.dockIcons.flatMap((pane) => {
			const icon = document.getElementById(`pane-dock-${pane}`);
			if (!icon) return [];
			const area = areaOf(icon);
			// A framed group's top includes its drag handle above the first icon, while keeping the icon's own bottom.
			const group = icon.closest('.pane-dock__group--framed');
			if (group && group.querySelector('.pane-dock__icon') === icon) {
				const top = areaOf(group).top;
				area.height += area.top - top;
				area.top = top;
			}
			return [{ pane, area }];
		}),
		groups: workspaceLayout.dockGroups(),
		isSource: byIcon,
		groupOnly,
	};
	return startDrag(evt, {
		onStart: () => workspace.setPointerCapture(evt.pointerId),
		onMove: (e) => workspaceLayout.dragTo(panes, e.clientX - origin.left, e.clientY - origin.top, tabs, dock),
		onEnd: (cancelled) => workspaceLayout.endDrag(cancelled),
	});
}

/** The tabs and titles on screen. */
function tabsIn(workspace: Element): HTMLElement[] {
	return [...workspace.querySelectorAll<HTMLElement>('.workspace-pane:not(.workspace-pane--hidden) [data-pane]')];
}
