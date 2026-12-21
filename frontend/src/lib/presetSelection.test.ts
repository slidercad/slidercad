import { describe, expect, it } from 'vitest';
import {
	BASE_DEFAULT_DESCRIPTION,
	hasCustomBaseMeta,
	edgeEnabledIndex,
	isCustomBaseLabel,
	nextEnabledIndex,
	openingPresetKey,
	presetDisplayDescription,
	userLayerChangeCount,
} from './presetSelection';
import type { Preset } from './types';

const preset = (key: string): Preset => ({ key, label: key, description: '', source: 'library', params: {} });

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

describe('Base preset display helpers', () => {
	it('detects custom Base labels case-insensitively', () => {
		expect(isCustomBaseLabel('')).toBe(false);
		expect(isCustomBaseLabel('Base')).toBe(false);
		expect(isCustomBaseLabel(' base ')).toBe(false);
		expect(isCustomBaseLabel('Standard')).toBe(true);
	});

	it('provides the fallback description only for uncustomized Base', () => {
		expect(presetDisplayDescription({ key: 'base', label: 'Base', description: '' })).toBe(
			BASE_DEFAULT_DESCRIPTION,
		);
		expect(presetDisplayDescription({ key: 'base', label: 'Standard', description: '' })).toBe('');
		expect(presetDisplayDescription({ key: 'base', label: 'Base', description: 'Custom note' })).toBe(
			'Custom note',
		);
		expect(presetDisplayDescription({ key: 'wide', label: 'Wide', description: '' })).toBe('');
	});

	it('detects whether Base carries custom metadata', () => {
		expect(hasCustomBaseMeta({ label: 'Base', description: '' })).toBe(false);
		expect(hasCustomBaseMeta({ label: 'Standard', description: '' })).toBe(true);
		expect(hasCustomBaseMeta({ label: 'Base', description: 'Custom' })).toBe(true);
		expect(hasCustomBaseMeta({ label: 'Base', description: '', tags: ['RC'] })).toBe(true);
	});
});

describe('userLayerChangeCount', () => {
	it('counts each changed field, nested ones included, and each component preset pick', () => {
		expect(userLayerChangeCount(undefined)).toBe(0);
		expect(userLayerChangeCount({ params: { width: 2, lid: { depth: 3, label: 'A' } } })).toBe(3);
		expect(userLayerChangeCount({ component_presets: { tab: 'heavy' }, params: { holes: [1, 2] } })).toBe(2);
	});
});

describe('arrow navigation over disabled options', () => {
	const disabled = [false, true, true, false, true];

	it('steps over disabled options and wraps', () => {
		expect(nextEnabledIndex(disabled, 0, 1)).toBe(3);
		expect(nextEnabledIndex(disabled, 3, 1)).toBe(0);
		expect(nextEnabledIndex(disabled, 0, -1)).toBe(3);
		expect(nextEnabledIndex(disabled, 3, -1)).toBe(0);
	});

	it('stays put when nothing else is enabled', () => {
		expect(nextEnabledIndex([false, true], 0, 1)).toBe(0);
		expect(nextEnabledIndex([true, true], 1, 1)).toBe(1);
	});

	it('finds the first and last enabled options', () => {
		expect(edgeEnabledIndex(disabled, 'first', 0)).toBe(0);
		expect(edgeEnabledIndex(disabled, 'last', 4)).toBe(3);
		expect(edgeEnabledIndex([true, true], 'first', 0)).toBe(0);
	});
});
