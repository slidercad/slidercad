import { beforeEach, describe, expect, it } from 'vitest';
import {
	deflectionProblem,
	loadGlobalExportFormat,
	loadModelExportPrefs,
	qualityOptions,
	renameModelExportPrefs,
	saveModelExportPrefs,
	type ResolvedExportPrefs,
} from './exportPrefs';

const GLOBAL_KEY = 'slidercad-export-format';
const MODELS_KEY = 'slidercad-export-model-prefs';
const DEFAULTS: ResolvedExportPrefs = {
	format: '3mf',
	quality: 'standard',
	linearDeflection: 0.001,
	angularDeflection: 0.1,
};

describe('export preferences', () => {
	beforeEach(() => localStorage.clear());

	it('default to .3mf, or to the format picked before models had their own', () => {
		expect(loadGlobalExportFormat()).toBe('3mf');
		expect(loadModelExportPrefs('lib/box', 'fine')).toEqual({ ...DEFAULTS, quality: 'fine' });
		localStorage.setItem(GLOBAL_KEY, 'step');
		expect(loadModelExportPrefs('lib/box', 'standard').format).toBe('step');
		localStorage.setItem(GLOBAL_KEY, 'obj');
		expect(loadGlobalExportFormat()).toBe('3mf');
	});

	it('are kept for each model, one change at a time', () => {
		saveModelExportPrefs('lib/box', { format: 'stl' });
		saveModelExportPrefs('lib/box', { quality: 'custom', linearDeflection: 0.02 });
		expect(loadModelExportPrefs('lib/box', 'draft')).toEqual({
			...DEFAULTS,
			format: 'stl',
			quality: 'custom',
			linearDeflection: 0.02,
		});
		expect(loadModelExportPrefs('lib/lid', 'draft')).toEqual({ ...DEFAULTS, quality: 'draft' });
		expect(localStorage.getItem(GLOBAL_KEY)).toBeNull();
	});

	it('follow a renamed model, and leave others alone', () => {
		saveModelExportPrefs('lib/box', { format: 'stl' });
		renameModelExportPrefs('lib/box', 'lib/crate');
		renameModelExportPrefs('lib/unknown', 'lib/other');
		expect(JSON.parse(localStorage.getItem(MODELS_KEY)!)).toEqual({ 'lib/crate': { format: 'stl' } });
	});

	it('forget the models changed longest ago', () => {
		for (let i = 0; i < 200; i++) saveModelExportPrefs(`lib/m${i}`, { format: 'stl' });
		saveModelExportPrefs('lib/m0', { quality: 'fine' });
		saveModelExportPrefs('lib/new', { format: 'step' });
		const kept = Object.keys(JSON.parse(localStorage.getItem(MODELS_KEY)!));
		expect(kept).toHaveLength(200);
		expect(kept).not.toContain('lib/m1');
		expect(kept.slice(-2)).toEqual(['lib/m0', 'lib/new']);
	});

	it.each(['not json', '[]', 'null', '{"lib/box": 3}'])('survive %s in storage', (stored) => {
		localStorage.setItem(MODELS_KEY, stored);
		expect(loadModelExportPrefs('lib/box', 'standard')).toEqual(DEFAULTS);
		saveModelExportPrefs('lib/box', { format: 'stl' });
		expect(loadModelExportPrefs('lib/box', 'standard').format).toBe('stl');
	});

	it('ignore stored values that cannot be used', () => {
		const stored = { format: 'obj', quality: 'ultra', linearDeflection: 50, angularDeflection: '1' };
		localStorage.setItem(MODELS_KEY, JSON.stringify({ 'lib/box': stored }));
		expect(loadModelExportPrefs('lib/box', 'standard')).toEqual(DEFAULTS);
	});
});

describe('mesh quality', () => {
	const custom: ResolvedExportPrefs = { ...DEFAULTS, quality: 'custom' };

	it('sends deflections only for a custom mesh', () => {
		expect(qualityOptions({ ...DEFAULTS, quality: 'fine' })).toEqual({ quality: 'fine' });
		expect(qualityOptions(custom)).toEqual({
			quality: 'custom',
			linear_deflection: 0.001,
			angular_deflection: 0.1,
		});
		expect(qualityOptions({ ...custom, format: 'step' })).toEqual({ quality: 'standard' });
	});

	it('says which custom deflection is out of range', () => {
		expect(deflectionProblem(custom)).toBe('');
		expect(deflectionProblem({ ...custom, linearDeflection: 0 })).toContain('Linear');
		expect(deflectionProblem({ ...custom, angularDeflection: NaN })).toContain('Angular');
		expect(deflectionProblem({ ...custom, linearDeflection: 0, format: 'step' })).toBe('');
	});
});
