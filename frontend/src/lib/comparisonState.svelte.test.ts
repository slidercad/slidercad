import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ComparisonResponse, ModelDetailResponse, Preset, RenderedShapes, RenderResponse } from './types';

vi.mock('./api', async () => (await import('./testing/studio')).mockedApi());

import { ApiRequestError } from './api';
import type { CadViewportController } from './cadViewer';
import { comparison } from './comparisonState.svelte';
import { studio } from './studioState.svelte';
import { makeDetail, makeGitChange, makeGitStatus, makeModel, makeViewport, mockApi } from './testing/studio';

const HEAD = { sha: 'a'.repeat(40), short_sha: 'aaaaaaa', subject: 'First' };

/** A build of one part, whose mesh stands for its width. */
function built(version: string, width: unknown): RenderResponse {
	const loc = [
		[0, 0, 0],
		[0, 0, 0, 1],
	];
	const mesh = `${version}-${String(width)}`;
	return { ok: true, shapes: { id: '/box', parts: [{ id: '/box/lid', name: 'lid', mesh, shape: {}, loc }] } };
}

function deferred<T>() {
	let resolve!: (value: T) => void;
	let reject!: (reason: unknown) => void;
	const promise = new Promise<T>((yes, no) => ([resolve, reject] = [yes, no]));
	return { promise, resolve, reject };
}

const settle = () => new Promise((resolve) => setTimeout(resolve));

