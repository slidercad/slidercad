import { describe, expect, it } from 'vitest';
import { PaneSearch } from './paneSearch.svelte';

const escape = () => new KeyboardEvent('keydown', { key: 'Escape', cancelable: true });

describe('PaneSearch', () => {
	it('is out of the way until it is opened', () => {
		const search = new PaneSearch();
		expect(search.isOpen).toBe(false);
		search.toggle();
		expect(search.isOpen).toBe(true);
		search.toggle();
		expect(search.isOpen).toBe(false);
	});

	it('is open for as long as it leaves something out', () => {
		const search = new PaneSearch();
		search.query = 'lid';
		expect(search.isOpen).toBe(true);
		search.close();
		expect([search.isOpen, search.query]).toEqual([false, '']);
	});

	it('clears its text on Escape, and then closes', () => {
		const search = new PaneSearch();
		search.query = 'lid';
		search.handleKey(escape());
		expect([search.isOpen, search.query]).toEqual([true, '']);
		const second = escape();
		search.handleKey(second);
		expect([search.isOpen, second.defaultPrevented]).toEqual([false, true]);
	});

	it('focuses its field, with what is in it selected', async () => {
		const search = new PaneSearch();
		search.input = document.body.appendChild(document.createElement('input'));
		search.input.value = 'lid';
		await search.open();
		expect(document.activeElement).toBe(search.input);
		expect(search.input.selectionEnd).toBe(3);
		search.input.remove();
	});
});
