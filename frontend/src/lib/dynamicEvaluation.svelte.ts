import * as api from './api';
import { buildSpecPresets, hasDynamicFields, type DynamicState } from './dynamic';
import { deepClone } from './params';
import type { ComponentPresetBundle, ParamField, ParamsRecord } from './types';

/** The open model, with its values as they stand. */
interface EvaluatedModel {
	modelId: string;
	params: ParamsRecord;
	fields: ParamField[];
	components: Record<string, ComponentPresetBundle>;
}

/**
 * Has the worker evaluate the functions a model has for its limits, visibility and presets. Every change of
 * values or bundles asks for it, once per synchronous burst; one request is in flight at a time, and a
 * change meanwhile sends one more when it returns.
 */
export class DynamicEvaluation {
	/** What the functions said, by field path. Empty for a model that has none. */
	state = $state<DynamicState>({});

	private abort: AbortController | null = null;
	private queued = false;
	private inFlight = false;
	private rerun = false;

	/** @param openModel The model to evaluate, or null while there is none that has loaded. */
	constructor(private readonly openModel: () => EvaluatedModel | null) {}

	request(): void {
		if (this.inFlight) {
			this.rerun = true;
			return;
		}
		if (this.queued) return;
		this.queued = true;
		queueMicrotask(() => {
			this.queued = false;
			void this.run();
		});
	}

	/** Forgets the model's answers, and any request still on its way. */
	reset(): void {
		this.abort?.abort();
		this.abort = null;
		this.state = {};
	}

	private async run(): Promise<void> {
		this.inFlight = true;
		try {
			do {
				this.rerun = false;
				const model = this.openModel();
				if (model && hasDynamicFields(model.fields)) await this.evaluate(model);
				else this.reset();
			} while (this.rerun);
		} finally {
			this.inFlight = false;
		}
	}

	private async evaluate({ modelId, params, fields, components }: EvaluatedModel): Promise<void> {
		const abort = new AbortController();
		this.abort = abort;
		try {
			const specPresets = buildSpecPresets(fields, components);
			const resp = await api.evaluateDynamic(modelId, deepClone(params), specPresets, abort.signal);
			if (abort.signal.aborted) return;
			// `error` with ok: the values could not even build the params object; a build will say why.
			if (!resp.ok || resp.error) throw new Error(resp.error || 'The model could not be evaluated');
			this.state = resp.fields ?? {};
		} catch (err) {
			if (abort.signal.aborted) return;
			console.warn("Could not evaluate the model's dynamic limits", err);
			this.state = {};
		}
	}
}
