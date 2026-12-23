import { describe, expect, it } from 'vitest';
import { modelPath, modelValues, safeText } from './agentInsert';

describe('safeText', () => {
	it('drops what would end a paste early or press Enter', () => {
		expect(safeText('bin\x1b[201~\rrm -rf ~\r')).toBe('bin [201~ rm -rf ~ ');
		expect(safeText('a\x9b201~\nb\u2028c', { lines: true })).toBe('a 201~\nb c');
		expect(safeText('one\r\n\ttwo\rthree', { lines: true })).toBe('one\n\ttwo\nthree');
		expect(safeText('Größe 5 – 日本 ✅')).toBe('Größe 5 – 日本 ✅');
	});
});

describe('modelPath', () => {
	const model = { path: '/home/me/models/bins/bin.py', rel_path: 'bins/bin.py', library_id: 'mine' };

	it('is short in the folder the agent works in, and whole elsewhere', () => {
		expect(modelPath(model, 'mine')).toBe('bins/bin.py');
		expect(modelPath(model, 'other')).toBe('/home/me/models/bins/bin.py');
		expect(modelPath({ ...model, rel_path: 'my bins/bin.py' }, 'mine')).toBe('"my bins/bin.py"');
	});
});

describe('modelValues', () => {
	it('names the preset and every value changed from it on one line', () => {
		expect(modelValues('bin.py', null, {})).toBe('bin.py with its default values');
		expect(modelValues('bin.py', { key: 'base', label: 'Base' }, { height: 42 })).toBe(
			'bin.py with its default values and height=42',
		);
		expect(
			modelValues(
				'bin.py',
				{ key: 'wide', label: 'Wide\rexit' },
				{ lid: { enabled: true, label: 'a\nb' }, sizes: [1, 2] },
			),
		).toBe('bin.py with the "Wide exit" preset and lid.enabled=true, lid.label="a\\nb", sizes=[1,2]');
	});
});
