import { describe, expect, it } from 'vitest';
import { pythonStem, pythonStemError, snakeCaseStem } from './pythonFileName';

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

	it('derives a snake_case stem from a display name', () => {
		expect(snakeCaseStem('Sterilite Gasket Box Latch 2')).toBe('sterilite_gasket_box_latch_2');
		expect(snakeCaseStem('T-Slot Panel Mount')).toBe('t_slot_panel_mount');
		expect(snakeCaseStem('RC LiPo Battery Caddy')).toBe('rc_lipo_battery_caddy');
		expect(snakeCaseStem('2x4 Bracket')).toBe('_2x4_bracket');
		expect(snakeCaseStem('   ---  ')).toBe('');
	});
});
