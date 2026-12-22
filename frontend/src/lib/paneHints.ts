import { PANE_IDS, PANES, type PaneId } from './layout';

/** The tooltip of a collapsed pane's icon, in the box of its slot's `panes`. */
export function paneIconHint(pane: PaneId, panes: PaneId[], app: { hasDesktop: boolean; os: string }): string {
	const { title, noun } = PANES[pane];
	const others = panes.filter((other) => other !== pane).map((other) => PANES[other].title);
	const together = others.length > 0 ? ` together with ${others.join(' and ')}` : '';
	return `${withPaneShortcut(`Show ${title}${together}`, pane, app)}. Drag to move ${together ? 'only ' : ''}the ${noun}.`;
}

/** A button's tooltip with the keys that show or collapse a pane, which only the desktop app has. */
export function withPaneShortcut(text: string, pane: PaneId, app: { hasDesktop: boolean; os: string }): string {
	if (!app.hasDesktop) return text;
	return `${text} (${app.os === 'darwin' ? '⌘' : 'Ctrl+'}${PANES[pane].digit})`;
}

/**
 * The pane that Ctrl or ⌘ and a digit show or collapse. It goes by the key's place, since some keyboards
 * need Shift to type a digit.
 */
export function paneForKey({ code, ctrlKey, metaKey, altKey, shiftKey }: KeyboardEvent): PaneId | undefined {
	if (!(ctrlKey || metaKey) || altKey || shiftKey) return undefined;
	return PANE_IDS.find((pane) => code === `Digit${PANES[pane].digit}`);
}
