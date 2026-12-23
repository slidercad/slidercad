import type { Terminal } from '@xterm/xterm';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { submit } from './terminalSubmit';

const TEXT = 'Make a new model.\n\nThe part: a hook for a broom, held by two M4 screws.';

describe('submit', () => {
	let screen: string[];
	const terminal = {
		rows: 6,
		buffer: { active: { baseY: 0, getLine: (row: number) => ({ translateToString: () => screen[row] ?? '' }) } },
	} as unknown as Terminal;
	const enter = vi.fn();

	/** Submits the text to an agent that then shows these lines. */
	async function submitTo(...shown: string[]) {
		const result = submit(terminal, TEXT, () => (screen = shown), enter);
		await vi.runAllTimersAsync();
		return result;
	}

	beforeEach(() => {
		vi.useFakeTimers();
		enter.mockClear();
		screen = [];
	});
	afterEach(() => vi.useRealTimers());

	it('presses Enter once the agent shows the text, however it wraps it', async () => {
		expect(await submitTo('│ > The part: a hook for a broom, held │', '│   by two M4 screws. │')).toBe(true);
		expect(enter).toHaveBeenCalledTimes(1);
	});

	it('knows the note agents put in place of a long text', async () => {
		expect(await submitTo('> [Pasted text #1 +4 lines]')).toBe(true);
		expect(enter).toHaveBeenCalledTimes(1);
	});

	it('leaves an agent alone that is asking something, also when an earlier text still shows', async () => {
		screen = ['> [Pasted text #1 +4 lines]', 'held by two M4 screws.'];
		expect(await submitTo(...screen, 'Run rm -rf build? 1. Yes 2. No')).toBe(false);
		expect(enter).not.toHaveBeenCalled();
	});
});
