import { PANE_IDS, PANES, type PaneId } from './layout';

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
