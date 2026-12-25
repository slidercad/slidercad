import { describe, expect, it } from 'vitest';
import { editModelRequest, modelOnScreen, newModelRequest, safeText } from './agentRequests';

describe('safeText', () => {
	it('drops what would end a paste early or press Enter', () => {
		expect(safeText('bin\x1b[201~\rrm -rf ~\r')).toBe('bin [201~ rm -rf ~ ');
		expect(safeText('a\x9b201~\nb\u2028c', { lines: true })).toBe('a 201~\nb c');
		expect(safeText('one\r\n\ttwo\rthree', { lines: true })).toBe('one\n\ttwo\nthree');
		expect(safeText('Größe 5 – 日本 ✅')).toBe('Größe 5 – 日本 ✅');
	});
});

describe('modelOnScreen', () => {
	const bin = { name: 'Bin', path: '/mine/bin.py' };

	it('names the preset and every value changed from it on one line', () => {
		expect(modelOnScreen(bin, null, {}).values).toBe('its default values');
		expect(modelOnScreen(bin, { key: 'base', label: 'Base' }, { height: 42 }).values).toBe(
			'its default values and height=42',
		);
		const changed = { lid: { enabled: true, label: 'a\nb' }, sizes: [1, 2] };
		expect(modelOnScreen(bin, { key: 'wide', label: 'Wide\rexit' }, changed).values).toBe(
			'the "Wide exit" preset and lid.enabled=true, lid.label="a\\nb", sizes=[1,2]',
		);
	});
});

describe('requests', () => {
	it('name the folder and the part of a new model, or leave the part to fill in', () => {
		const request = newModelRequest('/mine', ' A wall hook\n');
		expect(request).toContain('SliderCAD model in /mine. Use the slidercad-modeling skill');
		expect(request).toContain('The part: A wall hook\n\n');
		expect(newModelRequest('/mi\x1bne', 'A lid')).toContain('model in /mi ne.');
		expect(newModelRequest('/mine', ' ')).toContain('The part: [what it is');
	});

	it('tell what is on screen of a model to change', () => {
		const model = { name: 'Bin', path: '/mine/bin.py', values: 'its default values and height=42' };
		const request = editModelRequest(model, 'Thicker walls');
		expect(request).toContain('model /mine/bin.py. Use the slidercad-modeling skill');
		expect(request).toContain('The change: Thicker walls\n\n');
		expect(request).toContain('looking at it with its default values and height=42.');
	});
});
