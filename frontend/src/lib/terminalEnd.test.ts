import { Terminal } from '@xterm/xterm';
import { describe, expect, it } from 'vitest';
import { endTerminal } from './terminalEnd';

describe('endTerminal', () => {
	it('gives the mouse back, to select text with', async () => {
		const terminal = new Terminal({ cols: 20, rows: 5, allowProposedApi: true });
		terminal.write('\x1b[?1003h\x1b[?1006hab');
		endTerminal(terminal);
		await new Promise<void>((resolve) => terminal.write('', resolve));
		expect(terminal.modes.mouseTrackingMode).toBe('none');
	});

	it('leaves what the agent printed as it is', async () => {
		const terminal = new Terminal({ cols: 20, rows: 5, allowProposedApi: true });
		terminal.write('ab\x1b[H');
		endTerminal(terminal);
		await new Promise<void>((resolve) => terminal.write('', resolve));
		const line = terminal.buffer.active.getLine(0)!;
		expect([0, 1].map((x) => line.getCell(x)!.getChars())).toEqual(['a', 'b']);
	});
});
