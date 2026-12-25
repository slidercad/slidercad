import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const copyText = vi.hoisted(() => vi.fn(() => Promise.resolve()));
vi.mock('./clipboard', () => ({ copyText }));

import { Copier } from './copier.svelte';

describe('Copier', () => {
	beforeEach(() => void vi.useFakeTimers());
	afterEach(() => void vi.useRealTimers());

	it('says so for a moment after the last copy', async () => {
		const copier = new Copier();
		await copier.copy('a');
		expect(copyText).toHaveBeenCalledWith('a');
		expect(copier.copied).toBe(true);

		vi.advanceTimersByTime(1000);
		await copier.copy('b');
		vi.advanceTimersByTime(1000);
		expect(copier.copied).toBe(true);
		vi.advanceTimersByTime(500);
		expect(copier.copied).toBe(false);
	});

	it('says nothing once reset', async () => {
		const copier = new Copier();
		await copier.copy('a');
		copier.reset();
		expect(copier.copied).toBe(false);
	});
});
