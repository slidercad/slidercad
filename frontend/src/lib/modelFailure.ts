import type { ModelInfo, StatusState } from './types';

/** The stage at which the active model stopped working, or `action` for a failed side action such as an export. */
type ModelFailureStage = 'load' | 'parse' | 'build' | 'layout' | 'action';

export interface ModelFailure {
	stage: ModelFailureStage;
	/** Heading shared by the viewport message and the status-bar error panel. */
	title: string;
	/** Plain-words explanation of a recognised geometry failure; shown above the raw message. */
	summary?: string;
	message: string;
	traceback: string;
	/** What the model printed before it failed. */
	output?: string;
	/** Which values a failed build was of. */
	buildKey?: string;
}

export interface ModelFailureInput {
	activeModel: Pick<ModelInfo, 'parse_error'> | null;
	modelLoadError: string;
	modelLoadTraceback: string;
	modelLoadSummary?: string;
	modelLoadOutput?: string;
	status: StatusState;
}

export const FAILURE_TITLES: Record<Exclude<ModelFailureStage, 'action'>, string> = {
	load: 'Model failed to load',
	parse: 'Model failed to parse',
	build: 'Model failed to build',
	layout: 'Export layout failed',
};

/**
 * Which stage of the active model failed, with its message and traceback, or
 * null when nothing has. Load and parse failures come from loading the model's
 * schema; a status error is a build failure unless it names the side action
 * that failed, or was in the export layout on screen.
 * Every component that shows a whole-model failure reads this one answer.
 */
export function modelFailure({
	activeModel,
	modelLoadError,
	modelLoadTraceback,
	modelLoadSummary,
	modelLoadOutput,
	status,
}: ModelFailureInput): ModelFailure | null {
	if (activeModel?.parse_error) {
		return {
			stage: 'parse',
			title: FAILURE_TITLES.parse,
			summary: modelLoadSummary,
			message: modelLoadError || activeModel.parse_error,
			traceback: modelLoadTraceback,
			...(modelLoadOutput ? { output: modelLoadOutput } : {}),
		};
	}
	if (modelLoadError) {
		return {
			stage: 'load',
			title: FAILURE_TITLES.load,
			summary: modelLoadSummary,
			message: modelLoadError,
			traceback: modelLoadTraceback,
			...(modelLoadOutput ? { output: modelLoadOutput } : {}),
		};
	}
	if (status.kind === 'error' && status.action) {
		return {
			stage: 'action',
			title: status.action,
			summary: status.summary,
			message: status.error,
			traceback: status.traceback ?? '',
			output: status.output,
		};
	}
	if (status.kind === 'error') {
		const stage = status.stage === 'layout' ? 'layout' : 'build';
		return {
			stage,
			title: FAILURE_TITLES[stage],
			summary: status.summary,
			message: status.error,
			traceback: status.traceback ?? '',
			output: status.output,
			buildKey: status.buildKey,
		};
	}
	return null;
}

/** Quiet one-liner for the Parameters pane, which no longer repeats the error. */
export function noParametersHint(failure: ModelFailure): string {
	return `No parameters: the model failed to ${failure.stage}. See the error in the viewport.`;
}

const MISSING_SDK_NAME = /cannot import name '([^']+)' from 'slidercad'/;

/**
 * The `slidercad` name a model imports that this SliderCAD's SDK lacks, or null. This happens
 * either when a library targets a newer SliderCAD or when an older library imports a name that
 * was removed or renamed.
 */
export function missingSdkName(failure: ModelFailure): string | null {
	return (MISSING_SDK_NAME.exec(failure.message) ?? MISSING_SDK_NAME.exec(failure.traceback))?.[1] ?? null;
}
