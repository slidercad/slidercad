import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('./api', async () => (await import('./testing/studio')).mockedApi());

import { followBuildOutput, newBuildId, OUTPUT_PAUSE_MS } from './buildOutput';
import { mockApi } from './testing/studio';

describe('newBuildId', () => {
	it('gives every build a name of its own', () => {
		const ids = Array.from({ length: 50 }, newBuildId);
		expect(new Set(ids).size).toBe(ids.length);
		for (const id of ids) expect(id).toMatch(/^[0-9a-f]{32}$/);
	});
});

describe('followBuildOutput', () => {
	const onOutput = vi.fn();
	let answers: ((output: string) => void)[];

	beforeEach(() => {
		vi.useFakeTimers();
		onOutput.mockReset();
		answers = [];
		mockApi.getBuildOutput.mockReset();
		mockApi.getBuildOutput.mockImplementation(
			() => new Promise((resolve) => answers.push((output) => resolve({ ok: true, output }))),
		);
	});

	afterEach(() => {
		vi.useRealTimers();
	});

	it('does not ask about a quick build, and at once about one that has gone on for a while', async () => {
		const stopQuick = followBuildOutput('quick', Date.now(), onOutput);
		await vi.advanceTimersByTimeAsync(OUTPUT_PAUSE_MS - 1);
		stopQuick();
		await vi.advanceTimersByTimeAsync(OUTPUT_PAUSE_MS);
		expect(mockApi.getBuildOutput).not.toHaveBeenCalled();

		const stop = followBuildOutput('slow', Date.now() - 60_000, onOutput);
		await vi.advanceTimersByTimeAsync(0);
		expect(mockApi.getBuildOutput.mock.calls.map(([id]) => id)).toEqual(['slow']);
		stop();
	});

	it('asks again only once it has an answer', async () => {
		const stop = followBuildOutput('b', 0, onOutput);
		await vi.advanceTimersByTimeAsync(OUTPUT_PAUSE_MS * 20);
		expect(mockApi.getBuildOutput).toHaveBeenCalledTimes(1);

		answers[0]('one');
		await vi.advanceTimersByTimeAsync(OUTPUT_PAUSE_MS);
		expect(onOutput.mock.calls).toEqual([['one']]);
		expect(mockApi.getBuildOutput).toHaveBeenCalledTimes(2);
		stop();
	});

	it('goes on after a failed request', async () => {
		mockApi.getBuildOutput.mockRejectedValueOnce(new Error('offline'));
		const stop = followBuildOutput('b', 0, onOutput);
		await vi.advanceTimersByTimeAsync(OUTPUT_PAUSE_MS);
		answers[0]('back');
		await vi.advanceTimersByTimeAsync(0);
		expect(onOutput.mock.calls).toEqual([['back']]);
		stop();
	});

	it('passes nothing on once stopped, and asks no more', async () => {
		const stop = followBuildOutput('b', 0, onOutput);
		await vi.advanceTimersByTimeAsync(0);
		const signal = mockApi.getBuildOutput.mock.calls[0][1] as AbortSignal;
		stop();
		expect(signal.aborted).toBe(true);
		answers[0]('late');
		await vi.advanceTimersByTimeAsync(OUTPUT_PAUSE_MS * 5);
		expect(onOutput).not.toHaveBeenCalled();
		expect(mockApi.getBuildOutput).toHaveBeenCalledTimes(1);
	});
});
