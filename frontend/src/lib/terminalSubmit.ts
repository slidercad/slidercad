import type { Terminal } from '@xterm/xterm';

/** How long an agent gets to show what was pasted, and how often to look, in ms. */
const SHOW_TIMEOUT_MS = 2000;
const LOOK_EVERY_MS = 50;
/** How much of the end of a text tells it from others. A prompt too low for all of it shows the end. */
const TAIL_LENGTH = 24;

/**
 * What agents show in place of a long text: "[Pasted text #1 +4 lines]", "[Pasted Content 1234 chars]" or
 * "[Pasted ~5 lines]". This is for what `lettersOf` leaves of it.
 */
const PASTE_NOTE = /\[pasted(?:(?:text|content)\d+|\d+(?:line|char))[^[\]]*\]/gi;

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

/** The signs that `after` has more often than `before`. */
function moreOf(signs: string[], before: string, after: string): string[] {
	const count = (text: string, sign: string) => text.split(sign).length;
	return signs.filter((sign) => count(after, sign) > count(before, sign));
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
	const screenBefore = readScreen(terminal);
	const allBefore = readAll(terminal);
	paste();
	for (let waited = 0; waited < SHOW_TIMEOUT_MS; waited += LOOK_EVERY_MS) {
		await new Promise((resolve) => setTimeout(resolve, LOOK_EVERY_MS));
		if (!wanted()) return false;
		const screen = readScreen(terminal);
		const signs = moreOf([tail, ...(screen.match(PASTE_NOTE) ?? [])], screenBefore, screen);
		// All of it takes longer to read, so only when the screen has something.
		if (signs.length > 0 && moreOf(signs, allBefore, readAll(terminal)).length > 0) {
			enter();
			return true;
		}
	}
	return false;
}
