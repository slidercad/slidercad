import type { Terminal } from '@xterm/xterm';

const HIDE_CURSOR = '\x1b[?25l';
/** An agent that was killed did not give the mouse back, and text could not be selected. */
const RELEASE_MOUSE = '\x1b[?1000l';

/** Leaves the terminal as something to read, once the agent in it has ended and there is nothing to type into. */
export function endTerminal(terminal: Terminal): void {
	terminal.write(HIDE_CURSOR + RELEASE_MOUSE, () => {
		// An agent that had the screen to itself gives back an empty one. On that, xterm's WebGL renderer (0.19)
		// leaves the backgrounds of what was there, until something is written: a space will do.
		// The next agent may have the terminal by now, so the cursor goes back to where it was.
		if (isBlank(terminal)) terminal.write(' \b');
	});
}

function isBlank({ rows, buffer: { active } }: Terminal): boolean {
	return Array.from({ length: rows }, (_, row) => active.getLine(active.viewportY + row)).every(
		(line) => !line?.translateToString(true),
	);
}
