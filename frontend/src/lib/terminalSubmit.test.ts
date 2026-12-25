import { Terminal } from '@xterm/xterm';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { submit } from './terminalSubmit';

const TEXT = 'Make a new model.\n\nThe part: a hook for a broom, held by two M4 screws.';
const ASKING = '\r\nRun rm -rf build?\r\n> 1. Yes  2. No\r\n';

describe('submit', () => {
	let terminal: Terminal;
	const enter = vi.fn();

	async function print(output: string) {
		terminal.write(output);
		await vi.runAllTimersAsync();
	}

	/** Submits the text to an agent that prints this in answer. */
	async function submitTo(output: string, wanted = () => true) {
		const result = submit(terminal, TEXT, () => terminal.write(output), enter, wanted);
		await vi.runAllTimersAsync();
		const sent = await result;
		expect(enter).toHaveBeenCalledTimes(sent ? 1 : 0);
		return sent;
	}

	beforeEach(() => {
		vi.useFakeTimers();
		enter.mockClear();
		terminal = new Terminal({ cols: 40, rows: 6, allowProposedApi: true });
	});
	afterEach(() => {
		terminal.dispose();
		vi.useRealTimers();
	});

	it('presses Enter once the agent shows the text, however it wraps it', async () => {
		expect(await submitTo('│ > The part: a hook for a broom, held │\r\n│   by two M4 screws. │')).toBe(true);
	});

	it.each([
		'[Pasted text #1 +4 lines]', // Claude Code
		'[Pasted text #1 612 chars]', // Antigravity
		'[Pasted Content 1234 chars]', // Codex
		'[Pasted Text: 5 lines]', // Gemini CLI
		'[Pasted ~5 lines]', // OpenCode
		'[Pasted text │\r\n│ #1 +4 lines]',
	])('knows the note agents put in place of a long text: %s', async (note) => {
		expect(await submitTo(`│ > ${note} │`)).toBe(true);
	});

	it('knows the note of this paste from that of an earlier one, which may scroll away for it', async () => {
		await print('> [Pasted text #1 +4 lines]\r\n1\r\n2\r\n3\r\n4\r\n5');
		expect(await submitTo('\r\n> [Pasted text #2 +4 lines]')).toBe(true);
	});

	it('leaves an agent alone that is asking something, also when an earlier text still shows', async () => {
		await print('> [Pasted text #1 +4 lines]\r\nheld by two M4 screws.');
		expect(await submitTo(ASKING)).toBe(false);
	});

	it.each(['Copied and pasted 3 lines into [notes].', 'Editing [pasted_v2] and [pasted-line-3].', 'See [pasted 2].'])(
		'does not take what an agent says about pasting for the text: %s',
		async (output) => {
			expect(await submitTo(output + ASKING)).toBe(false);
		},
	);

	it('does not take an earlier text for this one when it scrolls back into view', async () => {
		await print(`> [Pasted text #1 +4 lines]\r\nheld by two M4 screws.\r\n1\r\n2\r\n3\r\n4${ASKING}`);
		const result = submit(
			terminal,
			TEXT,
			() => terminal.resize(40, 20),
			enter,
			() => true,
		);
		await vi.runAllTimersAsync();
		expect(await result).toBe(false);
		expect(enter).not.toHaveBeenCalled();
	});

	it('does not take a transcript that is printed again for a new text', async () => {
		await print(`held by two M4 screws.${ASKING}`);
		expect(await submitTo(`\x1b[2J\x1b[Hheld by two M4 screws.${ASKING}`)).toBe(false);
	});

	it('gives up when the agent it is for has gone, whatever shows then', async () => {
		let running = true;
		setTimeout(() => {
			running = false;
			terminal.write('> [Pasted text #1 +4 lines]\r\nDo you trust this folder?');
		}, 500);
		expect(await submitTo('', () => running)).toBe(false);
	});
});
