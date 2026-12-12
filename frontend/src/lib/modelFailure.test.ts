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

	it('titles a failed side action for what it is, not as a build failure', () => {
		const failure = modelFailure({
			...healthy,
			status: { kind: 'error', error: 'disk full', traceback: 'tb', action: 'Export failed' },
		});
		expect(failure).toEqual({ stage: 'action', title: 'Export failed', message: 'disk full', traceback: 'tb' });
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

	it("ignores other import errors and the SDK's own rename message", () => {
		expect(missingSdkName(failure("cannot import name 'Box' from 'build123d'"))).toBeNull();
		expect(missingSdkName(failure("cannot import name 'x' from 'slidercad_extras'"))).toBeNull();
		expect(missingSdkName(failure("slidercad 0.5.0 renamed 'default_preset' to 'base_preset'."))).toBeNull();
	});
});
