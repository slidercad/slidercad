import { describe, expect, it } from 'vitest';
import { pythonStem, pythonStemError } from './pythonFileName';

describe('a Python file name', () => {
	it('is taken with or without .py', () => {
		expect(pythonStem(' clip.py ')).toBe('clip');
		expect(pythonStem('clip')).toBe('clip');
	});

	it('must be one Python can import', () => {
		expect(pythonStemError('cable_clip2')).toBe('');
		for (const stem of ['', '2clip', 'cable-clip', 'parts/clip', '__init__', 'params']) {
			expect(pythonStemError(stem), stem).not.toBe('');
		}
	});
});
