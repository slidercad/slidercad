import { describe, expect, it } from 'vitest';
import { missingSdkName, modelFailure, noParametersHint, type ModelFailureInput } from './modelFailure';

const healthy: ModelFailureInput = {
	activeModel: { parse_error: undefined },
	modelLoadError: '',
	modelLoadTraceback: '',
	status: { kind: 'idle' },
};

describe('modelFailure', () => {
	it('is null for a healthy model', () => {
		expect(modelFailure(healthy)).toBeNull();
	});

	it('reports a load failure even with no active model', () => {
		const failure = modelFailure({
			...healthy,
			activeModel: null,
			modelLoadError: 'ImportError: no module named x',
			modelLoadTraceback: 'tb',
		});
		expect(failure).toEqual({
			stage: 'load',
			title: 'Model failed to load',
			message: 'ImportError: no module named x',
			traceback: 'tb',
		});
	});

	it('reports a parse failure, preferring the loader message', () => {
		const failure = modelFailure({
			...healthy,
			activeModel: { parse_error: 'bad syntax' },
			modelLoadError: 'SyntaxError at line 3',
			modelLoadTraceback: 'tb',
		});
		expect(failure?.stage).toBe('parse');
		expect(failure?.title).toBe('Model failed to parse');
		expect(failure?.message).toBe('SyntaxError at line 3');
	});

	it('falls back to the parse error when the loader gave no message', () => {
		const failure = modelFailure({ ...healthy, activeModel: { parse_error: 'bad syntax' } });
		expect(failure?.message).toBe('bad syntax');
	});

	it('reports a status error as a build failure', () => {
		const failure = modelFailure({ ...healthy, status: { kind: 'error', error: 'Boom', traceback: 'tb' } });
		expect(failure).toEqual({ stage: 'build', title: 'Model failed to build', message: 'Boom', traceback: 'tb' });
	});

	it('carries the worker summary for build, action and load failures', () => {
		const build = modelFailure({
			...healthy,
			status: { kind: 'error', error: 'Boom', summary: 'A fillet failed.' },
		});
		expect(build?.summary).toBe('A fillet failed.');
		expect(build?.message).toBe('Boom');
		const action = modelFailure({
			...healthy,
			status: { kind: 'error', error: 'Boom', summary: 'A fillet failed.', action: 'Export failed' },
		});
		expect(action?.summary).toBe('A fillet failed.');
		const load = modelFailure({ ...healthy, modelLoadError: 'Boom', modelLoadSummary: 'A CAD operation failed.' });
		expect(load?.summary).toBe('A CAD operation failed.');
	});

	it('has no summary when the worker recognised nothing', () => {
		expect(modelFailure({ ...healthy, status: { kind: 'error', error: 'Boom' } })?.summary).toBeUndefined();
	});

	it('titles a failed side action for what it is, not as a build failure', () => {
		const failure = modelFailure({
			...healthy,
			status: { kind: 'error', error: 'disk full', traceback: 'tb', output: 'on B', action: 'Export failed' },
		});
		expect(failure).toEqual({
			stage: 'action',
			title: 'Export failed',
			message: 'disk full',
			traceback: 'tb',
			output: 'on B',
		});
	});

	it('tells a failed export layout from a failed build', () => {
		const status = { kind: 'error' as const, error: 'no such side', traceback: 'tb', stage: 'layout' };
		expect(modelFailure({ ...healthy, status })).toEqual({
			stage: 'layout',
			title: 'Export layout failed',
			message: 'no such side',
			traceback: 'tb',
		});
		// An export that failed in a layout says nothing about what is on screen.
		expect(modelFailure({ ...healthy, status: { ...status, action: 'Export failed' } })?.stage).toBe('action');
	});

	it('words the parameters hint by stage', () => {
		const failure = modelFailure({ ...healthy, activeModel: null, modelLoadError: 'x' });
		expect(noParametersHint(failure!)).toBe(
			'No parameters: the model failed to load. See the error in the viewport.',
		);
	});
});

describe('missingSdkName', () => {
	const failure = (message: string, traceback = '') => ({ stage: 'load' as const, title: 't', message, traceback });

	it('finds a slidercad name the SDK lacks, in the message or the traceback', () => {
		const python = "cannot import name 'load_preset' from 'slidercad' (/tmp/worker/sdk/slidercad/__init__.py)";
		expect(missingSdkName(failure(python))).toBe('load_preset');
		expect(missingSdkName(failure('Model failed', `Traceback...\nImportError: ${python}`))).toBe('load_preset');
	});

	it('ignores other import errors', () => {
		expect(missingSdkName(failure("cannot import name 'Box' from 'build123d'"))).toBeNull();
		expect(missingSdkName(failure("cannot import name 'x' from 'slidercad_extras'"))).toBeNull();
	});
});
