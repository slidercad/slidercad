import type { Terminal } from '@xterm/xterm';

/** How long an agent gets to show what was pasted, and how often to look, in ms. */
const SHOW_TIMEOUT_MS = 2000;
const LOOK_EVERY_MS = 50;
/** How much of the end of a text tells it from others. A prompt too low for all of it shows the end. */
const TAIL_LENGTH = 24;

/**
 * What agents show in place of a long text, as `lettersOf` leaves it: "[Pasted text #1 +4 lines]",
 * "[Pasted Content 1234 chars]" or "[Pasted ~5 lines]". Each has a number.
 */
const PASTE_NOTE = /\[pasted[^[\]]*\d[^[\]]*\]/gi;

/** Agents wrap text and draw boxes in their own ways, so only letters, digits and a note's brackets count. */
const lettersOf = (text: string) => text.replace(/[^\p{L}\p{N}[\]]/gu, '');

/** The text from a line of the terminal's buffer to its end, which is that of the screen. */
function readFrom(terminal: Terminal, first: number): string {
	const { active } = terminal.buffer;
	const lines = Array.from({ length: active.length - first }, (_, row) => active.getLine(first + row));
	return lettersOf(lines.map((line) => line?.translateToString(true) ?? '').join(''));
}

const readScreen = (terminal: Terminal) => readFrom(terminal, terminal.buffer.active.baseY);
const readAll = (terminal: Terminal) => readFrom(terminal, 0);

/** Whether `after` shows the end of the text, or some note of a paste, more often than `before`. */
function showsMore(before: string, after: string, tail: string): boolean {
	const count = (screen: string, sign: string) => screen.split(sign).length;
	return [tail, ...(after.match(PASTE_NOTE) ?? [])].some((sign) => count(after, sign) > count(before, sign));
}

/**
 * Pastes text and presses Enter once the agent shows it in its prompt. An agent that is asking something,
 * such as whether it may run a command, ignores the paste, and Enter would answer yes. So Enter is pressed
 * only for the text itself or an agent's note of a paste, and only when that is new both on the screen and
 * in all the terminal holds: an earlier one can come back into view. Without such a sign in time, or once
 * the text is no longer `wanted`, there is no Enter and the result is false.
 */
export async function submit(
	terminal: Terminal,
	text: string,
	paste: () => void,
	enter: () => void,
	wanted: () => boolean,
): Promise<boolean> {
	const tail = lettersOf(text).slice(-TAIL_LENGTH);
	const screen = readScreen(terminal);
	const all = readAll(terminal);
	paste();
	for (let waited = 0; waited < SHOW_TIMEOUT_MS; waited += LOOK_EVERY_MS) {
		await new Promise((resolve) => setTimeout(resolve, LOOK_EVERY_MS));
		if (!wanted()) return false;
		if (showsMore(screen, readScreen(terminal), tail) && showsMore(all, readAll(terminal), tail)) {
			enter();
			return true;
		}
	}
	return false;
}
