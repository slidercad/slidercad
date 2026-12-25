import { flushSync } from 'svelte';
import { describe, expect, it, vi } from 'vitest';
import { onOpen } from './onOpen.svelte';

describe('onOpen', () => {
	it('runs once for each time the dialog opens, whatever else changes', () => {
		let target = $state<string | null>(null);
		let saved = $state('a');
		const opened = vi.fn(() => void saved);
		const stop = $effect.root(() => onOpen(() => target !== null, opened));
		flushSync();
		expect(opened).not.toHaveBeenCalled();

		target = 'one';
		flushSync();
		expect(opened).toHaveBeenCalledTimes(1);

		target = 'two';
		saved = 'b';
		flushSync();
		expect(opened).toHaveBeenCalledTimes(1);

		target = null;
		flushSync();
		target = 'three';
		flushSync();
		expect(opened).toHaveBeenCalledTimes(2);
		stop();
	});
});
