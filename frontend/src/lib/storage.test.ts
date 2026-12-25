import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { readStored, writeStored } from './storage';

describe('storage', () => {
	beforeEach(() => localStorage.clear());
	afterEach(() => vi.unstubAllGlobals());

	it('reads back what was written, and nothing once it is removed', () => {
		expect(readStored('key')).toBeNull();
		writeStored('key', 'value');
		expect(readStored('key')).toBe('value');
		writeStored('key', null);
		expect(readStored('key')).toBeNull();
	});

	it('goes on without storage that is blocked', () => {
		const blocked = () => {
			throw new Error('blocked');
		};
		vi.stubGlobal('localStorage', { getItem: blocked, setItem: blocked, removeItem: blocked });
		expect(readStored('key')).toBeNull();
		expect(() => writeStored('key', 'value')).not.toThrow();
		expect(() => writeStored('key', null)).not.toThrow();
	});
});
