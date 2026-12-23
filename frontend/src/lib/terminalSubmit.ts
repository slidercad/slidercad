import type { Terminal } from '@xterm/xterm';

/** How long an agent gets to show what was pasted, and how often to look, in ms. */
const SHOW_TIMEOUT_MS = 2000;
const LOOK_EVERY_MS = 50;
/** How much of the end of a text tells it from others. A prompt too low for all of it shows the end. */
const TAIL_LENGTH = 24;

/** Agents wrap text and draw boxes in their own ways, so only its letters and digits are compared. */
const lettersOf = (text: string) => text.replace(/[^\p{L}\p{N}]/gu, '');

function screenOf(terminal: Terminal): string {
	const { active } = terminal.buffer;
	const lines = Array.from({ length: terminal.rows }, (_, row) => active.getLine(active.baseY + row));
	return lettersOf(lines.map((line) => line?.translateToString(true) ?? '').join(''));
}

/** How often a screen shows a text, or what agents show in place of a long one: "[Pasted text #1 +4 lines]". */
export function timesShown(screen: string, text: string): number {
	const tail = lettersOf(text).slice(-TAIL_LENGTH);
	return screen.split(tail).length + screen.split(/pasted/i).length - 2;
}

/**
 * Pastes text and presses Enter once the agent shows it in its prompt. An agent that is asking something,
 * such as whether it may run a command, ignores the paste, and Enter would answer yes. So without a sign of
 * the text there is no Enter, and the result is false.
 */
export async function submit(terminal: Terminal, text: string, paste: () => void, enter: () => void): Promise<boolean> {
	const before = timesShown(screenOf(terminal), text);
	paste();
	for (let waited = 0; waited < SHOW_TIMEOUT_MS; waited += LOOK_EVERY_MS) {
		await new Promise((resolve) => setTimeout(resolve, LOOK_EVERY_MS));
		if (timesShown(screenOf(terminal), text) > before) {
			enter();
			return true;
		}
	}
	return false;
}
