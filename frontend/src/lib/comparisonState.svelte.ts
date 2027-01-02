import * as api from './api';
import { ApiRequestError } from './api';
import { isSameShape, shapesToShow, valuesAtCommit, type ComparisonMode } from './comparison';
import { MeshStore } from './meshStore';
import { RequestSequence } from './requestSequence';
import { groupGitChanges } from './sourceControl';
// The two import each other, which works because neither uses the other while it loads.
import { failureOf, studio, type Failure } from './studioState.svelte';
import type { GitCommitName, GitLibraryStatus, ModelDetailResponse, ParamsRecord, RenderedShapes } from './types';

/** The model that is compared, and what is known of it in the last commit once that is ready. */
interface Comparison {
	modelId: string;
	commit?: GitCommitName;
	detail?: ModelDetailResponse;
}

/**
 * The open model beside the shape it had in the last commit, one at a time. The server builds that with a
 * worker of its own, so nothing here holds up or changes what the open model is built or exported as.
 */
export class ComparisonState {
	private compared = $state.raw<Comparison | null>(null);
	modelId = $derived(this.compared?.modelId ?? null);
	commit = $derived(this.compared?.commit ?? null);

	/** What the 3D view shows. */
	mode = $state<ComparisonMode>('both');
	/** The last commit's version as it was last built, with its meshes. */
	private before = $state.raw<RenderedShapes | null>(null);
	hasShape = $derived(this.before !== null);
	/** Why there is no last commit's version, or none with the values on screen. */
	failure = $state.raw<Failure | null>(null);
	private building = $state(false);
	/** The last commit's model is read again, as the one it was worked out with is out of date. */
	private reading = $state(false);
	busy = $derived(
		this.building || this.reading || (this.compared !== null && !this.compared.detail && !this.failure),
	);
	/** Whether the parts drawn last are as they were in the last commit. */
	sameShape = $state(false);

	private reads = new RequestSequence();
	/** The presets have changed since the last commit's model was asked for, which has the user's own too. */
	private outdated = false;
	private builds = new RequestSequence();
	private buildAbort: AbortController | null = null;
	/** The values and layout that `before` was last asked for with. */
	private wanted = '';
	private wantedLayout = '';
	/** A start that is under way, which settles without an error once it has its answer. */
	private starting: Promise<unknown> | null = null;
	/** Settles when the server is done with the comparison before this one. */
	private ending: Promise<unknown> = Promise.resolve();

	/** Compares a model with the last commit, opening it first if need be. */
	async start(modelId: string): Promise<void> {
		this.close();
		if (studio.activeModelId !== modelId) void studio.selectModel(modelId);
		const target: Comparison = { modelId };
		this.compared = target;
		this.mode = 'both';
		try {
			// The server would take the end of the last one for the end of this.
			await this.ending;
			if (this.compared !== target) return;
			this.outdated = false;
			const answer = api.startComparison(modelId);
			this.starting = answer.catch(() => undefined);
			const { commit, detail } = await answer;
			if (this.compared !== target) return;
			this.starting = null;
			this.compared = { modelId, commit, detail };
			this.valuesChanged();
		} catch (err) {
			if (this.compared !== target) return;
			this.starting = null;
			this.fail(err);
		}
	}

	/** Ends the comparison, and shows only the open model again. */
	close(): void {
		if (!this.compared) return;
		this.end();
		studio.redraw();
	}

	/** The open model makes way for another or none. What is on screen goes with it. */
	modelCloses(): void {
		if (this.compared) this.end();
	}

	private end(): void {
		const { starting, modelId } = this;
		this.forgetBuild();
		this.reads.begin();
		this.reading = false;
		this.compared = null;
		this.failure = null;
		this.starting = null;
		if (!modelId) return;
		const stop = () => api.stopComparison(modelId).catch(() => undefined);
		// A start that is still on its way may get to the server after the first of these.
		this.ending = starting ? Promise.all([stop(), starting]).then(stop) : stop();
	}

	/** Takes the last commit's version away, and whatever was still to come of it. */
	private forgetBuild(): void {
		this.builds.begin();
		this.buildAbort?.abort();
		this.building = false;
		this.before = null;
		this.sameShape = false;
		this.wanted = '';
	}

	toggle(modelId: string): void {
		if (this.modelId === modelId) this.close();
		else void this.start(modelId);
	}

