import type { ModelInfo, StatusState } from './types';

/** The stage at which the active model stopped working, or `action` for a failed side action such as an export. */
export type ModelFailureStage = 'load' | 'parse' | 'build' | 'action';

export interface ModelFailure {
	stage: ModelFailureStage;
	/** Heading shared by the viewport message and the status-bar error panel. */
	title: string;
	message: string;
	traceback: string;
}

export interface ModelFailureInput {
	activeModel: Pick<ModelInfo, 'parse_error'> | null;
	modelLoadError: string;
	modelLoadTraceback: string;
	status: StatusState;
}

const TITLES: Record<Exclude<ModelFailureStage, 'action'>, string> = {
	load: 'Model failed to load',
	parse: 'Model failed to parse',
	build: 'Model failed to build',
};

/**
 * Which stage of the active model failed, with its message and traceback, or
 * null when nothing has. Load and parse failures come from loading the model's
 * schema; a status error is a build failure unless it names the side action
 * that failed.
 * Every component that shows a whole-model failure reads this one answer.
 */
export function modelFailure({
	activeModel,
	modelLoadError,
	modelLoadTraceback,
	status,
}: ModelFailureInput): ModelFailure | null {
	if (activeModel?.parse_error) {
		return {
			stage: 'parse',
			title: TITLES.parse,
			message: modelLoadError || activeModel.parse_error,
			traceback: modelLoadTraceback,
		};
	}
	if (modelLoadError) {
		return { stage: 'load', title: TITLES.load, message: modelLoadError, traceback: modelLoadTraceback };
	}
	if (status.kind === 'error' && status.action) {
		return { stage: 'action', title: status.action, message: status.error, traceback: status.traceback ?? '' };
	}
	if (status.kind === 'error') {
		return { stage: 'build', title: TITLES.build, message: status.error, traceback: status.traceback ?? '' };
	}
	return null;
}

/** Quiet one-liner for the Parameters pane, which no longer repeats the error. */
export function noParametersHint(failure: ModelFailure): string {
	return `No parameters: the model failed to ${failure.stage}. See the error in the viewport.`;
}
