import { Terminal } from '@xterm/xterm';
import { describe, expect, it } from 'vitest';
import { endTerminal } from './terminalEnd';

/** What is in the terminal's first cells once an agent that printed this has ended. */
async function endedAfter(output: string) {
	const terminal = new Terminal({ cols: 20, rows: 5, allowProposedApi: true });
	const written = () => new Promise<void>((resolve) => terminal.write('', resolve));
	terminal.write(output);
	endTerminal(terminal);
	await written();
	await written();
	const line = terminal.buffer.active.getLine(0)!;
	return { screen: terminal.buffer.active.type, cells: [0, 1].map((x) => line.getCell(x)!.getChars()) };
}

describe('endTerminal', () => {
	it('writes to a screen that is left empty, so that it is drawn again', async () => {
		const mascot = '\x1b[?1049h\x1b[H\x1b[48;2;0;0;0mXX\x1b[0m';
		expect(await endedAfter(`${mascot}\x1b[?1049l`)).toEqual({ screen: 'normal', cells: [' ', ''] });
	});

	it('does not move what the next agent prints', async () => {
		const terminal = new Terminal({ cols: 20, rows: 5, allowProposedApi: true });
		endTerminal(terminal);
		terminal.write('\x1bcab');
		await new Promise<void>((resolve) => terminal.write('', resolve));
		await new Promise<void>((resolve) => terminal.write('cd', resolve));
		expect(terminal.buffer.active.getLine(0)!.translateToString(true)).toBe('abcd');
	});

	it('gives the mouse back, to select text with', async () => {
		const terminal = new Terminal({ cols: 20, rows: 5, allowProposedApi: true });
		terminal.write('\x1b[?1003h\x1b[?1006hab');
		endTerminal(terminal);
		await new Promise<void>((resolve) => terminal.write('', resolve));
		expect(terminal.modes.mouseTrackingMode).toBe('none');
	});

	it('leaves what the agent printed as it is', async () => {
		expect(await endedAfter('ab\x1b[H')).toEqual({ screen: 'normal', cells: ['a', 'b'] });
	});
});
