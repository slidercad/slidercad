import type { Terminal } from '@xterm/xterm';

const HIDE_CURSOR = '\x1b[?25l';

/** Leaves the terminal as something to read, once the agent in it has ended and there is nothing to type into. */
export function endTerminal(terminal: Terminal): void {
	terminal.write(HIDE_CURSOR, () => {
		// An agent that had the screen to itself gives back an empty one. On that, xterm's WebGL renderer (0.19)
		// leaves the backgrounds of what was there, until something is written: a space will do.
		if (isBlank(terminal)) terminal.write(' ');
	});
}

function isBlank({ rows, buffer: { active } }: Terminal): boolean {
	return Array.from({ length: rows }, (_, row) => active.getLine(active.viewportY + row)).every(
		(line) => !line?.translateToString(true),
	);
}
