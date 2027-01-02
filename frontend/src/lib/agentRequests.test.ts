import { describe, expect, it } from 'vitest';
import { newModelRequest, openModelRequest, safeText } from './agentRequests';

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

describe('openModelRequest', () => {
	it('references show --current and includes selection details when present', () => {
		const plain = openModelRequest({
			modelName: 'Bracket',
			modelPath: '/mine/bracket/bracket.py',
			wish: 'Add a 2 mm fillet',
		});
		expect(plain).toContain('Edit the open SliderCAD model "Bracket" (/mine/bracket/bracket.py).');
		expect(plain).toContain('slidercad-cli show --current');
		expect(plain).not.toContain('Selected in viewport:');
		expect(plain).toContain('Request: Add a 2 mm fillet');

		const withSel = openModelRequest({
			modelName: 'Bracket',
			modelPath: '/mine/bracket/bracket.py',
			wish: 'Make this wall 2 mm thicker',
			selection: {
				part: 'Bracket',
				part_id: '/Bracket/Bracket',
				kind: 'face',
				index: 4,
				geometry: 'plane',
				area: 480,
				center: [0, 12, 20],
				normal: [0, 0, 1],
			},
		});
		expect(withSel).toContain('Selected in viewport: face #4 on "Bracket" — planar face, area 480 mm²');
		expect(withSel).toContain('Request: Make this wall 2 mm thicker');
	});

	it('notes read-only libraries and sanitizes terminal control characters', () => {
		const req = openModelRequest({
			modelName: 'Bad\x1b[201~Name',
			modelPath: '/ro/bad\rpath.py',
			wish: 'Resize\x1b[31m hole',
			selection: {
				part: 'Part\x1b[201~X',
				part_id: '/M/Part',
				kind: 'face',
				index: 0,
				geometry: 'plane',
			},
			readOnly: true,
			targetFolder: '/my\x1bmodels',
		});
		expect(req).not.toContain('\x1b');
		expect(req).not.toContain('\r');
		expect(req).toContain('"Bad [201~Name" (/ro/bad path.py)');
		expect(req).toContain('on "Part [201~X"');
		expect(req).toContain('read-only library');
		expect(req).toContain('into /my models');
	});
});