	setMode(mode: ComparisonMode): void {
		this.mode = mode;
		studio.redraw();
	}

	/** Ends the comparison once the last commit is another one, or has the model as it is now. */
	gitChanged(statuses: Record<string, GitLibraryStatus>): void {
		const { modelId, commit } = this.compared ?? {};
		const model = studio.models.find(({ id }) => id === modelId);
		const status = model && statuses[model.library_id];
		if (!commit || !status || status.error) return;
		const groups = groupGitChanges(status.changes, studio.models, status.library_id);
		if (status.head !== commit.sha || !groups.some((group) => group.modelId === modelId)) this.close();
	}

	/** The open model's presets changed, maybe the user's own, which the last commit's version is built with too. */
	presetsChanged(): void {
		this.outdated = true;
		this.valuesChanged();
	}

	/** Reads the last commit's model again, and goes on with the values it has then. */
	private async read(target: Comparison): Promise<void> {
		const ticket = this.reads.begin();
		this.outdated = false;
		this.reading = true;
		try {
			const { detail } = await api.readComparison(target.modelId);
			if (!this.reads.isLatest(ticket)) return;
			this.reading = false;
			this.compared = { ...target, detail };
			this.valuesChanged();
		} catch (err) {
			if (!this.reads.isLatest(ticket)) return;
			this.reading = false;
			this.outdated = true;
			this.fail(err);
		}
	}

	/** A forced render also checks for edits to libraries outside the commit, even with the same values. */
	valuesChanged(force = false): void {
		if (force) this.wanted = '';
		const { compared } = this;
		if (!compared?.detail || compared.modelId !== studio.activeModelId || !studio.activeModelReady) return;
		if (this.outdated) void this.read(compared);
		if (this.reading) return;
		const { modelId, detail } = compared;
		const layout = studio.activeLayout;
		const params = valuesAtCommit(detail, {
			presetKey: studio.selectedPresetKey,
			values: studio.currentValues,
			preset: studio.currentPresetValues,
		});
		const wanted = JSON.stringify([layout, params]);
		if (wanted === this.wanted) return;

		// The parts as another layout has them say nothing about this one.
		if (layout !== this.wantedLayout) this.clearShape();
		this.wanted = wanted;
		this.wantedLayout = layout;
		this.failure = null;
		if (layout && !detail.layouts.some(({ key }) => key === layout)) {
			const label = studio.layouts.find(({ key }) => key === layout)?.label ?? layout;
			this.failure = { error: `The last commit does not have the export layout "${label}".` };
			return;
		}
		void this.build(modelId, params, layout);
	}

	private async build(modelId: string, params: ParamsRecord, layout: string): Promise<void> {
		const ticket = this.builds.begin();
		this.buildAbort?.abort();
		const abort = new AbortController();
		this.buildAbort = abort;
		this.building = true;
		try {
			const request = { params, ...(layout ? { layout } : {}) };
			const build = await api.renderComparison(modelId, request, abort.signal);
			if (!this.builds.isLatest(ticket) || build.superseded) return;
			if (!build.shapes) throw new Error(build.error || "The last commit's version has no shape");
			this.before = new MeshStore().complete(build.shapes);
			studio.redraw();
		} catch (err) {
			if (this.builds.isLatest(ticket)) this.fail(err);
		} finally {
			if (this.builds.isLatest(ticket)) this.building = false;
		}
	}

	private fail(err: unknown): void {
		// The server ended it, as when the libraries changed.
		if (err instanceof ApiRequestError && err.code === 'comparison_ended') this.close();
		else {
			this.failure = failureOf(err);
			this.clearShape();
		}
	}

	/** Shows only the open model until there is a build of the last commit's version that goes with it. */
	private clearShape(): void {
		const wasShown = this.hasShape;
		this.forgetBuild();
		if (wasShown) studio.redraw();
	}

	/** What the 3D view shows for a build of a model: with this, the last commit's parts beside or in place of its own. */
	show(
		modelId: string,
		shapes: RenderedShapes,
		referenceIds: string[],
	): { shapes: RenderedShapes; referenceIds: string[] } {
		if (modelId !== this.modelId) return { shapes, referenceIds };
		this.sameShape = this.before !== null && isSameShape(shapes, referenceIds, this.before);
		return shapesToShow(shapes, referenceIds, this.before, this.mode);
	}
}

export const comparison = new ComparisonState();
