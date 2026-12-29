import { PANE_IDS, type PaneId } from './layout';

/** The digit that with Ctrl or ⌘ collapses all panes, or opens them again. */
const ALL_PANES_DIGIT = '0';

type App = { hasDesktop: boolean; os: string };

function keysFor(digit: string, { os }: App): string {
	return `${os === 'darwin' ? '⌘' : 'Ctrl+'}${digit}`;
}

/** A button's tooltip with the keys that show or collapse a pane, by its position in the dock. */
export function withPaneShortcut(text: string, pane: PaneId, app: App, order: readonly PaneId[] = PANE_IDS): string {
	const index = order.indexOf(pane);
	return app.hasDesktop && index !== -1 ? `${text} (${keysFor(String(index + 1), app)})` : text;
}

/** The keys that collapse all panes or open them again, which only the desktop app has. */
export function allPanesKeys(app: App): string | undefined {
	return app.hasDesktop ? keysFor(ALL_PANES_DIGIT, app) : undefined;
}

/** Whether Ctrl or ⌘ is held with a digit. It goes by the key's place, since some keyboards need Shift to type one. */
function pressesDigit({ code, ctrlKey, metaKey, altKey, shiftKey }: KeyboardEvent, digit: string): boolean {
	return (ctrlKey || metaKey) && !altKey && !shiftKey && code === `Digit${digit}`;
}

/** The pane that Ctrl or ⌘ and a digit show or collapse, following the dock's order. */
export function paneForKey(event: KeyboardEvent, order: readonly PaneId[] = PANE_IDS): PaneId | undefined {
	return order.find((_, index) => pressesDigit(event, String(index + 1)));
}

export function isAllPanesKey(event: KeyboardEvent): boolean {
	return pressesDigit(event, ALL_PANES_DIGIT);
}
