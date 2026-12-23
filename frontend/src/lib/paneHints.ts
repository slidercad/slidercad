import { PANE_IDS, PANES, type PaneId } from './layout';

/** The digit that with Ctrl or ⌘ collapses all panes, or opens them again. */
const ALL_PANES_DIGIT = '0';

type App = { hasDesktop: boolean; os: string };

function keysFor(digit: string, { os }: App): string {
	return `${os === 'darwin' ? '⌘' : 'Ctrl+'}${digit}`;
}

/** A button's tooltip with the keys that show or collapse a pane, which only the desktop app has. */
export function withPaneShortcut(text: string, pane: PaneId, app: App): string {
	return app.hasDesktop ? `${text} (${keysFor(PANES[pane].digit, app)})` : text;
}

/** The keys that collapse all panes or open them again, which only the desktop app has. */
export function allPanesKeys(app: App): string | undefined {
	return app.hasDesktop ? keysFor(ALL_PANES_DIGIT, app) : undefined;
}

/** Whether Ctrl or ⌘ is held with a digit. It goes by the key's place, since some keyboards need Shift to type one. */
function pressesDigit({ code, ctrlKey, metaKey, altKey, shiftKey }: KeyboardEvent, digit: string): boolean {
	return (ctrlKey || metaKey) && !altKey && !shiftKey && code === `Digit${digit}`;
}

/** The pane that Ctrl or ⌘ and a digit show or collapse. */
export function paneForKey(event: KeyboardEvent): PaneId | undefined {
	return PANE_IDS.find((pane) => pressesDigit(event, PANES[pane].digit));
}

export function isAllPanesKey(event: KeyboardEvent): boolean {
	return pressesDigit(event, ALL_PANES_DIGIT);
}