describe('ComparisonState', () => {
	let viewport: CadViewportController;
	/** The model now, which is 50 wide, and as the last commit has it, 40 wide. */
	let now: ModelDetailResponse;
	const committed = (parts: Partial<ModelDetailResponse> = {}): ComparisonResponse => ({
		ok: true,
		commit: HEAD,
		detail: { ...makeDetail(makeModel('lib/box'), 40), ...parts },
	});
	/** The meshes of the parts that the 3D view was last given. */
	const drawn = () =>
		((vi.mocked(viewport.renderShapes).mock.lastCall?.[1] as RenderedShapes).parts ?? []).map(({ mesh }) => mesh);
	const draws = () => vi.mocked(viewport.renderShapes).mock.calls.length;
	const oldWidths = () => mockApi.renderComparison.mock.calls.map(([, { params }]) => params.width);

	beforeEach(async () => {
		vi.clearAllMocks();
		viewport = makeViewport();
		studio.attachViewport(viewport);
		studio.models = [makeModel('lib/box'), makeModel('lib/cup')];
		now = makeDetail(studio.models[0], 50);
		mockApi.getModel.mockImplementation(async (id: string) =>
			id === 'lib/box' ? now : makeDetail(makeModel(id), 50),
		);
		mockApi.renderModel.mockImplementation(async (_: string, params: { width: number }) =>
			built('now', params.width),
		);
		mockApi.startComparison.mockImplementation(async () => committed());
		mockApi.readComparison.mockImplementation(async () => committed());
		mockApi.renderComparison.mockImplementation(async (_: string, { params }) => built('old', params.width));
		mockApi.stopComparison.mockImplementation(async () => ({ ok: true }));
		await studio.selectModel('lib/box');
	});

	afterEach(async () => {
		studio.clearActiveModel();
		studio.attachViewport(null);
		await settle();
	});

	const start = async () => {
		await comparison.start('lib/box');
		await settle();
	};

	it('shows the last commit with its own values beside the open model, and only that model once closed', async () => {
		await start();
		expect(comparison.commit).toEqual(HEAD);
		expect(oldWidths()).toEqual([40]);
		expect(drawn()).toEqual(['now-50', 'old-40']);
		expect([comparison.busy, comparison.sameShape]).toEqual([false, false]);
		comparison.close();
		expect(drawn()).toEqual(['now-50']);
		expect(comparison.modelId).toBeNull();
		await settle();
		expect(mockApi.stopComparison).toHaveBeenCalledExactlyOnceWith('lib/box');
	});

	it('opens the model first when another is open', async () => {
		await studio.selectModel('lib/cup');
		await start();
		expect(studio.activeModelId).toBe('lib/box');
		expect(drawn()).toEqual(['now-50', 'old-40']);
	});

	it('changes what is shown without building or moving the camera', async () => {
		await start();
		const builds = mockApi.renderModel.mock.calls.length;
		comparison.setMode('before');
		expect(drawn()).toEqual(['old-40']);
		expect(vi.mocked(viewport.renderShapes).mock.lastCall![2]).toBe('keep');
		comparison.setMode('now');
		expect(drawn()).toEqual(['now-50']);
		expect(mockApi.renderModel).toHaveBeenCalledTimes(builds);
		expect(mockApi.renderComparison).toHaveBeenCalledOnce();
	});

	it('moves both with a slider, and lets only the latest answer count', async () => {
		await start();
		const slow = deferred<RenderResponse>();
		mockApi.renderComparison.mockImplementationOnce(() => slow.promise);
		studio.updateParam('width', 60, 'immediate');
		studio.updateParam('width', 70, 'immediate');
		await settle();
		expect(oldWidths()).toEqual([40, 60, 70]);
		expect(drawn()).toEqual(['now-70', 'old-70']);
		slow.resolve(built('old', 60));
		await settle();
		expect(drawn()).toEqual(['now-70', 'old-70']);
		expect(comparison.busy).toBe(false);
	});

	it('does not hold up the open model', async () => {
		await start();
		mockApi.renderComparison.mockImplementationOnce(() => new Promise(() => {}));
		studio.updateParam('width', 60, 'immediate');
		await settle();
		expect(studio.rendering).toBe(false);
		expect(drawn()).toContain('now-60');
		expect(comparison.busy).toBe(true);
	});

	it('asks again with unchanged values after a shared library edit or Rebuild', async () => {
		await start();
		await studio.triggerRender(false);
		expect(oldWidths()).toEqual([40]);
		mockApi.renderComparison.mockResolvedValueOnce(built('edited', 40));
		await studio.handleFileChanged('/shared/sizes.py');
		await settle();
		expect(drawn()).toEqual(['now-50', 'edited-40']);
		await studio.rebuild();
		expect(oldWidths()).toEqual([40, 40, 40]);
	});

	it('is drawn again when the view was lost', async () => {
		await start();
		viewport = makeViewport();
		studio.attachViewport(viewport);
		await studio.triggerRender(false, true);
		expect(drawn()).toEqual(['now-50', 'old-40']);
	});

	it('removes a stale shape when a later build fails and shows the next successful build', async () => {
		await start();
		const pending = deferred<RenderResponse>();
		mockApi.renderComparison.mockImplementationOnce(() => pending.promise);
		studio.updateParam('width', 60, 'immediate');
		await settle();
		expect(drawn()).toEqual(['now-60', 'old-40']);
		pending.reject(new Error('Too thin'));
		await settle();
		expect(comparison.failure?.error).toBe('Too thin');
		expect(comparison.busy).toBe(false);
		expect(drawn()).toEqual(['now-60']);
		studio.updateParam('width', 70, 'immediate');
		await settle();
		expect(comparison.failure).toBeNull();
		expect(drawn()).toEqual(['now-70', 'old-70']);
	});

	it('says when both are the same', async () => {
		mockApi.renderComparison.mockImplementation(async () => built('now', 50));
		await start();
		expect(comparison.sameShape).toBe(true);
	});

	it('leaves the view and the status alone when the last commit does not build', async () => {
		const status = $state.snapshot(studio.status);
		const before = draws();
		mockApi.renderComparison.mockRejectedValue(
			new ApiRequestError('It does not build: boom', 422, 'compared_model_error', 'Traceback', 'Too thin'),
		);
		await start();
		expect(comparison.failure).toMatchObject({ error: 'It does not build: boom', traceback: 'Traceback' });
		expect([comparison.busy, comparison.hasShape]).toEqual([false, false]);
		expect(draws()).toBe(before);
		expect(studio.hasMesh).toBe(true);
		expect($state.snapshot(studio.status)).toEqual(status);

		mockApi.renderComparison.mockImplementation(async () => built('old', 60));
		studio.updateParam('width', 60, 'immediate');
		await settle();
		expect(comparison.failure).toBeNull();
		expect(drawn()).toEqual(['now-60', 'old-60']);
	});

	it('says why it could not start, and asks nothing more', async () => {
		mockApi.startComparison.mockRejectedValue(new ApiRequestError('No commit yet', 409, 'no_commit_yet'));
		await start();
		studio.updateParam('width', 60, 'immediate');
		await settle();
		expect(comparison.failure?.error).toBe('No commit yet');
		expect(comparison.busy).toBe(false);
		expect(mockApi.renderComparison).not.toHaveBeenCalled();
	});

	it('draws a layout as the last commit has it, and says so when it has none', async () => {
		const layout = (key: string, label: string) => ({ key, label, description: '', arrange: false });
		now = { ...now, layouts: [layout('print', 'Print'), layout('flat', 'Flat')] };
		mockApi.startComparison.mockImplementation(async () => committed({ layouts: [layout('print', 'Print')] }));
		await studio.handleFileChanged('/lib/box/box.py');
		await start();
		studio.selectLayout('print');
		await settle();
		expect(mockApi.renderComparison.mock.lastCall![1]).toEqual({ params: { width: 40 }, layout: 'print' });

		const asked = mockApi.renderComparison.mock.calls.length;
		studio.selectLayout('flat');
		await settle();
		expect(comparison.failure?.error).toContain('"Flat"');
		expect(drawn()).toEqual(['now-50']);
		expect(mockApi.renderComparison).toHaveBeenCalledTimes(asked);
		studio.selectLayout('');
		await settle();
		expect(comparison.failure).toBeNull();
		expect(drawn()).toEqual(['now-50', 'old-40']);
	});

	it('forgets a build of one layout that arrives after another was picked', async () => {
		const slow = deferred<RenderResponse>();
		mockApi.renderComparison.mockImplementationOnce(() => slow.promise);
		now = { ...now, layouts: [{ key: 'flat', label: 'Flat', description: '', arrange: true }] };
		await studio.handleFileChanged('/lib/box/box.py');
		await start();
		studio.selectLayout('flat');
		await settle();
		slow.resolve(built('old', 40));
		await settle();
		expect(drawn()).toEqual(['now-50']);
		expect(comparison.busy).toBe(false);
	});

	it.each([
		['another model opens', () => void studio.selectModel('lib/cup')],
		['the model closes', () => studio.clearActiveModel()],
	])('ends when %s', async (_, leave) => {
		await start();
		leave();
		expect(comparison.modelId).toBeNull();
		await settle();
		expect(mockApi.stopComparison).toHaveBeenCalledExactlyOnceWith('lib/box');
		if (studio.activeModelId) expect(drawn()).toEqual(['now-50']);
	});

	it('ends when the last commit is another, or the model is unchanged', async () => {
		const status = (head: string, ...paths: string[]) => ({
			lib: makeGitStatus({ head, changes: paths.map((path) => makeGitChange(path)) }),
		});
		await start();
		comparison.gitChanged(status(HEAD.sha, 'box/box.py', 'cup/cup.py'));
		comparison.gitChanged({ lib: makeGitStatus({ error: 'git is busy' }) });
		expect(comparison.modelId).toBe('lib/box');
		comparison.gitChanged(status(HEAD.sha, 'cup/cup.py'));
		expect(comparison.modelId).toBeNull();
		await start();
		comparison.gitChanged(status('b'.repeat(40), 'box/box.py'));
		expect(comparison.modelId).toBeNull();
		expect(drawn()).toEqual(['now-50']);
	});

	it('ends when the server has ended it', async () => {
		await start();
		mockApi.renderComparison.mockRejectedValueOnce(new ApiRequestError('Gone', 409, 'comparison_ended'));
		studio.updateParam('width', 60, 'immediate');
		await settle();
		expect(comparison.modelId).toBeNull();
		expect(drawn()).toEqual(['now-60']);
	});

	it('stops a start that is closed before it is ready, and starts the next only after that', async () => {
		const slow = deferred<ComparisonResponse>();
		mockApi.startComparison.mockImplementationOnce(() => slow.promise);
		void comparison.start('lib/box');
		await settle();
		expect(comparison.busy).toBe(true);
		comparison.close();
		void comparison.start('lib/box');
		await settle();
		expect(mockApi.stopComparison).toHaveBeenCalledOnce();
		expect(mockApi.startComparison).toHaveBeenCalledOnce();

		// It got to the server after its end, which is therefore sent again.
		slow.resolve(committed());
		await settle();
		expect(mockApi.stopComparison).toHaveBeenCalledTimes(2);
		expect(mockApi.startComparison).toHaveBeenCalledTimes(2);
		expect(drawn()).toEqual(['now-50', 'old-40']);
	});

	describe('when presets are saved meanwhile', () => {
		const base = (width: number): Preset => ({
			key: 'base',
			label: 'Base',
			description: '',
			source: 'base',
			params: {},
			resolved_params: { width },
		});
		const preset = (key: string, source: string, width: number): Preset => ({
			...base(width),
			key,
			label: key,
			source,
		});
		/** Opens the model on a preset and compares it. */
		const startOn = async (key: string, presets: Preset[], committedPresets: Preset[]) => {
			now = { ...now, presets };
			mockApi.startComparison.mockImplementation(async () => committed({ presets: committedPresets }));
			await studio.handleFileChanged('/lib/box/box.py');
			studio.selectPreset(key);
			await start();
		};
		/** Sets a width and saves it, and has the last commit's model give `committedPresets` from then on. */
		const save = async (key: string, scope: 'library' | 'user', presets: Preset[], committedPresets: Preset[]) => {
			mockApi.updatePreset.mockResolvedValue({ ok: true, presets, selected_key: key });
			mockApi.readComparison.mockImplementation(async () => committed({ presets: committedPresets }));
			await studio.updatePreset(key, scope);
			await settle();
		};

		it("builds the last commit with the user's own preset as it is now", async () => {
			const own = (width: number) => preset('mine', 'user', width);
			await startOn('mine', [base(50), own(60)], [base(40), own(60)]);
			expect(drawn()).toEqual(['now-60', 'old-60']);
			studio.updateParam('width', 70, 'immediate');
			await settle();
			await save('mine', 'user', [base(50), own(70)], [base(40), own(70)]);
			expect(drawn()).toEqual(['now-70', 'old-70']);
		});

		it("builds it with the user's new layer on Base", async () => {
			await startOn('base', [base(50)], [base(40)]);
			studio.updateParam('width', 80, 'immediate');
			await settle();
			await save('base', 'user', [base(80)], [base(80)]);
			expect(drawn()).toEqual(['now-80', 'old-80']);
		});

		it('shows a library preset that was saved as a difference', async () => {
			const wide = (width: number) => preset('wide', 'library', width);
			await startOn('wide', [base(50), wide(60)], [base(40), wide(60)]);
			studio.updateParam('width', 70, 'immediate');
			await settle();
			expect(drawn()).toEqual(['now-70', 'old-70']);
			await save('wide', 'library', [base(50), wide(70)], [base(40), wide(60)]);
			expect(drawn()).toEqual(['now-70', 'old-60']);
		});

		it('builds nothing until it has the new presets, and lets only the latest answer count', async () => {
			await start();
			const [first, second] = [deferred<ComparisonResponse>(), deferred<ComparisonResponse>()];
			mockApi.readComparison
				.mockImplementationOnce(() => first.promise)
				.mockImplementationOnce(() => second.promise);
			studio.presets = [base(50)];
			studio.updateParam('width', 60, 'immediate');
			studio.presets = [base(50)];
			await settle();
			expect(comparison.busy).toBe(true);
			expect(oldWidths()).toEqual([40]);
			second.resolve(committed({ presets: [base(45)] }));
			await settle();
			first.resolve(committed({ presets: [base(99)] }));
			studio.updateParam('width', 50, 'immediate');
			await settle();
			expect(oldWidths()).toEqual([40, 60, 45]);
			expect(comparison.busy).toBe(false);
		});

		it('reads them again when they were saved while it started', async () => {
			const slow = deferred<ComparisonResponse>();
			mockApi.startComparison.mockImplementationOnce(() => slow.promise);
			void comparison.start('lib/box');
			await settle();
			mockApi.readComparison.mockImplementation(async () => committed({ presets: [base(45)] }));
			studio.presets = [base(50)];
			expect(mockApi.readComparison).not.toHaveBeenCalled();
			slow.resolve(committed());
			await settle();
			expect(oldWidths()).toEqual([45]);
		});

		it('says when they could not be read, and tries again with the next change', async () => {
			await start();
			mockApi.readComparison.mockRejectedValueOnce(new ApiRequestError('Bad presets file', 422, 'invalid'));
			studio.presets = [base(50)];
			await settle();
			expect(comparison.failure?.error).toBe('Bad presets file');
			expect(comparison.busy).toBe(false);
			void studio.triggerRender(false, true);
			await settle();
			expect(comparison.failure).toBeNull();
			expect(drawn()).toEqual(['now-50', 'old-40']);
		});
	});

	it('leaves the parts, the known meshes and an export as they are without it', async () => {
		studio.hasDesktop = true;
		mockApi.exportModel.mockResolvedValue({ ok: true, cancelled: true });
		const observe = async () => {
			await studio.triggerRender(false, true);
			await studio.exportActiveModel('3mf', { layout: '' });
			return $state.snapshot({
				exported: mockApi.exportModel.mock.lastCall,
				render: mockApi.renderModel.mock.lastCall!.slice(0, 3),
				renderParts: studio.renderParts,
				referenceParts: studio.referenceParts,
				layoutInfo: await studio.resolveLayoutExportInfo(''),
			});
		};
		const without = await observe();
		await start();
		for (const mode of ['both', 'before'] as const) {
			comparison.setMode(mode);
			expect(await observe()).toEqual(without);
			expect(drawn()).toContain('old-40');
		}
		expect(without.render[2]).toMatchObject({ knownMeshes: ['now-50'] });
	});
});
