import { describe, expect, it } from 'vitest';
import { openingPresetKey } from './presetSelection';
import type { Preset } from './types';

const preset = (key: string): Preset => ({ key, label: key, description: '', source: 'project', params: {} });

describe('openingPresetKey', () => {
	const presets = [preset('disc_6x2'), preset('disc_8x3')];

	it('opens a model on its preferred preset, else on Base', () => {
		expect(openingPresetKey(presets, 'disc_8x3', true)).toBe('disc_8x3');
		expect(openingPresetKey(presets, '', true)).toBe('base');
		expect(openingPresetKey(presets, 'gone', true)).toBe('base');
	});

	it('opens a spec on its preferred preset, else on the first one', () => {
		expect(openingPresetKey(presets, 'disc_8x3', false)).toBe('disc_8x3');
		expect(openingPresetKey(presets, '', false)).toBe('disc_6x2');
		expect(openingPresetKey(presets, 'gone', false)).toBe('disc_6x2');
	});
});

describe('openingPresetKey with a flagged preset', () => {
	const broken: Preset = { ...preset('mine'), error: 'names a spec preset that is gone' };

	it('skips a preferred preset the server flagged', () => {
		expect(openingPresetKey([preset('a'), broken], 'mine', true)).toBe('base');
		expect(openingPresetKey([broken, preset('a')], 'mine', false)).toBe('a');
	});
});
