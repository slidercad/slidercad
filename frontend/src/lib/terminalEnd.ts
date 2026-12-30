import type { Terminal } from '@xterm/xterm';

const HIDE_CURSOR = '\x1b[?25l';
/** A program that was killed did not give the mouse back, and text could not be selected. */
const RELEASE_MOUSE = '\x1b[?1000l';

/** Leaves the terminal as something to read, once the program in it has ended and there is nothing to type into. */
export function endTerminal(terminal: Terminal): void {
	terminal.write(HIDE_CURSOR + RELEASE_MOUSE);
}
