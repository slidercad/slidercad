import { isAllPanesKey, paneForKey } from './paneHints';

/** What a key does in the AI agent's terminal: `terminal` leaves it to the agent, `app` to SliderCAD. */
export type TerminalKey = 'terminal' | 'app' | 'copy' | 'paste' | 'newline';

/**
 * Nearly every key belongs to the agent. The app keeps those that show or hide panes, which are the way out of
 * the terminal, and the one for settings. On macOS it keeps all with ⌘, which no terminal program gets.
 */
export function terminalKey(
	event: KeyboardEvent,
	{ mac, hasSelection }: { mac: boolean; hasSelection: boolean },
): TerminalKey {
	const { ctrlKey, metaKey, altKey, shiftKey } = event;
	// An input method that is composing has the key. WebKit says so only by the code for the one that ends it.
	if (event.isComposing || event.keyCode === 229) return 'terminal';
	const key = event.key.toLowerCase();
	if (key === 'enter' && shiftKey && !ctrlKey && !metaKey && !altKey) return 'newline';
	if (altKey || !(ctrlKey || metaKey)) return 'terminal';
	if (paneForKey(event) || isAllPanesKey(event) || (key === ',' && !shiftKey)) return 'app';
	if (mac) {
		if (!metaKey) return 'terminal';
		if (key === 'c' && hasSelection) return 'copy';
		return key === 'v' ? 'paste' : 'app';
	}
	if (!ctrlKey) return 'terminal';
	// Ctrl+C interrupts the agent, unless there is text selected to copy.
	if (key === 'c' && (hasSelection || shiftKey)) return 'copy';
	return key === 'v' ? 'paste' : 'terminal';
}
