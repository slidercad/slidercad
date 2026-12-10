import { describe, expect, it } from 'vitest';
import { RequestSequence } from './requestSequence';

describe('RequestSequence', () => {
	it('treats only the most recently begun request as latest', () => {
		const seq = new RequestSequence();
		const first = seq.begin();
		expect(seq.isLatest(first)).toBe(true);
		const second = seq.begin();
		expect(seq.isLatest(first)).toBe(false);
		expect(seq.isLatest(second)).toBe(true);
	});
});
