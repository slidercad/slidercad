import { describe, expect, it } from 'vitest';
import { newModelRequest, safeText } from './agentRequests';

describe('safeText', () => {
	it('drops what would end a paste early or press Enter', () => {
		expect(safeText('bin\x1b[201~\rrm -rf ~\r')).toBe('bin [201~ rm -rf ~ ');
		expect(safeText('a\x9b201~\nb\u2028c', { lines: true })).toBe('a 201~\nb c');
		expect(safeText('one\r\n\ttwo\rthree', { lines: true })).toBe('one\n\ttwo\nthree');
		expect(safeText('Größe 5 – 日本 ✅')).toBe('Größe 5 – 日本 ✅');
	});
});

describe('newModelRequest', () => {
	it('names the folder and the part, or leaves the part to fill in', () => {
		const request = newModelRequest('/mine', ' A wall hook\n');
		expect(request).toContain('SliderCAD model in /mine. Use the slidercad-modeling skill');
		expect(request).toContain('The part: A wall hook\n\n');
		expect(newModelRequest('/mi\x1bne', 'A lid')).toContain('model in /mi ne.');
		expect(newModelRequest('/mine', ' ')).toContain('The part: [what it is');
	});
});
