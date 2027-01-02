import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type {
	FolderContents,
	ItemContents,
	RefactorResult,
	ModelDetailResponse,
	ModelInfo,
	Preset,
	ReadOnlyLibraryChange,
	MeshBuffers,
	RenderedPart,
	RenderedShapes,
	RenderResponse,
} from './types';

vi.mock('./api', async () => (await import('./testing/studio')).mockedApi());

import type { CadViewportController } from './cadViewer';
import { ApiRequestError, type RenderOptions } from './api';
import { OUTPUT_PAUSE_MS } from './buildOutput';
import { StudioState } from './studioState.svelte';
import { makeDetail, makeModel, makeViewport, mockApi, resetPanes } from './testing/studio';
import { workspaceLayout } from './workspaceLayout.svelte';

describe('StudioState', () => {
	let state: StudioState;
	let fakeViewport: CadViewportController;

	beforeEach(() => {
		vi.clearAllMocks();
		if (typeof localStorage === 'undefined' || typeof localStorage.clear !== 'function') {
			const store = new Map<string, string>();
			vi.stubGlobal('localStorage', {
				getItem: (k: string) => store.get(k) ?? null,
				setItem: (k: string, v: string) => {
					store.set(k, String(v));
				},
				removeItem: (k: string) => {
					store.delete(k);
				},
				clear: () => {
					store.clear();
				},
				key: (i: number) => Array.from(store.keys())[i] ?? null,
				get length() {
					return store.size;
				},
			});
		} else {
			localStorage.clear();
		}
		state = new StudioState();
		state.config = {
			libraries: [{ id: 'lib', name: 'Lib', path: '/lib' }],
			python_path: '/usr/bin/python3',
			export_dir: '/exports',
			theme: 'dark',
		};
		fakeViewport = makeViewport();
	});

	afterEach(() => {
		state?.destroy();
	});

	it('knows which models have unsaved values, open or not', async () => {
		mockApi.renderModel.mockResolvedValue({ ok: true, shapes: {} });
		mockApi.getModel.mockImplementation(async (id: string) => makeDetail(makeModel(id), 50));
		await state.selectModel('lib/box');
		expect([...state.unsavedModelIds]).toEqual([]);
		state.updateParam('width', 60, 'immediate');
		expect([...state.unsavedModelIds]).toEqual(['lib/box']);
		await state.selectModel('lib/cup');
		expect([...state.unsavedModelIds]).toEqual(['lib/box']);
		await state.selectModel('lib/box');
		state.updateParam('width', 50, 'immediate');
		expect([...state.unsavedModelIds]).toEqual([]);
	});

	it('queues pendingRender when viewport attaches after initial render completes', async () => {
		const box = makeModel('lib/box');
		mockApi.getModel.mockResolvedValueOnce(makeDetail(box, 50));
		mockApi.renderModel.mockResolvedValueOnce({
			ok: true,
			shapes: { id: '/box', parts: [] },
			build_time_ms: 12,
			tessellate_time_ms: 4,
		} satisfies RenderResponse);

		await state.selectModel('lib/box');
		expect(state.hasMesh).toBe(false);

		state.attachViewport(fakeViewport);
		expect(state.hasMesh).toBe(true);
		expect(fakeViewport.renderShapes).toHaveBeenCalledWith('lib/box', { id: '/box', parts: [] }, 'reset', [], {});
	});

	it('clears viewport and resets hasMesh on clearActiveModel and selectModel failure', async () => {
		state.attachViewport(fakeViewport);
		const box = makeModel('lib/box');
		mockApi.getModel.mockResolvedValueOnce(makeDetail(box, 50));
		mockApi.renderModel.mockResolvedValueOnce({ ok: true, shapes: { id: '/box' } });

		await state.selectModel('lib/box');
		expect(state.hasMesh).toBe(true);

		// clearActiveModel clears viewport & hasMesh
		state.clearActiveModel();
		expect(state.hasMesh).toBe(false);
		expect(state.activeModelId).toBeNull();
		expect(fakeViewport.clear).toHaveBeenCalledTimes(1);

		// Re-render good model, then select a broken model -> clears stale mesh
		mockApi.getModel.mockResolvedValueOnce(makeDetail(box, 50));
		mockApi.renderModel.mockResolvedValueOnce({ ok: true, shapes: { id: '/box' } });
		await state.selectModel('lib/box');
		expect(state.hasMesh).toBe(true);

		mockApi.getModel.mockResolvedValueOnce({
			ok: false,
			error: 'SyntaxError in broken.py',
			traceback: 'line 1',
		});
		await state.selectModel('lib/broken');
		expect(state.hasMesh).toBe(false);
		expect(state.modelLoadError).toBe('SyntaxError in broken.py');
		expect(fakeViewport.clear).toHaveBeenCalledTimes(2);

		// Re-render good model, then hit a build error during render -> clears stale mesh
		mockApi.getModel.mockResolvedValueOnce(makeDetail(box, 50));
		mockApi.renderModel.mockResolvedValueOnce({ ok: true, shapes: { id: '/box' } });
		await state.selectModel('lib/box');
		expect(state.hasMesh).toBe(true);

		mockApi.renderModel.mockResolvedValueOnce({
			ok: false,
			error: 'RuntimeError: fillet failed',
			traceback: 'Traceback...',
		});
		await state.triggerRender(false, true);
		expect(state.hasMesh).toBe(false);
		expect(state.status.kind).toBe('error');
		expect(fakeViewport.clear).toHaveBeenCalledTimes(3);
	});

	it('handleFileChanged filters unrelated models, sequences/coalesces rapid reloads, and refreshes preferredKey', async () => {
		state.attachViewport(fakeViewport);
		const box = makeModel('lib/box');
		const other = makeModel('lib/other');
		state.models = [box, other];

		mockApi.getModel.mockResolvedValueOnce(makeDetail(box, 50));
		mockApi.renderModel.mockResolvedValueOnce({ ok: true, shapes: { id: '/box' } });
		await state.selectModel('lib/box');

		// 1) Unrelated model change refreshes list ONLY without re-loading or re-rendering active model
		mockApi.listModels.mockResolvedValueOnce({
			ok: true,
			libraries: state.config.libraries,
			models: [box, other],
		});
		await state.handleFileChanged('/lib/other/other.py');
		expect(mockApi.listModels).toHaveBeenCalledTimes(1);
		expect(mockApi.getModel).toHaveBeenCalledTimes(1); // still just initial selectModel

		// 2) Active model / shared utils change reloads active model & refreshes preferredKey
		let resolvePass1List!: (v: unknown) => void;
		mockApi.listModels
			.mockImplementationOnce(
				() =>
					new Promise((res) => {
						resolvePass1List = res;
					}),
			)
			.mockResolvedValueOnce({
				ok: true,
				libraries: state.config.libraries,
				models: [box, other],
			});

		mockApi.getModel
			.mockResolvedValueOnce(makeDetail(box, 60, 'preset_a'))
			.mockResolvedValueOnce(makeDetail(box, 75, 'preset_b'));
		mockApi.renderModel
			.mockResolvedValueOnce({ ok: true, shapes: { id: '/box2' } })
			.mockResolvedValueOnce({ ok: true, shapes: { id: '/box3' } });

		const p1 = state.handleFileChanged('/lib/utils/helpers.py');
		const p2 = state.handleFileChanged('/lib/box/box.py');
		resolvePass1List({
			ok: true,
			libraries: state.config.libraries,
			models: [box, other],
		});
		await Promise.all([p1, p2]);

		// Both coalesced passes ran sequentially and latest preferredKey won
		expect(state.preferredKey).toBe('preset_b');
		expect(state.defaults).toEqual({ width: 75 });
	});

	it('hot reload applies edited source defaults but keeps values the user changed', async () => {
		const box = makeModel('lib/box');
		state.models = [box];
		mockApi.listModels.mockResolvedValue({ ok: true, libraries: state.config.libraries, models: [box] });
		mockApi.renderModel.mockResolvedValue({ ok: true, shapes: { id: '/box' } });

		mockApi.getModel.mockResolvedValueOnce(makeDetail(box, 10));
		await state.selectModel('lib/box');
		mockApi.getModel.mockResolvedValueOnce(makeDetail(box, 20));
		await state.handleFileChanged('/lib/box/box.py');
		expect(state.params).toEqual({ width: 20 });
		expect(state.paramsModified).toBe(false);

		state.params = { width: 33 };
		mockApi.getModel.mockResolvedValueOnce(makeDetail(box, 40));
		await state.handleFileChanged('/lib/box/box.py');
		expect(state.params).toEqual({ width: 33 });
	});

	it("does not save one model's params under a model that is still loading", async () => {
		const box = makeModel('lib/box');
		const cap = makeModel('lib/cap');
		const lid = makeModel('lib/lid');
		mockApi.renderModel.mockResolvedValue({ ok: true, shapes: { id: '/shape' } });

		mockApi.getModel.mockResolvedValueOnce(makeDetail(box, 10));
		await state.selectModel('lib/box');
		state.params = { width: 33 };

		mockApi.getModel
			.mockImplementationOnce(() => new Promise(() => {}))
			.mockResolvedValueOnce(makeDetail(lid, 5))
			.mockResolvedValueOnce(makeDetail(cap, 20));
		void state.selectModel('lib/cap');
		await state.selectModel('lib/lid');
		await state.selectModel('lib/cap');
		expect(state.params).toEqual({ width: 20 });
	});

	describe('a spec', () => {
		function makeSpecDetail(preferredKey: string): ModelDetailResponse {
			const spec: ModelInfo = {
				...makeModel('lib/magnet_disc'),
				role: 'spec',
			};
			const field = (name: string) => ({
				name,
				path: name,
				label: name,
				type: 'float' as const,
				description: '',
			});
			return {
				ok: true,
				model: spec,
				fields: [field('diameter'), field('thickness')],
				defaults: {},
				layouts: [],
				presets: [
					{
						key: 'disc_6x2',
						label: '6 x 2',
						description: '',
						source: 'library',
						params: { diameter: 6, thickness: 2 },
						resolved_params: { diameter: 6, thickness: 2 },
					},
					{
						key: 'disc_8x3',
						label: '8 x 3',
						description: '',
						source: 'library',
						params: { diameter: 8, thickness: 3 },
						resolved_params: { diameter: 8, thickness: 3 },
					},
				],
				components: {},
				preferred_key: preferredKey,
			};
		}

		it('opens on its preferred preset, else its first, and never renders', async () => {
			state.attachViewport(fakeViewport);
			mockApi.getModel.mockResolvedValueOnce(makeSpecDetail('disc_8x3'));
			await state.selectModel('lib/magnet_disc');
			expect(state.selectedPresetKey).toBe('disc_8x3');
			expect(state.params).toEqual({ diameter: 8, thickness: 3 });

			mockApi.getModel.mockResolvedValueOnce(makeSpecDetail(''));
			await state.selectModel('lib/magnet_disc');
			expect(state.selectedPresetKey).toBe('disc_6x2');
			expect(state.params).toEqual({ diameter: 6, thickness: 2 });
			expect(state.paramsModified).toBe(false);

			expect(state.activeModelIsSpec).toBe(true);
			expect(state.activeModelRenderable).toBe(false);
			expect(mockApi.renderModel).not.toHaveBeenCalled();
		});

		it('falls back to its opening preset, not Base, when the selected preset is gone', async () => {
			mockApi.getModel.mockResolvedValueOnce(makeSpecDetail(''));
			await state.selectModel('lib/magnet_disc');
			state.selectPreset('missing');
			expect(state.selectedPresetKey).toBe('disc_6x2');
			expect(state.params).toEqual({ diameter: 6, thickness: 2 });
		});
	});

	it('applyUpdateDefaults refreshes preferredKey and clears param memory when params updated', async () => {
		state.attachViewport(fakeViewport);
		const box = makeModel('lib/box');
		mockApi.getModel
			.mockResolvedValueOnce(makeDetail(box, 50, 'old_key'))
			.mockResolvedValueOnce(makeDetail(box, 80, 'new_key'));
		mockApi.renderModel
			.mockResolvedValueOnce({ ok: true, shapes: { id: '/box' } })
			.mockResolvedValueOnce({ ok: true, shapes: { id: '/box2' } });
		mockApi.updateModelDefaults.mockResolvedValueOnce({
			ok: true,
			updated: 1,
			link_changes: [],
			changes: [],
			unsupported: [],
		});

		await state.selectModel('lib/box');
		state.updateParam('width', 80, 'preview');
		await state.applyUpdateDefaults('abc123');
		expect(state.preferredKey).toBe('new_key');
		expect(state.params).toEqual({ width: 80 });
		expect(mockApi.renderModel).toHaveBeenCalledTimes(2);
	});

	it('opens a preset dialog on another model after opening that model', async () => {
		state.attachViewport(fakeViewport);
		const box = makeModel('lib/box');
		const bin = makeModel('lib/bin');
		mockApi.getModel.mockResolvedValueOnce(makeDetail(box, 50)).mockResolvedValueOnce(makeDetail(bin, 20));
		mockApi.renderModel.mockResolvedValue({ ok: true, shapes: { id: '/x' } });

		await state.selectModel('lib/box');
		await state.openPresetAction('lib/bin', 'base', 'rename');
		expect(state.activeModelId).toBe('lib/bin');
		expect(state.presetForAction('rename')?.key).toBe('base');
		expect(state.presetForAction('delete')).toBeNull();

		await state.openPresetAction('lib/bin', 'base', 'verify');
		expect(state.presetDetailsModalOpen).toBe(true);
		expect(state.presetDetailsKey).toBe('base');

		// A dialog left open for a model that is no longer open shows nothing.
		state.activeModel = box;
		expect(state.presetForAction('rename')).toBeNull();
	});

	it('setPreferredPreset pins a model other than the open one in the Explorer only', async () => {
		state.attachViewport(fakeViewport);
		const box = makeModel('lib/box');
		const bin = makeModel('lib/bin');
		state.models = [box, bin];
		mockApi.getModel.mockResolvedValueOnce(makeDetail(box, 50, 'tall'));
		mockApi.renderModel.mockResolvedValue({ ok: true, shapes: { id: '/x' } });
		await state.selectModel('lib/box');
		expect(state.preferredPresetOf(state.models[0])).toBe('tall');

		mockApi.setPreferredPreset.mockResolvedValueOnce({ ok: true, preferred_key: 'wide' });
		await state.setPreferredPreset('wide', 'lib/bin');
		expect(state.preferredKey).toBe('tall');
		expect(state.preferredPresetOf(state.models[1])).toBe('wide');

		mockApi.setPreferredPreset.mockResolvedValueOnce({ ok: true, preferred_key: '' });
		await state.setPreferredPreset('');
		expect(state.preferredKey).toBe('');
		expect(state.preferredPresetOf(state.models[0])).toBe('base');
	});

	it('openUpdateSourceModal closes preset modals', () => {
		state.createPresetModalOpen = true;
		state.updatePresetModalOpen = true;
		state.presetDetailsModalOpen = true;
		state.managePresetsModalOpen = true;
		state.openUpdateSourceModal();
		expect(state.createPresetModalOpen).toBe(false);
		expect(state.updatePresetModalOpen).toBe(false);
		expect(state.presetDetailsModalOpen).toBe(false);
		expect(state.managePresetsModalOpen).toBe(false);
		expect(state.updateSourceModalOpen).toBe(true);
	});

	it('renamePreset on base updates presets and syncModelPresetSummaries', async () => {
		const box = makeModel('lib/box');
		state.models = [box];
		mockApi.getModel.mockResolvedValueOnce(makeDetail(box, 50));
		mockApi.renderModel.mockResolvedValueOnce({ ok: true, shapes: { id: '/box' } });
		await state.selectModel('lib/box');

		mockApi.renamePreset.mockResolvedValueOnce({
			ok: true,
			key: 'base',
			presets: [
				{
					key: 'base',
					label: 'Standard Box',
					description: '40mm baseline',
					source: 'base',
					tags: ['Workshop'],
					params: {},
				},
			],
		});

		const newKey = await state.renamePreset('base', 'base', 'Standard Box', '40mm baseline', ['Workshop']);
		expect(newKey).toBe('base');
		expect(state.models[0]?.presets).toEqual([
			{
				key: 'base',
				label: 'Standard Box',
				description: '40mm baseline',
				source: 'base',
				tags: ['Workshop'],
			},
		]);
		expect(state.activeModel?.presets).toEqual(state.models[0]?.presets);
	});

	it('undoes and redoes parameter changes, and forgets them when another model opens', async () => {
		state.attachViewport(fakeViewport);
		const box = makeModel('lib/box');
		const cap = makeModel('lib/cap');
		mockApi.getModel.mockResolvedValueOnce(makeDetail(box, 50)).mockResolvedValueOnce(makeDetail(cap, 20));
		mockApi.renderModel.mockResolvedValue({ ok: true, shapes: { id: '/shape' } });

		await state.selectModel('lib/box');
		expect(state.canUndo).toBe(false);
		state.updateParam('width', 60, 'immediate');
		state.resetParams();
		expect(state.params.width).toBe(50);

		expect(state.undoParams()).toBe(true);
		expect(state.params.width).toBe(60);
		expect(state.undoParams()).toBe(true);
		expect(state.params.width).toBe(50);
		expect(state.canUndo).toBe(false);
		expect(state.redoParams()).toBe(true);
		expect(state.params.width).toBe(60);
		expect(state.canRedo).toBe(true);

		await state.selectModel('lib/cap');
		expect(state.canUndo).toBe(false);
		expect(state.canRedo).toBe(false);
		expect(state.undoParams()).toBe(false);
	});

	describe('back and forward', () => {
		const box = makeModel('lib/box');
		const cap = makeModel('lib/cap');
		const wide: Preset = {
			key: 'wide',
			label: 'Wide',
			description: '',
			source: 'library',
			params: { width: 90 },
			resolved_params: { width: 90 },
		};

		beforeEach(() => {
			resetPanes();
			state.models = [box, cap];
			mockApi.getModel.mockImplementation(async (id: string) => {
				const detail = makeDetail(id === box.id ? box : cap, id === box.id ? 50 : 20);
				return { ...detail, presets: [...detail.presets!, wide] };
			});
			mockApi.renderModel.mockResolvedValue({ ok: true, shapes: { id: '/shape' } });
		});

		afterEach(() => {
			resetPanes();
			mockApi.getModel.mockReset();
		});

		/** Where the user is, once the model has loaded. */
		async function place() {
			await vi.waitFor(() => expect(state.modelLoading).toBe(false));
			return [state.activeModelId, workspaceLayout.frontOf('readme'), state.readmeModel?.id];
		}

		it('returns to a model with its preset, and forward again', async () => {
			await state.selectModel('lib/box');
			expect(state.canGoBack).toBe(false);
			state.selectPreset('wide');
			await state.selectModel('lib/cap');

			state.goBack();
			expect(await place()).toEqual(['lib/box', 'params', 'lib/box']);
			expect(state.selectedPresetKey).toBe('wide');
			expect(state.canGoBack).toBe(false);

			state.goForward();
			expect(await place()).toEqual(['lib/cap', 'params', 'lib/cap']);
			expect(state.canGoForward).toBe(false);
		});

		it('steps through the presets in order, wrapping, and each step can be undone', async () => {
			await state.selectModel('lib/box');
			const keys = state.presets.map((p) => p.key);
			expect(keys.length).toBeGreaterThan(1);
			const start = keys.indexOf(state.selectedPresetKey);
			state.updateParam('width', 123, 'preview');

			for (let i = 1; i <= keys.length; i++) {
				state.stepPreset(1);
				expect(state.selectedPresetKey).toBe(keys[(start + i) % keys.length]);
			}
			state.stepPreset(-1);
			expect(state.selectedPresetKey).toBe(keys[(start - 1 + keys.length) % keys.length]);
			expect(state.canGoBack).toBe(false);

			for (let i = 0; i <= keys.length; i++) state.undoParams();
			expect(state.selectedPresetKey).toBe(keys[start]);
			expect(state.params.width).toBe(123);
		});

		it('keeps unsaved edits on the way', async () => {
			await state.selectModel('lib/box');
			state.selectPreset('wide');
			state.updateParam('width', 123, 'preview');
			await state.selectModel('lib/cap');
			state.goBack();
			await place();
			expect(state.params.width).toBe(123);
			expect(state.selectedPresetKey).toBe('wide');
		});

		it("shows a component's README with the model left open, and returns from it", async () => {
			await state.selectModel('lib/box');
			state.updateParam('width', 123, 'preview');
			state.showReadme('lib/box', 'readme-width');
			state.showReadme('lib/cap');
			expect(await place()).toEqual(['lib/box', 'readme', 'lib/cap']);
			expect(state.readmeIsBorrowed).toBe(true);

			state.goBack();
			expect(await place()).toEqual(['lib/box', 'readme', 'lib/box']);
			state.goBack();
			expect(await place()).toEqual(['lib/box', 'params', 'lib/box']);
			expect(state.params.width).toBe(123);
			expect(mockApi.getModel).toHaveBeenCalledTimes(1);
		});

		it('with the README beside the parameters, counts only a change of README or model', async () => {
			workspaceLayout.move(['readme'], { place: 'column', side: 'right' });
			await state.selectModel('lib/box');
			state.showReadme('lib/box', 'readme-width');
			expect(state.canGoBack).toBe(false);
			state.showReadme('lib/cap');
			expect(state.canGoBack).toBe(true);
			state.goBack();
			expect(await place()).toEqual(['lib/box', 'readme', 'lib/box']);
		});

		it('passes over tab switches once the README has its own pane', async () => {
			await state.selectModel('lib/cap');
			await state.selectModel('lib/box');
			state.showTab('readme');
			state.showTab('params');
			workspaceLayout.move(['readme'], { place: 'column', side: 'right' });
			state.goBack();
			expect(await place()).toEqual(['lib/cap', 'readme', 'lib/cap']);
		});

		it('leaves a collapsed section closed, which a README opens again', async () => {
			await state.selectModel('lib/box');
			state.showTab('readme');
			await state.selectModel('lib/cap');
			workspaceLayout.collapse(['params', 'readme']);
			expect(workspaceLayout.isCollapsed('params')).toBe(true);

			state.goBack();
			await place();
			expect(state.activeModelId).toBe('lib/box');
			expect(workspaceLayout.isCollapsed('params')).toBe(true);
			// Before it was the same model with the parameters in front, which looks no different now.
			expect(state.canGoBack).toBe(false);

			state.showReadme('lib/cap');
			expect(workspaceLayout.isOnScreen('readme')).toBe(true);
			state.togglePane('readme');
			state.togglePane('readme');
			expect(state.readmeModel?.id).toBe('lib/cap');
		});

		it('leaves a README that was collapsed by itself closed, with the parameters in front', async () => {
			await state.selectModel('lib/box');
			state.showTab('readme');
			await state.selectModel('lib/cap');
			state.togglePane('readme');
			expect(workspaceLayout.isOnScreen('params')).toBe(true);

			state.goBack();
			await place();
			expect(state.activeModelId).toBe('lib/box');
			expect(workspaceLayout.isCollapsed('readme')).toBe(true);
			expect(workspaceLayout.isOnScreen('params')).toBe(true);
			expect(state.canGoBack).toBe(false);
		});

		it('returns to the Explorer when the README was opened over it', async () => {
			workspaceLayout.move(['readme'], { place: 'tab', pane: 'explorer' });
			state.showTab('explorer');
			await state.selectModel('lib/box');
			const steps = state.canGoBack;
			state.showTab('params');
			expect(state.canGoBack).toBe(steps);

			await state.viewModelReadme('lib/box');
			expect(await place()).toEqual(['lib/box', 'readme', 'lib/box']);
			state.goBack();
			expect(await place()).toEqual(['lib/box', 'explorer', 'lib/box']);
		});

		it('skips deleted models, follows renamed ones, and forgets forward on a new step', async () => {
			await state.selectModel('lib/box');
			await state.selectModel('lib/cap');
			state.goBack();
			await place();
			expect(state.canGoForward).toBe(true);
			state.showTab('readme');
			expect(state.canGoForward).toBe(false);

			await state.selectModel('lib/cap');
			const crate = makeModel('lib/crate');
			mockApi.applyRefactor.mockResolvedValue({
				ok: true,
				moved_models: [{ old_id: 'lib/box', new_id: 'lib/crate', name: 'crate', has_user_presets: false }],
				new_model_id: 'lib/crate',
				new_path: 'crate',
			});
			mockApi.listModels.mockResolvedValue({ ok: true, models: [crate, cap] });
			await state.applyRefactor('lib', {
				kind: 'model',
				model_id: 'lib/box',
				new_name: 'crate',
				fingerprint: 'a',
			});
			expect(state.canGoBack).toBe(true);
			state.models = [cap];
			expect(state.canGoBack).toBe(false);
			state.goBack();
			expect(state.activeModelId).toBe('lib/cap');
		});
	});

	it('preserves unsaved param edits in paramMemory across model switches and supports cancelActiveBuild & skipOnboarding', async () => {
		state.attachViewport(fakeViewport);
		const box = makeModel('lib/box');
		const cap = makeModel('lib/cap');

		mockApi.getModel
			.mockResolvedValueOnce(makeDetail(box, 50))
			.mockResolvedValueOnce(makeDetail(cap, 20))
			.mockResolvedValueOnce(makeDetail(box, 50));
		mockApi.renderModel.mockResolvedValue({ ok: true, shapes: { id: '/shape' } });

		await state.selectModel('lib/box');
		state.updateParam('width', 123, 'preview');

		await state.selectModel('lib/cap');
		await state.selectModel('lib/box');
		expect(state.params.width).toBe(123);

		// Reset clears paramMemory
		state.resetParams();
		expect(state.params.width).toBe(50);

		// cancelActiveBuild aborts render & clears buildStartedAt
		let rejectRender!: (err: unknown) => void;
		mockApi.renderModel.mockImplementationOnce(
			(_id: string, _p: unknown, _options: unknown, signal?: AbortSignal) =>
				new Promise((_res, rej) => {
					rejectRender = rej;
					signal?.addEventListener('abort', () => rej(new DOMException('Aborted', 'AbortError')));
				}),
		);
		mockApi.cancelRender.mockResolvedValueOnce({ ok: true, cancelled: true, output: '' });

		const renderPromise = state.triggerRender(false, true);
		expect(state.rendering).toBe(true);
		expect(state.buildStartedAt).not.toBeNull();
		await state.cancelActiveBuild();
		await renderPromise.catch(() => rejectRender?.(new Error('aborted')));
		expect(mockApi.cancelRender).toHaveBeenCalledTimes(1);
		expect(state.rendering).toBe(false);
		expect(state.buildStartedAt).toBeNull();
		expect(state.status).toMatchObject({ kind: 'cancelled', output: '' });

		// skipOnboarding saves onboarding_skipped: true
		state.onboardingOpen = true;
		state.needsOnboarding = true;
		mockApi.saveConfig.mockResolvedValueOnce({
			config: { ...state.config, onboarding_skipped: true },
			resolved_python: '/usr/bin/python3',
			needs_onboarding: false,
			has_desktop: true,
			worker_running: true,
			worker_error: '',
		});
		mockApi.listModels.mockResolvedValueOnce({
			ok: true,
			libraries: state.config.libraries,
			models: [],
		});

		await state.skipOnboarding();
		expect(state.onboardingOpen).toBe(false);
		expect(state.needsOnboarding).toBe(false);
		expect(mockApi.saveConfig).toHaveBeenCalledWith(state.config.libraries, '/usr/bin/python3', '/exports', {
			onboarding_skipped: true,
		});
	});

	it('tracks defaultExportFilename and supports resetExportFilename', async () => {
		state.attachViewport(fakeViewport);
		const box = makeModel('lib/box');
		mockApi.getModel.mockResolvedValueOnce(makeDetail(box, 50));
		mockApi.renderModel
			.mockResolvedValueOnce({
				ok: true,
				shapes: { id: '/box' },
				export_filename: 'box_50mm',
			})
			.mockResolvedValueOnce({
				ok: true,
				shapes: { id: '/box2' },
				export_filename: 'box_80mm',
			});

		await state.selectModel('lib/box');
		expect(state.defaultExportFilename).toBe('box_50mm');
		expect(state.exportFilename).toBe('box_50mm');
		expect(state.exportFilenameEdited).toBe(false);

		// User edits filename; subsequent render updates defaultExportFilename without clobbering user input
		state.setExportFilename('my_custom_box');
		expect(state.exportFilename).toBe('my_custom_box');
		expect(state.exportFilenameEdited).toBe(true);

		state.updateParam('width', 80, 'preview');
		await state.triggerRender(false, true);
		expect(state.defaultExportFilename).toBe('box_80mm');
		expect(state.exportFilename).toBe('my_custom_box');
		expect(state.exportFilenameEdited).toBe(true);

		// Reset restores the latest defaultExportFilename
		state.resetExportFilename();
		expect(state.exportFilename).toBe('box_80mm');
		expect(state.exportFilenameEdited).toBe(false);
	});

	it('scaffoldDemo respects options.selectModel', async () => {
		const demoModel = makeModel('demo/box');
		mockApi.scaffoldModel.mockResolvedValue({
			ok: true,
			target_dir: '/demo',
			library_id: 'demo',
			model_id: 'demo/box',
		});
		mockApi.listModels.mockResolvedValue({
			ok: true,
			libraries: [{ id: 'demo', name: 'demo', path: '/demo' }],
			models: [demoModel],
		});

		// selectModel: false skips selecting model (used by onboarding wizard)
		await state.scaffoldDemo('/demo', { selectModel: false });
		expect(mockApi.getModel).not.toHaveBeenCalled();
		expect(state.activeModelId).toBeNull();

		// Default behavior selects the scaffolded model
		mockApi.getModel.mockResolvedValueOnce(makeDetail(demoModel, 40));
		mockApi.renderModel.mockResolvedValueOnce({ ok: true, shapes: { id: '/demo' } });
		await state.scaffoldDemo('/demo');
		expect(mockApi.getModel).toHaveBeenCalledWith('demo/box');
		expect(state.activeModelId).toBe('demo/box');
	});

	it('generalizes openModelInEditor and revealPath with active model defaults', async () => {
		state.hasDesktop = true;
		const box = makeModel('lib/box');
		state.activeModel = box;
		mockApi.openInEditor.mockResolvedValue({ ok: true });
		mockApi.revealFile.mockResolvedValue({ ok: true });

		await state.openActiveModelInEditor();
		expect(mockApi.openInEditor).toHaveBeenLastCalledWith('/lib/box/box.py');

		await state.openModelInEditor('/lib/other/other.py');
		expect(mockApi.openInEditor).toHaveBeenLastCalledWith('/lib/other/other.py');

		await state.revealActiveModel();
		expect(mockApi.revealFile).toHaveBeenLastCalledWith('/lib/box/box.py');

		await state.revealPath('/lib/other');
		expect(mockApi.revealFile).toHaveBeenLastCalledWith('/lib/other');
	});

	it('exportActiveModel returns structured results for success, cancel, and error', async () => {
		state.hasDesktop = true;
		const noModel = await state.exportActiveModel('stl');
		expect(noModel).toEqual({ ok: false, error: 'No active model selected' });

		const box = makeModel('lib/box');
		mockApi.getModel.mockResolvedValueOnce(makeDetail(box, 50));
		mockApi.renderModel.mockResolvedValueOnce({
			ok: true,
			shapes: { id: '/box' },
			export_filename: 'box_50mm',
			build_time_ms: 10,
			tessellate_time_ms: 5,
		});
		await state.selectModel('lib/box');

		// Success
		mockApi.exportModel.mockResolvedValueOnce({
			ok: true,
			cancelled: false,
			path: '/exports/box_50mm.stl',
			size: 2048,
		});
		const okRes = await state.exportActiveModel('stl', { quality: 'fine' });
		expect(okRes).toEqual({
			ok: true,
			cancelled: false,
			path: '/exports/box_50mm.stl',
			size: 2048,
		});
		expect(state.lastExportPath).toBe('/exports/box_50mm.stl');
		expect(state.status).toEqual({ kind: 'message', message: 'Exported box_50mm.stl (2 KB)' });
		expect(state.exporting).toBe(false);

		// Cancelled preserves previous status & lastExportPath silently
		mockApi.exportModel.mockResolvedValueOnce({ ok: true, cancelled: true, output: '' });
		const cancelRes = await state.exportActiveModel('step');
		expect(cancelRes).toEqual({ ok: true, cancelled: true, output: '' });
		expect(state.lastExportPath).toBe('/exports/box_50mm.stl');
		expect(state.status).toEqual({ kind: 'message', message: 'Exported box_50mm.stl (2 KB)' });

		// Error response
		mockApi.exportModel.mockResolvedValueOnce({
			ok: false,
			error: 'Geometry invalid',
			traceback: 'Traceback...',
		});
		const errRes = await state.exportActiveModel('3mf');
		expect(errRes).toEqual({
			ok: false,
			error: 'Geometry invalid',
			traceback: 'Traceback...',
		});
		expect(state.lastExportPath).toBe('');
		expect(state.status).toEqual({
			kind: 'error',
			action: 'Export failed',
			error: 'Geometry invalid',
			traceback: 'Traceback...',
		});
	});

	it('reloads active model when a spec file changes and skips unrelated models', async () => {
		state.attachViewport(fakeViewport);
		const box = makeModel('lib/box');
		const spec: ModelInfo = {
			...makeModel('lib/profile'),
			rel_path: 'specs/profile.py',
			role: 'spec',
		};
		const other = makeModel('lib/other');
		state.models = [box, spec, other];

		mockApi.getModel.mockResolvedValueOnce(makeDetail(box, 50));
		mockApi.renderModel.mockResolvedValueOnce({ ok: true, shapes: { id: '/box' } });
		await state.selectModel('lib/box');

		mockApi.listModels.mockResolvedValue({
			ok: true,
			libraries: state.config.libraries,
			models: [box, spec, other],
		});
		await state.handleFileChanged('/lib/other/other.py');
		expect(mockApi.getModel).toHaveBeenCalledTimes(1);

		mockApi.getModel.mockResolvedValueOnce(makeDetail(box, 65));
		mockApi.renderModel.mockResolvedValueOnce({ ok: true, shapes: { id: '/box2' } });
		await state.handleFileChanged('/lib/specs/profile.py');
		expect(mockApi.getModel).toHaveBeenCalledTimes(2);
		expect(state.defaults).toEqual({ width: 65 });
	});

	it('keeps Reference toggle available for hidden show_reference scripts and surfaces previewWarning', async () => {
		const scriptModel = makeModel('lib/script_ref');
		const setReferenceVisibility = vi.fn();
		state.attachViewport(makeViewport({ setReferenceVisibility }));

		mockApi.getModel.mockResolvedValueOnce(makeDetail(scriptModel, 10));
		mockApi.renderModel.mockResolvedValueOnce({
			ok: true,
			shapes: { id: '/script_ref' },
			has_preview: true,
			reference_part_ids: ['/script_ref/Wall'],
			preview_warning: 'Preview failed: minor issue',
			preview_traceback: 'Traceback (most recent call last):\nRuntimeError: minor issue',
		});
		await state.selectModel('lib/script_ref');
		expect(state.activeModelHasPreview).toBe(true);
		expect(state.hasMesh).toBe(true);
		expect(state.status).toMatchObject({
			kind: 'ok',
			previewWarning: 'Preview failed: minor issue',
			previewTraceback: 'Traceback (most recent call last):\nRuntimeError: minor issue',
		});

		// Toggling off and triggering another render without reference_part_ids keeps toggle visible
		state.toggleShowReference();
		expect(state.showReference).toBe(false);
		mockApi.renderModel.mockResolvedValueOnce({
			ok: true,
			shapes: { id: '/script_ref' },
			has_preview: true,
		});
		state.updateParam('width', 25, 'preview');
		await state.triggerRender(false, true);
		expect(state.referencePartIds).toEqual([]);
		expect(state.activeModelHasPreview).toBe(true);

		// Toggling back ON triggers a preview render even though static model.has_preview is unset
		mockApi.renderModel.mockResolvedValueOnce({
			ok: true,
			shapes: { id: '/script_ref' },
			has_preview: true,
			reference_part_ids: ['/script_ref/Wall'],
		});
		state.toggleShowReference();
		await vi.waitFor(() => expect(state.referencePartIds).toEqual(['/script_ref/Wall']));
		expect(mockApi.renderModel).toHaveBeenLastCalledWith(
			'lib/script_ref',
			{ width: 25 },
			expect.objectContaining({ preview: true, layout: '' }),
			expect.any(AbortSignal),
		);
	});
});

describe('StudioState agent skill update badge', () => {
	let state: StudioState;

	beforeEach(() => {
		state = new StudioState();
	});

	afterEach(() => {
		vi.restoreAllMocks();
	});

	it('stays off when no status has loaded', () => {
		expect(state.skillsStatus).toBeNull();
		expect(state.hasPendingSkillUpdate).toBe(false);
	});

	it('stays off when the bundled skill is already installed everywhere', () => {
		state.skillsStatus = {
			targets: [],
			has_updates: false,
			embedded_hash: 'sha256:aaa',
		};
		expect(state.hasPendingSkillUpdate).toBe(false);
	});

	it('turns on when an update is available and nothing was dismissed', () => {
		state.skillsStatus = {
			targets: [],
			has_updates: true,
			embedded_hash: 'sha256:aaa',
		};
		expect(state.hasPendingSkillUpdate).toBe(true);
	});

	it('turns off once the matching hash is dismissed, and back on for a newer one', () => {
		state.skillsStatus = {
			targets: [],
			has_updates: true,
			embedded_hash: 'sha256:aaa',
			dismissed_hash: 'sha256:aaa',
		};
		expect(state.hasPendingSkillUpdate).toBe(false);

		// A newer bundled skill must resurface even though an older one was dismissed.
		state.skillsStatus = { ...state.skillsStatus, embedded_hash: 'sha256:bbb' };
		expect(state.hasPendingSkillUpdate).toBe(true);
	});

	it('does not refresh status in server mode', async () => {
		mockApi.getSkillsStatus.mockResolvedValue({ targets: [] });
		state.hasDesktop = false;
		await state.refreshSkillsStatus();
		expect(mockApi.getSkillsStatus).not.toHaveBeenCalled();
		expect(state.skillsStatus).toBeNull();
	});

	it('clears the update dot once the AI Agents tab has been seen', async () => {
		const pending = {
			targets: [],
			has_updates: true,
			embedded_hash: 'sha256:bbb',
			dismissed_hash: 'sha256:aaa',
		};
		state.skillsStatus = pending;
		mockApi.dismissSkillUpdate.mockResolvedValue({ status: { ...pending, dismissed_hash: 'sha256:bbb' } });

		await state.acknowledgeSkillUpdate();
		expect(mockApi.dismissSkillUpdate).toHaveBeenCalledTimes(1);
		expect(state.hasPendingSkillUpdate).toBe(false);

		// Nothing pending, nothing to send.
		await state.acknowledgeSkillUpdate();
		expect(mockApi.dismissSkillUpdate).toHaveBeenCalledTimes(1);
	});

	it('leaves the badge off when the status request fails', async () => {
		mockApi.getSkillsStatus.mockRejectedValue(new Error('offline'));
		state.hasDesktop = true;
		await state.refreshSkillsStatus();
		expect(state.skillsStatus).toBeNull();
		expect(state.hasPendingSkillUpdate).toBe(false);
	});

	it('builds preview on demand when Reference is toggled on after starting off', async () => {
		const model = { ...makeModel('lib/lug'), has_preview: true };
		const setReferenceVisibility = vi.fn();
		state.attachViewport(makeViewport({ getShowReference: () => false, setReferenceVisibility }));
		expect(state.showReference).toBe(false);

		mockApi.getModel.mockResolvedValueOnce(makeDetail(model, 20));
		mockApi.renderModel.mockResolvedValueOnce({ ok: true, shapes: { id: '/lug' } });
		await state.selectModel('lib/lug');
		expect(mockApi.renderModel).toHaveBeenLastCalledWith(
			'lib/lug',
			{ width: 20 },
			expect.objectContaining({ preview: false, layout: '' }),
			expect.any(AbortSignal),
		);

		mockApi.renderModel.mockResolvedValueOnce({
			ok: true,
			shapes: { id: '/lug' },
			reference_part_ids: ['/lug/Reference'],
		});
		state.toggleShowReference();
		await vi.waitFor(() => expect(state.referencePartIds).toEqual(['/lug/Reference']));
		expect(state.showReference).toBe(true);
		expect(mockApi.renderModel).toHaveBeenLastCalledWith(
			'lib/lug',
			{ width: 20 },
			expect.objectContaining({ preview: true, layout: '' }),
			expect.any(AbortSignal),
		);

		// Subsequent toggle off/on stays GPU-side with no extra render call.
		state.toggleShowReference();
		await Promise.resolve();
		expect(mockApi.renderModel).toHaveBeenCalledTimes(2);
		expect(setReferenceVisibility).toHaveBeenLastCalledWith(['/lug/Reference'], false);
	});

	it('re-triggers preview render if Reference is toggled back ON while a non-preview render is in flight', async () => {
		const model = { ...makeModel('lib/lug'), has_preview: true };
		state.attachViewport(makeViewport());

		// 1. Initial render WITH preview sets lastRenderedWithPreview = true
		mockApi.getModel.mockResolvedValueOnce(makeDetail(model, 20));
		mockApi.renderModel.mockResolvedValueOnce({
			ok: true,
			shapes: { id: '/lug' },
			reference_part_ids: ['/lug/Ref'],
		});
		await state.selectModel('lib/lug');
		expect(state.referencePartIds).toEqual(['/lug/Ref']);

		// 2. Toggle Reference OFF (GPU hide only; lastRenderedWithPreview is still true)
		state.toggleShowReference();
		expect(state.showReference).toBe(false);

		// 3. Start a param update while Reference is OFF (include_preview=false in flight)
		let resolveInFlight!: (v: unknown) => void;
		mockApi.renderModel.mockImplementationOnce(
			() =>
				new Promise((resolve) => {
					resolveInFlight = resolve;
				}),
		);
		state.updateParam('width', 30, 'immediate');
		expect(state.rendering).toBe(true);

		// 4. While non-preview render is in flight, toggle Reference back ON
		mockApi.renderModel.mockResolvedValueOnce({
			ok: true,
			shapes: { id: '/lug' },
			reference_part_ids: ['/lug/Ref'],
		});
		state.toggleShowReference();
		expect(state.showReference).toBe(true);

		// Resolving the aborted non-preview render must not leave reference missing
		resolveInFlight({ ok: true, shapes: { id: '/lug' } });
		await vi.waitFor(() => expect(state.rendering).toBe(false));
		expect(state.referencePartIds).toEqual(['/lug/Ref']);
		expect(mockApi.renderModel).toHaveBeenLastCalledWith(
			'lib/lug',
			{ width: 30 },
			expect.objectContaining({ preview: true, layout: '' }),
			expect.any(AbortSignal),
		);
	});

	it('clears stale referencePartIds when a render returns ok: false', async () => {
		const model = { ...makeModel('lib/lug'), has_preview: true };
		state.attachViewport(makeViewport());

		mockApi.getModel.mockResolvedValueOnce(makeDetail(model, 20));
		mockApi.renderModel.mockResolvedValueOnce({
			ok: true,
			shapes: { id: '/lug' },
			reference_part_ids: ['/lug/Ref'],
		});
		await state.selectModel('lib/lug');
		expect(state.referencePartIds).toEqual(['/lug/Ref']);

		mockApi.renderModel.mockResolvedValueOnce({ ok: false, error: 'Geometry failed' });
		await state.triggerRender(false, true);
		expect(state.referencePartIds).toEqual([]);
		expect(state.status).toMatchObject({ kind: 'error', error: 'Geometry failed' });
	});

	it('overrides the reference opacity of one model until reset, and resets edges to their defaults', async () => {
		const model = { ...makeModel('lib/lug'), has_preview: true };
		const setReferenceOpacities = vi.fn();
		const renderShapes = vi.fn();
		const setReferenceEdges = vi.fn();
		const setReferenceEdgeOpacity = vi.fn();
		state.attachViewport(
			makeViewport({
				getShowReferenceEdges: () => false,
				getReferenceEdgeOpacity: () => 0.5,
				setReferenceOpacities,
				setReferenceEdges,
				setReferenceEdgeOpacity,
				renderShapes,
			}),
		);

		expect(state.showReferenceEdges).toBe(false);
		expect(state.referenceEdgeOpacity).toBe(0.5);

		mockApi.getModel.mockResolvedValueOnce(makeDetail(model, 20));
		const shapes = {
			id: '/lug',
			parts: [
				{ id: '/lug/Lug', alpha: 1 },
				{ id: '/lug/Bar', alpha: 0.25 },
				{ id: '/lug/Magnet', alpha: 1 },
			],
		};
		const ids = ['/lug/Bar', '/lug/Magnet'];
		mockApi.renderModel.mockResolvedValue({ ok: true, shapes, reference_part_ids: ids });
		await state.selectModel('lib/lug');
		expect(renderShapes).toHaveBeenLastCalledWith('lib/lug', shapes, 'reset', ids, {});
		expect(state.referenceOpacity).toEqual({ min: 0.25, max: 1 });

		state.setReferenceOpacity(0.15);
		expect(state.referenceOpacity).toEqual({ min: 0.15, max: 0.15 });
		const uniform = { '/lug/Bar': 0.15, '/lug/Magnet': 0.15 };
		expect(setReferenceOpacities).toHaveBeenLastCalledWith(uniform);

		// A rebuild keeps the override (including for parts added later), another model does not get it, and coming back finds it again
		const expandedShapes = {
			id: '/lug',
			parts: [...shapes.parts, { id: '/lug/Bolt', alpha: 1 }],
		};
		const expandedIds = [...ids, '/lug/Bolt'];
		mockApi.renderModel.mockResolvedValueOnce({
			ok: true,
			shapes: expandedShapes,
			reference_part_ids: expandedIds,
		});
		await state.triggerRender(false, true);
		expect(renderShapes).toHaveBeenLastCalledWith('lib/lug', expandedShapes, 'keep', expandedIds, {
			'/lug/Bar': 0.15,
			'/lug/Magnet': 0.15,
			'/lug/Bolt': 0.15,
		});
		expect(state.referenceOpacity).toEqual({ min: 0.15, max: 0.15 });

		await state.triggerRender(false, true);
		expect(renderShapes).toHaveBeenLastCalledWith('lib/lug', shapes, 'keep', ids, uniform);
		const other = { ...makeModel('lib/other'), has_preview: true };
		mockApi.getModel.mockResolvedValueOnce(makeDetail(other, 20));
		await state.selectModel('lib/other');
		expect(renderShapes).toHaveBeenLastCalledWith('lib/other', shapes, 'reset', ids, {});
		mockApi.getModel.mockResolvedValueOnce(makeDetail(model, 20));
		await state.selectModel('lib/lug');
		expect(renderShapes).toHaveBeenLastCalledWith('lib/lug', shapes, 'reset', ids, uniform);

		state.setReferenceEdgeOpacity(0.1);
		expect(state.referenceEdgeOpacity).toBe(0.1);
		expect(setReferenceEdgeOpacity).toHaveBeenLastCalledWith(ids, 0.1);

		state.resetReferenceDisplay();
		expect(state.referenceOpacity).toEqual({ min: 0.25, max: 1 });
		expect(state.referenceDisplayCustomized).toBe(false);
		expect(state.referenceEdgeOpacity).toBe(0.2);
		expect(state.showReferenceEdges).toBe(true);
		expect(setReferenceOpacities).toHaveBeenLastCalledWith({ '/lug/Bar': 0.25, '/lug/Magnet': 1 });
		expect(setReferenceEdgeOpacity).toHaveBeenLastCalledWith(ids, 0.2);
		expect(setReferenceEdges).toHaveBeenLastCalledWith(ids, true);

		// One part on its own, on top of the model's opacity for the others
		state.setReferencePartOpacity('/lug/Magnet', 0.601);
		expect(setReferenceOpacities).toHaveBeenLastCalledWith({ '/lug/Magnet': 0.6 });
		expect(state.effectiveReferenceOpacities).toEqual({ '/lug/Bar': 0.25, '/lug/Magnet': 0.6 });
		expect(state.referenceOpacity).toEqual({ min: 0.25, max: 0.6 });
		expect(state.referenceDisplayCustomized).toBe(true);
		await state.triggerRender(false, true);
		expect(renderShapes).toHaveBeenLastCalledWith('lib/lug', shapes, 'keep', ids, { '/lug/Magnet': 0.6 });
		state.resetReferenceDisplay();
		expect(state.referenceDisplayCustomized).toBe(false);
	});
});

describe('StudioState app update badge', () => {
	let state: StudioState;
	const available = {
		current_version: '0.3.0',
		latest_version: '0.4.0',
		update_available: true,
		release_url: 'https://github.com/slidercad/slidercad/releases/tag/v0.4.0',
		is_dev: false,
		dismissed: false,
	};

	beforeEach(() => {
		state = new StudioState();
		mockApi.getAppUpdateStatus.mockReset();
		mockApi.dismissAppUpdate.mockReset();
	});

	it('stays off until a status loads, and for builds that are up to date or dev', () => {
		expect(state.hasPendingAppUpdate).toBe(false);
		state.appUpdate = { ...available, update_available: false, latest_version: '0.3.1' };
		expect(state.hasPendingAppUpdate).toBe(false);
		state.appUpdate = { ...available, update_available: false, is_dev: true };
		expect(state.hasPendingAppUpdate).toBe(false);
	});

	it('turns on for an undismissed release and off once dismissed', () => {
		state.appUpdate = available;
		expect(state.hasPendingAppUpdate).toBe(true);
		state.appUpdate = { ...available, dismissed: true };
		expect(state.hasPendingAppUpdate).toBe(false);
	});

	it('keeps the last status when a background refresh fails', async () => {
		state.appUpdate = available;
		mockApi.getAppUpdateStatus.mockRejectedValue(new Error('offline'));
		await state.refreshAppUpdate();
		expect(mockApi.getAppUpdateStatus).toHaveBeenCalledWith('auto');
		expect(state.appUpdate).toEqual(available);
	});

	it('forces a manual check and reports its failure', async () => {
		mockApi.getAppUpdateStatus.mockResolvedValueOnce(available);
		await expect(state.checkForAppUpdate()).resolves.toEqual(available);
		expect(mockApi.getAppUpdateStatus).toHaveBeenCalledWith('now');
		expect(state.hasPendingAppUpdate).toBe(true);

		mockApi.getAppUpdateStatus.mockRejectedValueOnce(new Error('rate limited'));
		await expect(state.checkForAppUpdate()).rejects.toThrow('rate limited');
	});

	it('keeps the newer status when an older refresh resolves last', async () => {
		let resolveOlder!: (v: typeof available) => void;
		mockApi.getAppUpdateStatus.mockReturnValueOnce(new Promise((r) => (resolveOlder = r)));
		const older = state.refreshAppUpdate();

		const newer = { ...available, latest_version: '0.5.0' };
		mockApi.getAppUpdateStatus.mockResolvedValueOnce(newer);
		await state.refreshAppUpdate();
		resolveOlder(available);
		await older;
		expect(state.appUpdate).toEqual(newer);
	});

	it('does not let a slow dismissal overwrite a newer refresh', async () => {
		state.appUpdate = available;
		let resolveDismiss!: (v: typeof available) => void;
		mockApi.dismissAppUpdate.mockReturnValueOnce(new Promise((r) => (resolveDismiss = r)));
		const dismissing = state.acknowledgeAppUpdate();

		const newer = { ...available, latest_version: '0.5.0' };
		mockApi.getAppUpdateStatus.mockResolvedValueOnce(newer);
		await state.refreshAppUpdate();
		resolveDismiss({ ...available, dismissed: true });
		await dismissing;
		expect(state.appUpdate).toEqual(newer);
	});

	it('acknowledges the pending release by version', async () => {
		state.appUpdate = available;
		mockApi.dismissAppUpdate.mockResolvedValue({ ...available, dismissed: true });
		await state.acknowledgeAppUpdate();
		expect(mockApi.dismissAppUpdate).toHaveBeenCalledWith('0.4.0');
		expect(state.hasPendingAppUpdate).toBe(false);

		// Nothing pending: no request.
		await state.acknowledgeAppUpdate();
		expect(mockApi.dismissAppUpdate).toHaveBeenCalledTimes(1);
	});
});

describe('StudioState unreadable settings', () => {
	const configResponse = {
		config: { libraries: [], python_path: '', theme: 'slider-dark' },
		resolved_python: '',
		has_desktop: true,
		worker_running: false,
		worker_error: '',
	};

	it('keeps the problem until dismissed, though the server forgets it at the next save', async () => {
		const state = new StudioState();
		mockApi.getConfig.mockResolvedValue({
			...configResponse,
			config_error: 'unexpected end of JSON input',
			corrupt_backup_path: '/c/config.json.corrupt.1',
		});
		await state.loadConfig();
		const problem = { error: 'unexpected end of JSON input', backupPath: '/c/config.json.corrupt.1' };
		expect(state.configProblem).toEqual(problem);

		mockApi.getConfig.mockResolvedValue(configResponse);
		await state.loadConfig();
		expect(state.configProblem).toEqual(problem);
	});

	it('reports nothing when settings load', async () => {
		const state = new StudioState();
		mockApi.getConfig.mockResolvedValue(configResponse);
		await state.loadConfig();
		expect(state.configProblem).toBeNull();
	});
});

describe('StudioState library updates', () => {
	let state: StudioState;
	const sha2 = '2'.repeat(40);
	const tracked = {
		id: 'models',
		source: 'github.com/slidercad/models',
		is_git_repo: false,
		updatable: true,
		adoptable: false,
		update_available: true,
		latest_commit: sha2,
		locally_modified: false,
		missing_requires: [],
	};

	beforeEach(() => {
		state = new StudioState();
		for (const fn of [
			mockApi.getLibrariesStatus,
			mockApi.adoptLibrary,
			mockApi.updateLibrary,
			mockApi.installLibrarySource,
			mockApi.getConfig,
		]) {
			fn.mockReset();
		}
		mockApi.getConfig.mockResolvedValue({
			config: { libraries: [], python_path: '', theme: 'slider-dark' },
			resolved_python: '',
			has_desktop: true,
			worker_running: false,
			worker_error: '',
		});
	});

	it('indexes statuses and raises the update dot', async () => {
		mockApi.getLibrariesStatus.mockResolvedValue({ libraries: [tracked], check_error: 'me/lib: offline' });
		await state.refreshLibraryStatus();
		expect(mockApi.getLibrariesStatus).toHaveBeenCalledWith(undefined);
		expect(state.libraryStatuses.models.latest_commit).toBe(sha2);
		expect(state.hasLibraryUpdates).toBe(true);
		expect(state.hasMissingRequires).toBe(false);
		expect(state.libraryCheckError).toBe('me/lib: offline');
	});

	it('swallows background failures but reports a manual check', async () => {
		mockApi.getLibrariesStatus.mockRejectedValue(new Error('offline'));
		await expect(state.refreshLibraryStatus()).resolves.toBeUndefined();
		await expect(state.refreshLibraryStatus('now')).rejects.toThrow('offline');
	});

	it('re-reads config and status after an update', async () => {
		mockApi.updateLibrary.mockResolvedValue({ ok: true, backup_path: '' });
		mockApi.getLibrariesStatus.mockResolvedValue({ libraries: [{ ...tracked, update_available: false }] });
		await state.updateLibrary('models', { commit: sha2 });
		expect(mockApi.updateLibrary).toHaveBeenCalledWith('models', { commit: sha2 });
		expect(mockApi.getConfig).toHaveBeenCalled();
		expect(state.hasLibraryUpdates).toBe(false);
	});

	it('applies the config and statuses an install returns', async () => {
		const installed = {
			id: 'slidercad-models',
			name: 'SliderCAD Models',
			path: '/w/slidercad-models',
			read_only: true,
		};
		const needsIt = { ...tracked, id: 'mine', missing_requires: [] };
		mockApi.installLibrarySource.mockResolvedValue({
			ok: true,
			library: installed,
			config: {
				config: { libraries: [installed], python_path: '', theme: 'slider-dark' },
				resolved_python: '',
				has_desktop: true,
				worker_running: false,
				worker_error: '',
			},
			statuses: [needsIt, { ...tracked, id: 'slidercad-models', update_available: false }],
		});
		state.libraryStatuses = {
			mine: { ...needsIt, missing_requires: [{ alias: 'm', id: 'slidercad_models', source: tracked.source! }] },
		};
		expect(state.hasMissingRequires).toBe(true);

		const resp = await state.installLibrary({ source: 'github.com/slidercad/models', commit: sha2 });
		expect(mockApi.installLibrarySource).toHaveBeenCalledWith({
			source: 'github.com/slidercad/models',
			commit: sha2,
		});
		expect(resp.library).toEqual(installed);
		expect(state.config.libraries).toEqual([installed]);
		expect(state.hasMissingRequires).toBe(false);
		expect(Object.keys(state.libraryStatuses).sort()).toEqual(['mine', 'slidercad-models']);
	});

	it('a manual check records where matching untracked libraries came from', async () => {
		const untracked = { ...tracked, updatable: false, adoptable: true, update_available: false };
		mockApi.getLibrariesStatus.mockResolvedValue({
			libraries: [
				{ ...untracked, id: 'same' },
				{ ...untracked, id: 'edited' },
				{ ...untracked, id: 'unchecked', latest_commit: undefined },
			],
		});
		mockApi.adoptLibrary.mockImplementation(async (id: string) => {
			if (id === 'edited') throw new ApiRequestError('differs', 409, 'library_modified');
			return { ok: true };
		});
		await state.checkLibraryUpdates();
		expect(mockApi.getLibrariesStatus).toHaveBeenCalledWith('now');
		expect(mockApi.adoptLibrary.mock.calls.map((c) => c[0])).toEqual(['same', 'edited']);
	});

	it('a manual check reports adopt failures other than a mismatch', async () => {
		mockApi.getLibrariesStatus.mockResolvedValue({
			libraries: [{ ...tracked, updatable: false, adoptable: true }],
		});
		mockApi.adoptLibrary.mockRejectedValue(new Error('offline'));
		await expect(state.checkLibraryUpdates()).rejects.toThrow('offline');
	});

	it('leaves state alone when a change is refused', async () => {
		mockApi.adoptLibrary.mockRejectedValue(new Error('library_modified'));
		await expect(state.adoptLibrary('models', sha2)).rejects.toThrow('library_modified');
		expect(mockApi.getConfig).not.toHaveBeenCalled();
	});

	it('raises the update dot only for libraries SliderCAD can update', async () => {
		mockApi.getLibrariesStatus.mockResolvedValue({
			libraries: [{ ...tracked, updatable: false, update_available: true }],
		});
		await state.refreshLibraryStatus();
		expect(state.hasLibraryUpdates).toBe(false);
	});

	it('keeps the newer library status when an older request resolves last', async () => {
		let resolveOlder!: (v: unknown) => void;
		mockApi.getLibrariesStatus.mockReturnValueOnce(new Promise((r) => (resolveOlder = r)));
		const older = state.refreshLibraryStatus();

		mockApi.getLibrariesStatus.mockResolvedValueOnce({ libraries: [{ ...tracked, update_available: false }] });
		await state.refreshLibraryStatus();
		resolveOlder({ libraries: [tracked] });
		await older;
		expect(state.libraryStatuses.models.update_available).toBe(false);
	});

	it('refreshes statuses and drops removed libraries when config is saved', async () => {
		state.libraryStatuses = { models: tracked, gone: { ...tracked, id: 'gone' } };
		mockApi.getLibrariesStatus.mockResolvedValue({ libraries: [tracked] });
		vi.spyOn(state, 'refreshModels').mockResolvedValue();
		const resp = {
			config: {
				libraries: [{ id: 'models', name: 'Models', path: '/m' }],
				python_path: '',
				theme: 'slider-dark',
			},
			resolved_python: '',
			has_desktop: true,
			worker_running: true,
			worker_error: '',
		};
		await state.applySavedConfig(resp as never);
		expect(Object.keys(state.libraryStatuses)).toEqual(['models']);
		expect(mockApi.getLibrariesStatus).toHaveBeenCalledTimes(1);
	});

	it('refreshes statuses when onboarding finishes', async () => {
		mockApi.getLibrariesStatus.mockResolvedValue({ libraries: [tracked] });
		mockApi.getAppUpdateStatus.mockResolvedValue({});
		vi.spyOn(state, 'refreshModels').mockResolvedValue();
		const resp = {
			config: {
				libraries: [{ id: 'models', name: 'Models', path: '/m' }],
				python_path: '',
				theme: 'slider-dark',
			},
			resolved_python: '',
			has_desktop: true,
			worker_running: true,
			worker_error: '',
		};
		await state.finishOnboarding(resp as never);
		expect(state.libraryStatuses.models).toBeDefined();
	});

	it('asks for library status only after models have loaded at startup', async () => {
		const order: string[] = [];
		mockApi.getConfig.mockResolvedValue({
			config: {
				libraries: [{ id: 'models', name: 'Models', path: '/m' }],
				python_path: '',
				theme: 'slider-dark',
			},
			resolved_python: '',
			has_desktop: false,
			worker_running: true,
			worker_error: '',
		});
		mockApi.getAppUpdateStatus.mockResolvedValue({});
		vi.spyOn(state, 'refreshModels').mockImplementation(async () => {
			await Promise.resolve();
			order.push('models');
		});
		vi.spyOn(state, 'refreshLibraryStatus').mockImplementation(async () => {
			order.push('status');
		});
		await state.init();
		expect(order).toEqual(['models', 'status']);
	});

	it('opens Manage Libraries on a row', () => {
		state.openManageLibraries('models');
		expect(state.librariesOpen).toBe(true);
		expect(state.librariesFocusId).toBe('models');
	});
});

describe('StudioState read-only libraries', () => {
	it('tracks which libraries and active model are read-only', () => {
		const state = new StudioState();
		state.config = {
			libraries: [
				{ id: 'mine', name: 'My Models', path: '/mine' },
				{ id: 'official', name: 'SliderCAD Models', path: '/official', read_only: true },
			],
			python_path: '',
			export_dir: '/exports',
			theme: 'dark',
		};
		expect(state.writableLibraries.map((l) => l.id)).toEqual(['mine']);
		expect(state.readOnlyLibraryIds.has('official')).toBe(true);

		state.activeModel = makeModel('official/bin');
		expect(state.activeLibraryReadOnly).toBe(true);
		state.activeModel = makeModel('mine/clip');
		expect(state.activeLibraryReadOnly).toBe(false);
	});

	it('clearActiveModel closes all model-scoped modals', () => {
		const state = new StudioState();
		state.createPresetModalOpen = true;
		state.updatePresetModalOpen = true;
		state.managePresetsModalOpen = true;
		state.updateSourceModalOpen = true;
		state.presetDetailsModalOpen = true;
		state.presetActionTarget = { modelId: 'lib/box', key: 'base', action: 'delete' };
		state.exportModalOpen = true;

		state.clearActiveModel();

		expect(state.presetActionTarget).toBeNull();

		expect(state.createPresetModalOpen).toBe(false);
		expect(state.updatePresetModalOpen).toBe(false);
		expect(state.managePresetsModalOpen).toBe(false);
		expect(state.updateSourceModalOpen).toBe(false);
		expect(state.presetDetailsModalOpen).toBe(false);
		expect(state.exportModalOpen).toBe(false);
	});
});

describe('StudioState read-only library notices', () => {
	let state: StudioState;
	const event = (files: ReadOnlyLibraryChange['files']): ReadOnlyLibraryChange => ({
		library_id: 'official',
		library_name: 'SliderCAD Models',
		files,
		total: files.length,
	});

	beforeEach(() => {
		vi.clearAllMocks();
		state = new StudioState();
		state.config = {
			libraries: [
				{ id: 'official', name: 'SliderCAD Models', path: '/official', read_only: true },
				{ id: 'mine', name: 'My Models', path: '/mine' },
			],
			python_path: '',
			export_dir: '/exports',
			theme: 'dark',
		};
		vi.spyOn(state, 'refreshModels').mockResolvedValue();
	});

	it('keeps one notice per library, growing as more files arrive', () => {
		state.noteReadOnlyChange(event([{ path: 'a.py', change: 'added' }]));
		state.noteReadOnlyChange(event([{ path: 'b.py', change: 'added' }]));
		expect(state.readOnlyNotices).toHaveLength(1);
		expect(state.readOnlyNotices[0].files.map((f) => f.path)).toEqual(['a.py', 'b.py']);
	});

	it('does not show a library again this session once it was dismissed', () => {
		state.noteReadOnlyChange(event([{ path: 'a.py', change: 'added' }]));
		state.dismissReadOnlyNotice('official');
		expect(state.readOnlyNotices).toEqual([]);
		state.noteReadOnlyChange(event([{ path: 'b.py', change: 'added' }]));
		expect(state.readOnlyNotices).toEqual([]);
	});

	it('moves only the added Python files into the first writable library, then stays quiet', async () => {
		mockApi.transferLibraryFiles.mockResolvedValue({ ok: true, files: ['clip.py'] });
		state.noteReadOnlyChange(
			event([
				{ path: 'clip.py', change: 'added' },
				{ path: 'box/box.py', change: 'modified' },
			]),
		);
		await state.moveReadOnlyFiles(state.readOnlyNotices[0]);
		expect(mockApi.transferLibraryFiles).toHaveBeenCalledWith('official', {
			paths: ['clip.py'],
			to_library_id: 'mine',
			delete_source: true,
		});
		expect(state.refreshModels).toHaveBeenCalled();
		state.noteReadOnlyChange(event([{ path: 'later.py', change: 'added' }]));
		expect(state.readOnlyNotices[0].files.map((f) => f.path)).toEqual(['clip.py', 'box/box.py']);
	});

	it('keeps the notice and the library open to new notices when a move is refused', async () => {
		mockApi.transferLibraryFiles.mockRejectedValue(new Error('already exists'));
		state.noteReadOnlyChange(event([{ path: 'clip.py', change: 'added' }]));
		await expect(state.moveReadOnlyFiles(state.readOnlyNotices[0])).rejects.toThrow('already exists');
		state.noteReadOnlyChange(event([{ path: 'b.py', change: 'added' }]));
		expect(state.readOnlyNotices[0].files).toHaveLength(2);
	});

	it('refuses to move when no library is writable', async () => {
		state.config = {
			...state.config,
			libraries: [{ id: 'official', name: 'Models', path: '/o', read_only: true }],
		};
		state.noteReadOnlyChange(event([{ path: 'clip.py', change: 'added' }]));
		await expect(state.moveReadOnlyFiles(state.readOnlyNotices[0])).rejects.toThrow('nothing to move');
		expect(mockApi.transferLibraryFiles).not.toHaveBeenCalled();
	});

	it('unlocks the library by saving the library list without its lock, then closes the notice', async () => {
		mockApi.saveConfig.mockResolvedValue({
			config: { libraries: [], python_path: '', theme: 'dark' },
			resolved_python: '',
			has_desktop: true,
			worker_running: true,
			worker_error: '',
		});
		mockApi.getLibrariesStatus.mockResolvedValue({ libraries: [] });
		state.noteReadOnlyChange(event([{ path: 'clip.py', change: 'added' }]));
		await state.unlockLibrary('official');
		const [libraries] = mockApi.saveConfig.mock.calls[0];
		expect(libraries).toEqual([
			{ id: 'official', name: 'SliderCAD Models', path: '/official', read_only: false },
			{ id: 'mine', name: 'My Models', path: '/mine', read_only: false },
		]);
		expect(state.readOnlyNotices).toEqual([]);
	});
});

describe('StudioState tags & browse mode', () => {
	let state: StudioState;

	beforeEach(() => {
		localStorage.clear();
		state = new StudioState();
		mockApi.getModel.mockReset();
		mockApi.renderModel.mockReset();
		mockApi.createPreset.mockReset();
		mockApi.updatePreset.mockReset();
		mockApi.revertPreset.mockReset();
		mockApi.renamePreset.mockReset();
		mockApi.deletePreset.mockReset();
		mockApi.renderModel.mockResolvedValue({ ok: true, shapes: { id: '/box' } });
	});

	it('selectModel(modelId, initialPresetKey) opens or switches directly to that preset', async () => {
		const model = makeModel('lib/box');
		const detail = makeDetail(model, 10);
		detail.presets = [
			...(detail.presets ?? []),
			{
				key: 'wide',
				label: 'Wide',
				description: '',
				source: 'user',
				params: { width: 42 },
				resolved_params: { width: 42 },
			},
		];
		mockApi.getModel.mockResolvedValueOnce(detail);

		await state.selectModel('lib/box', 'wide');
		expect(state.activeModelId).toBe('lib/box');
		expect(state.selectedPresetKey).toBe('wide');
		expect(state.params.width).toBe(42);

		// Calling selectModel on already-active model switches preset without re-fetching
		await state.selectModel('lib/box', 'base');
		expect(mockApi.getModel).toHaveBeenCalledTimes(1);
		expect(state.selectedPresetKey).toBe('base');
		expect(state.params.width).toBe(10);
	});

	it('syncs model.presets summaries after createPreset, renamePreset, and deletePreset', async () => {
		const model = makeModel('lib/box');
		state.models = [model];
		mockApi.getModel.mockResolvedValueOnce(makeDetail(model, 10));
		await state.selectModel('lib/box');

		mockApi.createPreset.mockResolvedValueOnce({
			ok: true,
			selected_key: 'compact',
			presets: [
				{ key: 'base', label: 'Base', description: '', source: 'base', params: { size: 10 } },
				{
					key: 'compact',
					label: 'Compact',
					description: 'Small',
					source: 'user',
					tags: ['Desk'],
					params: { size: 8 },
				},
			],
		});
		await state.createPreset('Compact', 'Small', 'user', ['Desk']);
		expect(mockApi.createPreset).toHaveBeenCalledWith('lib/box', expect.objectContaining({ tags: ['Desk'] }));
		expect(state.models[0].presets).toEqual([
			{ key: 'base', label: 'Base', source: 'base' },
			{ key: 'compact', label: 'Compact', description: 'Small', source: 'user', tags: ['Desk'] },
		]);

		mockApi.renamePreset.mockResolvedValueOnce({
			ok: true,
			key: 'mini',
			presets: [
				{ key: 'base', label: 'Base', description: '', source: 'base', params: { size: 10 } },
				{
					key: 'mini',
					label: 'Mini',
					description: 'Tiny',
					source: 'user',
					tags: ['Travel'],
					params: { size: 8 },
				},
			],
		});
		await state.renamePreset('compact', 'user', 'Mini', 'Tiny', ['Travel']);
		expect(mockApi.renamePreset).toHaveBeenCalledWith('lib/box', 'compact', {
			scope: 'user',
			label: 'Mini',
			description: 'Tiny',
			tags: ['Travel'],
		});
		expect(state.models[0].presets).toEqual([
			{ key: 'base', label: 'Base', source: 'base' },
			{ key: 'mini', label: 'Mini', description: 'Tiny', source: 'user', tags: ['Travel'] },
		]);

		mockApi.deletePreset.mockResolvedValueOnce({
			ok: true,
			presets: [{ key: 'base', label: 'Base', description: '', source: 'base', params: { size: 10 } }],
			preferred_key: '',
		});
		await state.deletePreset('mini', 'user');
		expect(state.models[0].presets).toEqual([]);
	});

	describe('Save on the selected preset', () => {
		const library: Preset = {
			key: 'wide',
			label: 'Wide',
			description: '',
			source: 'library',
			params: { width: 20 },
			resolved_params: { width: 20 },
		};

		async function openWith(libraryReadOnly: boolean, preset: Preset) {
			state.config = {
				...state.config,
				libraries: [{ id: 'lib', name: 'Lib', path: '/lib', read_only: libraryReadOnly }],
			};
			const model = makeModel('lib/box');
			state.models = [model];
			const detail = makeDetail(model, 10);
			mockApi.getModel.mockResolvedValueOnce({ ...detail, presets: [...detail.presets!, preset] });
			await state.selectModel('lib/box', preset.key);
			state.params = { ...state.params, width: 25 };
		}

		it('asks where a library preset in an editable library goes', async () => {
			await openWith(false, library);
			await state.saveSelectedPreset();
			expect(state.updatePresetModalOpen).toBe(true);
			expect(mockApi.updatePreset).not.toHaveBeenCalled();
		});

		it('asks before a first change to a read-only library preset', async () => {
			await openWith(true, library);
			await state.saveSelectedPreset();
			expect(state.updatePresetModalOpen).toBe(true);
		});

		it('updates the user preset over a read-only library preset at once', async () => {
			await openWith(true, { ...library, user_layer: { params: { width: 22 } } });
			mockApi.updatePreset.mockResolvedValueOnce({ ok: true, selected_key: 'wide', presets: state.presets });
			await state.saveSelectedPreset();
			expect(state.updatePresetModalOpen).toBe(false);
			expect(mockApi.updatePreset).toHaveBeenCalledWith(
				'lib/box',
				'wide',
				expect.objectContaining({ scope: 'user', params: { width: 25 } }),
			);
		});

		it('keeps the base preset out of the library and says why', async () => {
			await openWith(false, library);
			await state.selectPreset('base');
			state.params = { ...state.params, width: 25 };
			const base = state.selectedPreset;
			expect(state.presetUpdateScopes(base)).toEqual(['user']);
			expect(state.libraryUpdateBlocked(base)).toMatch(/model's code/);
			await state.saveSelectedPreset();
			expect(state.updatePresetModalOpen).toBe(true);
		});

		it('moves a preset of the user own into the library, only where the library can take it', async () => {
			const mine: Preset = { ...library, key: 'mine', label: 'Mine', source: 'user' };
			await openWith(false, mine);
			expect(state.canMoveToLibrary(state.activeModel!, mine)).toBe(true);
			expect(state.canMoveToLibrary(state.activeModel!, library)).toBe(false);
			mockApi.movePresetToLibrary.mockResolvedValueOnce({
				ok: true,
				selected_key: 'mine',
				presets: [...state.presets.filter((p) => p.key !== 'mine'), { ...mine, source: 'library' }],
			});
			await state.movePresetToLibrary('mine');
			expect(mockApi.movePresetToLibrary).toHaveBeenCalledWith('lib/box', 'mine', {});
			expect(state.models[0].presets?.find((p) => p.key === 'mine')?.source).toBe('library');

			state.config = { ...state.config, libraries: [{ id: 'lib', name: 'Lib', path: '/lib', read_only: true }] };
			expect(state.canMoveToLibrary(state.activeModel!, mine)).toBe(false);
		});

		it('revert brings back the library values of the selected preset', async () => {
			await openWith(true, { ...library, user_layer: { params: { width: 22 } } });
			mockApi.revertPreset.mockResolvedValueOnce({
				ok: true,
				presets: [
					{ key: 'base', label: 'Base', description: '', source: 'base', params: { width: 10 } },
					library,
				],
			});
			await state.revertPreset('wide');
			expect(state.selectedPresetKey).toBe('wide');
			expect(state.params.width).toBe(20);
			expect(state.models[0].presets?.find((p) => p.key === 'wide')?.user_layer).toBeFalsy();
		});
	});

	it("saveModelTags moves the user's own tags into a writable library and keeps them local in a read-only one", async () => {
		const box = makeModel('lib/box');
		box.library_tags = ['Gridfinity'];
		box.user_tags = ['Mine'];
		state.models = [box];
		expect(state.editableModelTags(box)).toEqual({ tags: ['Gridfinity', 'Mine'], locked: [] });

		mockApi.setModelTags.mockResolvedValue({ ok: true, tags: [], library_tags: [], user_tags: [] });
		await state.saveModelTags('lib/box', ['Gridfinity', 'Mine']);
		expect(mockApi.setModelTags.mock.calls).toEqual([
			['lib/box', ['Gridfinity', 'Mine'], 'library'],
			['lib/box', [], 'user'],
		]);

		mockApi.setModelTags.mockClear();
		state.config = { ...state.config, libraries: [{ id: 'lib', name: 'Lib', path: '/lib', read_only: true }] };
		const locked = { ...box, user_tags: ['Mine'] };
		state.models = [locked];
		expect(state.editableModelTags(locked)).toEqual({ tags: ['Mine'], locked: ['Gridfinity'] });
		await state.saveModelTags('lib/box', ['Mine', 'Desk']);
		expect(mockApi.setModelTags.mock.calls).toEqual([['lib/box', ['Mine', 'Desk'], 'user']]);
	});

	it('updates models, activeModel, and knownTags when setModelTags succeeds', async () => {
		const box = makeModel('lib/box');
		const other = makeModel('lib/tray');
		other.tags = ['Desk'];
		state.models = [box, other];
		state.activeModelId = 'lib/box';
		state.activeModel = box;

		mockApi.setModelTags.mockResolvedValueOnce({
			ok: true,
			tags: ['Gridfinity', 'Storage'],
			library_tags: ['Gridfinity'],
			user_tags: ['Storage'],
		});

		await state.setModelTags('lib/box', ['Storage'], 'user');

		expect(mockApi.setModelTags).toHaveBeenCalledWith('lib/box', ['Storage'], 'user');
		expect(state.models[0]).toMatchObject({
			tags: ['Gridfinity', 'Storage'],
			library_tags: ['Gridfinity'],
			user_tags: ['Storage'],
		});
		expect(state.activeModel).toMatchObject({
			tags: ['Gridfinity', 'Storage'],
			library_tags: ['Gridfinity'],
			user_tags: ['Storage'],
		});
		expect(state.knownTags.map((t) => t.label)).toEqual(['Desk', 'Gridfinity', 'Storage']);

		mockApi.setModelTags.mockResolvedValueOnce({
			ok: false,
			error: 'Cannot write tags',
		});
		await expect(state.setModelTags('lib/box', ['Fail'])).rejects.toThrow('Cannot write tags');
	});

	it('refreshModels syncs tags and preset summaries onto activeModel', async () => {
		const box = makeModel('lib/box');
		state.config = {
			...state.config,
			libraries: [{ id: 'lib', name: 'Lib', path: '/lib' }],
		};
		state.models = [box];
		state.activeModelId = 'lib/box';
		state.activeModel = box;

		const updatedBox: ModelInfo = {
			...box,
			tags: ['Gridfinity', 'Storage'],
			library_tags: ['Gridfinity'],
			user_tags: ['Storage'],
			presets: [{ key: '2x2', label: '2x2', source: 'library', tags: ['Compact'] }],
		};
		mockApi.listModels.mockResolvedValueOnce({
			ok: true,
			models: [updatedBox],
			library_errors: {},
		});

		await state.refreshModels();

		expect(state.activeModel).toMatchObject({
			tags: ['Gridfinity', 'Storage'],
			library_tags: ['Gridfinity'],
			user_tags: ['Storage'],
			presets: [{ key: '2x2', label: '2x2', source: 'library', tags: ['Compact'] }],
		});
	});
});

describe('StudioState preset guards, modals, SSE, and borrowed README', () => {
	let state: StudioState;
	const box = makeModel('lib/box');
	const cap = makeModel('lib/cap');
	const wide: Preset = {
		key: 'wide',
		label: 'Wide',
		description: '',
		source: 'user',
		params: { width: 80 },
		resolved_params: { width: 80 },
	};

	const invokePresetsChanged = (s: StudioState) =>
		(s as unknown as { handlePresetsChanged(path: string): Promise<void> }).handlePresetsChanged(
			'/user/lib/box.json',
		);

	beforeEach(() => {
		vi.clearAllMocks();
		localStorage.clear();
		state = new StudioState();
		state.config = {
			libraries: [{ id: 'lib', name: 'Lib', path: '/lib' }],
			python_path: '/usr/bin/python3',
			export_dir: '/exports',
			theme: 'dark',
		};
		mockApi.renderModel.mockResolvedValue({ ok: true, shapes: { id: '/shape' } });
	});

	afterEach(() => {
		state.destroy();
	});

	it('blocks createPreset, updatePreset, and saveSelectedPreset while modelLoading or mismatched', async () => {
		state.models = [box, cap];
		mockApi.getModel.mockResolvedValueOnce({
			...makeDetail(box, 10),
			presets: [...makeDetail(box, 10).presets!, wide],
		});
		await state.selectModel('lib/box', 'wide');
		state.params = { width: 25 };

		state.modelLoading = true;
		expect(state.activeModelReady).toBe(false);
		expect(await state.createPreset('X', '', 'user', [])).toBe('');
		await state.updatePreset('wide', 'user');
		await state.saveSelectedPreset();
		expect(mockApi.createPreset).not.toHaveBeenCalled();
		expect(mockApi.updatePreset).not.toHaveBeenCalled();

		state.modelLoading = false;
		state.activeModelId = 'lib/cap';
		expect(state.activeModelReady).toBe(false);
		expect(await state.createPreset('X', '', 'user', [])).toBe('');
		await state.updatePreset('wide', 'user');
		await state.saveSelectedPreset();
		expect(mockApi.createPreset).not.toHaveBeenCalled();
		expect(mockApi.updatePreset).not.toHaveBeenCalled();
	});

	it('prevents concurrent saveSelectedPreset calls and avoids clobbering status after switching models', async () => {
		state.models = [box, cap];
		mockApi.getModel
			.mockResolvedValueOnce({ ...makeDetail(box, 10), presets: [...makeDetail(box, 10).presets!, wide] })
			.mockResolvedValueOnce(makeDetail(cap, 30));
		await state.selectModel('lib/box', 'wide');
		state.params = { width: 25 };

		let resolveUpdate!: (v: unknown) => void;
		mockApi.updatePreset.mockImplementationOnce(
			() =>
				new Promise((resolve) => {
					resolveUpdate = resolve;
				}),
		);

		const savePromise = state.saveSelectedPreset();
		expect(state.savingPreset).toBe(true);
		await state.saveSelectedPreset();
		expect(mockApi.updatePreset).toHaveBeenCalledTimes(1);

		await state.selectModel('lib/cap');
		state.status = { kind: 'message', message: 'Cap ready' };

		resolveUpdate({
			ok: true,
			selected_key: 'wide',
			presets: [
				{ key: 'base', label: 'Base', description: '', source: 'base', params: { width: 10 } },
				{ ...wide, params: { width: 25 }, resolved_params: { width: 25 } },
			],
			preset_save_scope: 'user',
		});
		await savePromise;

		expect(state.savingPreset).toBe(false);
		expect(state.config.preset_save_scope).toBe('user');
		expect(state.status).toEqual({ kind: 'message', message: 'Cap ready' });
		expect(state.activeModelId).toBe('lib/cap');
		expect(state.params).toEqual({ width: 30 });
		expect(state.presets.map((p) => p.key)).toEqual(['base']);
		expect(state.models[0].presets?.find((p) => p.key === 'wide')).toBeDefined();
	});

	it('ignores stale active-model mutations for late revert, verify, delete, and rename responses', async () => {
		const libPreset: Preset = {
			key: 'tall',
			label: 'Tall',
			description: '',
			source: 'library',
			user_layer: { params: { width: 55 } },
			params: { width: 50 },
			resolved_params: { width: 55 },
		};
		state.models = [box, cap];
		mockApi.getModel
			.mockResolvedValueOnce({
				...makeDetail(box, 10),
				presets: [...makeDetail(box, 10).presets!, libPreset, wide],
			})
			.mockResolvedValue(makeDetail(cap, 30));

		// Late revertPreset
		await state.selectModel('lib/box', 'tall');
		let resolveRevert!: (v: unknown) => void;
		mockApi.revertPreset.mockImplementationOnce(() => new Promise((r) => (resolveRevert = r)));
		const pRevert = state.revertPreset('tall');
		await state.selectModel('lib/cap');
		resolveRevert({
			ok: true,
			presets: [
				{ key: 'base', label: 'Base', description: '', source: 'base', params: { width: 10 } },
				{ ...libPreset, user_layer: undefined, resolved_params: { width: 50 } },
			],
		});
		await pRevert;
		expect(state.params).toEqual({ width: 30 });
		expect(state.presets.map((p) => p.key)).toEqual(['base']);
		expect(state.models[0].presets?.find((p) => p.key === 'tall')?.user_layer).toBeFalsy();

		// Late updatePresetVerification
		await state.selectModel('lib/box', 'wide');
		let resolveVerify!: (v: unknown) => void;
		mockApi.setPresetVerification.mockImplementationOnce(() => new Promise((r) => (resolveVerify = r)));
		const pVerify = state.updatePresetVerification('wide', 'user', 'verified', 'fits');
		await state.selectModel('lib/cap');
		resolveVerify({
			ok: true,
			presets: [
				{ key: 'base', label: 'Base', description: '', source: 'base', params: { width: 10 } },
				{ ...wide, verification: { status: 'verified', note: 'fits' } },
			],
		});
		await pVerify;
		expect(state.presets.map((p) => p.key)).toEqual(['base']);
		expect(state.models[0].presets?.map((p) => p.key)).toEqual(['base', 'wide']);

		// Late deletePreset
		await state.selectModel('lib/box', 'wide');
		let resolveDelete!: (v: unknown) => void;
		mockApi.deletePreset.mockImplementationOnce(() => new Promise((r) => (resolveDelete = r)));
		const pDelete = state.deletePreset('wide', 'user');
		await state.selectModel('lib/cap');
		resolveDelete({
			ok: true,
			presets: [{ key: 'base', label: 'Base', description: '', source: 'base', params: { width: 10 } }],
			preferred_key: 'base',
		});
		await pDelete;
		expect(state.presets.map((p) => p.key)).toEqual(['base']);
		expect(state.selectedPresetKey).toBe('base');
		expect(state.preferredKey).toBe('');
		expect(state.models[0].preferred_preset).toBe('base');
		expect(state.models[0].presets).toEqual([]);

		// Late renamePreset
		await state.selectModel('lib/box', 'wide');
		let resolveRename!: (v: unknown) => void;
		mockApi.renamePreset.mockImplementationOnce(() => new Promise((r) => (resolveRename = r)));
		const pRename = state.renamePreset('wide', 'user', 'Extra Wide', 'Updated');
		await state.selectModel('lib/cap');
		resolveRename({
			ok: true,
			key: 'extra_wide',
			preferred_key: 'extra_wide',
			presets: [
				{ key: 'base', label: 'Base', description: '', source: 'base', params: { width: 10 } },
				{ ...wide, key: 'extra_wide', label: 'Extra Wide', description: 'Updated' },
			],
		});
		expect(await pRename).toBe('extra_wide');
		expect(state.selectedPresetKey).toBe('base');
		expect(state.preferredKey).toBe('');
		expect(state.models[0].preferred_preset).toBe('extra_wide');
		expect(state.models[0].presets?.find((p) => p.key === 'extra_wide')?.label).toBe('Extra Wide');
	});

	it('closes model modals when switching models or when loadModel fails', async () => {
		const openAll = () => {
			state.createPresetModalOpen = true;
			state.updatePresetModalOpen = true;
			state.presetDetailsModalOpen = true;
			state.presetDetailsKey = 'wide';
			state.managePresetsModalOpen = true;
			state.updateSourceModalOpen = true;
			state.exportModalOpen = true;
			state.presetActionTarget = { modelId: 'lib/box', key: 'wide', action: 'delete' };
		};
		const expectClosed = () => {
			expect(state.createPresetModalOpen).toBe(false);
			expect(state.updatePresetModalOpen).toBe(false);
			expect(state.presetDetailsModalOpen).toBe(false);
			expect(state.presetDetailsKey).toBeNull();
			expect(state.managePresetsModalOpen).toBe(false);
			expect(state.updateSourceModalOpen).toBe(false);
			expect(state.exportModalOpen).toBe(false);
			expect(state.presetActionTarget).toBeNull();
		};

		mockApi.getModel.mockResolvedValueOnce(makeDetail(box, 10));
		await state.selectModel('lib/box');

		// !resp.ok on same model
		openAll();
		mockApi.getModel.mockResolvedValueOnce({ ok: false, error: 'boom' });
		await state.selectModel('lib/box');
		expectClosed();

		// parse_error on same model
		openAll();
		mockApi.getModel.mockResolvedValueOnce({ ok: true, model: { ...box, parse_error: 'SyntaxError' } });
		await state.selectModel('lib/box');
		expectClosed();

		// rejected fetch on same model
		openAll();
		mockApi.getModel.mockRejectedValueOnce(new Error('network error'));
		await state.selectModel('lib/box');
		expectClosed();

		// switching to a different model closes modals immediately
		openAll();
		mockApi.getModel.mockResolvedValueOnce(makeDetail(cap, 20));
		await state.selectModel('lib/cap');
		expectClosed();
	});

	it('handlePresetsChanged syncs summaries, component presets, preferred key, and handles vanished active preset', async () => {
		const modelWithComp = makeModel('lib/box');
		const detail: ModelDetailResponse = {
			ok: true,
			model: modelWithComp,
			layouts: [],
			fields: [
				{
					name: 'tab',
					path: 'tab',
					label: 'Tab',
					type: 'group',
					component_id: 'lib/components/tab',
					default: { length: 6 },
					description: '',
					children: [
						{
							name: 'length',
							path: 'tab.length',
							label: 'Length',
							type: 'float',
							default: 6,
							description: '',
						},
					],
				},
			],
			defaults: { tab: { length: 6 } },
			components: {
				'lib/components/tab': {
					id: 'lib/components/tab',
					name: 'Tab',
					library_id: 'lib',
					defaults: { length: 6 },
					presets: [{ key: 'base', label: 'Base', description: '', source: 'base', params: {} }],
				},
			},
			presets: [
				{ key: 'base', label: 'Base', description: '', source: 'base', params: {} },
				{
					key: 'tabbed',
					label: 'Tabbed',
					description: '',
					source: 'library',
					component_presets: { tab: 'short' },
					params: {},
					resolved_params: { tab: { length: 8 } },
				},
			],
			preferred_key: 'tabbed',
		};
		state.models = [modelWithComp];
		mockApi.listModels.mockImplementation(async () => ({ ok: true, models: state.models }));
		mockApi.getModel.mockResolvedValueOnce(detail);
		await state.selectModel('lib/box', 'tabbed');
		expect(state.selectedComponentPresets).toEqual({ tab: 'short' });

		// Component preset updated via user_layer while clean
		mockApi.getPresets.mockResolvedValueOnce({
			ok: true,
			components: detail.components,
			preferred_key: 'tabbed',
			presets: [
				{ key: 'base', label: 'Base', description: '', source: 'base', params: {} },
				{
					key: 'tabbed',
					label: 'Tabbed',
					description: 'Updated',
					source: 'library',
					component_presets: { tab: 'short' },
					user_layer: { component_presets: { tab: 'long' } },
					params: {},
					resolved_params: { tab: { length: 12 } },
				},
			],
		});
		await invokePresetsChanged(state);
		expect(state.selectedComponentPresets).toEqual({ tab: 'long' });
		expect(state.params).toEqual({ tab: { length: 12 } });
		expect(state.models[0].presets?.find((p) => p.key === 'tabbed')).toMatchObject({
			description: 'Updated',
			user_layer: true,
		});

		// Active preset vanishes while clean -> falls back to base and refreshes summaries
		mockApi.getPresets.mockResolvedValueOnce({
			ok: true,
			components: detail.components,
			preferred_key: '',
			presets: [{ key: 'base', label: 'Base', description: '', source: 'base', params: {} }],
		});
		await invokePresetsChanged(state);
		expect(state.selectedPresetKey).toBe('base');
		expect(state.selectedComponentPresets).toEqual({ tab: 'base' });
		expect(state.params).toEqual({ tab: { length: 6 } });
		expect(state.preferredKey).toBe('');
		expect(state.models[0].preferred_preset).toBe('');
		expect(state.models[0].presets).toEqual([]);
	});

	it("switches an optional component on with the model's params, or with the preset picked for it", async () => {
		const model = makeModel('lib/box');
		mockApi.getModel.mockResolvedValueOnce({
			ok: true,
			model,
			fields: [
				{
					name: 'tab',
					path: 'tab',
					label: 'Tab',
					type: 'group',
					nullable: true,
					component_id: 'lib/tab',
					component_preset: 'heavy',
					default: null,
					group_defaults: { length: 25, width: 6 },
					description: '',
					children: [],
				},
			],
			defaults: { tab: null },
			components: {
				'lib/tab': {
					id: 'lib/tab',
					name: 'Tab',
					library_id: 'lib',
					defaults: { length: 10, width: 4 },
					presets: [
						{ key: 'base', label: 'Base', description: '', source: 'base', params: {} },
						{
							key: 'heavy',
							label: 'Heavy',
							description: '',
							source: 'library',
							params: {},
							resolved_params: { length: 18, width: 6 },
						},
					],
				},
			},
			layouts: [],
			presets: [{ key: 'base', label: 'Base', description: '', source: 'base', params: {} }],
			preferred_key: '',
		} satisfies ModelDetailResponse);
		await state.selectModel('lib/box');
		const tab = state.fields[0];
		expect(state.selectedComponentPresets).toEqual({ tab: 'heavy' });

		state.toggleNullableGroup('tab', tab, true);
		expect(state.params).toEqual({ tab: { length: 25, width: 6 } });
		expect(state.paramsModified).toBe(true);

		// Off again, and switched on for the first time with another preset picked.
		state.selectPreset('base');
		expect(state.params).toEqual({ tab: null });
		state.selectedComponentPresets = { tab: 'base' };
		state.toggleNullableGroup('tab', tab, true);
		expect(state.params).toEqual({ tab: { length: 10, width: 4 } });
	});

	it("lists another model's new presets when they change on disk", async () => {
		const withPreset = { ...cap, presets: [{ key: 'wide', label: 'Wide', source: 'user' }] };
		state.models = [box, cap];
		mockApi.listModels.mockResolvedValue({ ok: true, models: [box, withPreset] });
		await invokePresetsChanged(state);
		expect(state.models[1].presets).toEqual(withPreset.presets);
	});

	it('reports what is on screen: the model, then its preset and values once it has loaded', async () => {
		expect(state.openModelReport).toEqual({ model: '' });

		let load!: (detail: ModelDetailResponse) => void;
		mockApi.getModel.mockReturnValueOnce(new Promise((resolve) => (load = resolve)));
		const opened = state.selectModel('lib/box', 'wide');
		expect(state.openModelReport).toEqual({ model: 'lib/box' });
		load({ ...makeDetail(box, 10), presets: [wide] });
		await opened;
		state.updateParam('width', 81, 'preview');
		expect(state.openModelReport).toEqual({
			model: 'lib/box',
			preset: 'wide',
			params: { width: 81 },
			component_presets: {},
		});

		// The values left over from the last model are not this one's.
		mockApi.getModel.mockResolvedValueOnce({ ok: true, model: { ...cap, parse_error: 'SyntaxError' } });
		await state.selectModel('lib/cap');
		expect(state.openModelReport).toMatchObject({
			model: 'lib/cap',
			error: { stage: 'load', message: 'SyntaxError' },
		});
		expect(state.openModelReport).not.toHaveProperty('params');
	});

	it('reports a failed build or reference only for the values on screen', async () => {
		mockApi.getModel.mockResolvedValueOnce(makeDetail(box, 10));
		mockApi.renderModel.mockResolvedValueOnce({ ok: false, error: 'boom', summary: 'Too big.', traceback: 'T' });
		await state.selectModel('lib/box');
		const failed = { stage: 'build', message: 'boom', summary: 'Too big.', traceback: 'T' };
		expect(state.openModelReport.error).toEqual(failed);

		// A slider still being dragged shows values that nothing has built.
		state.updateParam('width', 20, 'preview');
		expect(state.openModelReport.error).toBeUndefined();

		let build!: (resp: RenderResponse) => void;
		mockApi.renderModel.mockReturnValueOnce(new Promise((resolve) => (build = resolve)));
		const built = state.triggerRender(false);
		expect(state.openModelReport.error).toBeUndefined();
		build({ ok: true, preview_warning: 'Preview failed: no wall', preview_traceback: 'P' });
		await built;
		expect(state.openModelReport.error).toEqual({
			stage: 'reference',
			message: 'Preview failed: no wall',
			traceback: 'P',
		});

		mockApi.renderModel.mockResolvedValueOnce({ ok: true });
		await state.triggerRender(false, true);
		expect(state.openModelReport.error).toBeUndefined();

		// The file can no longer be read, which is not a failed build.
		mockApi.getModel.mockResolvedValueOnce({ ok: false, error: 'No module named x', traceback: 'I' });
		await state.handleFileChanged('/lib/box/box.py');
		expect(state.openModelReport).toMatchObject({
			params: { width: 20 },
			error: { stage: 'load', message: 'No module named x', traceback: 'I' },
		});

		// Another model that is still loading has not failed.
		mockApi.getModel.mockReturnValueOnce(new Promise(() => {}));
		void state.selectModel('lib/cap');
		expect(state.openModelReport).toEqual({ model: 'lib/cap' });
	});

	it('viewModelReadme returns from a borrowed component README to the active model README', async () => {
		resetPanes();
		state.models = [box, cap];
		mockApi.getModel.mockResolvedValueOnce(makeDetail(box, 10));
		await state.selectModel('lib/box');

		state.showReadme('lib/cap');
		expect(state.readmeIsBorrowed).toBe(true);
		expect(state.readmeModel?.id).toBe('lib/cap');

		await state.viewModelReadme('lib/box');
		expect(state.readmeIsBorrowed).toBe(false);
		expect(state.readmeModel?.id).toBe('lib/box');
		expect(workspaceLayout.isOnScreen('readme')).toBe(true);
		expect(state.canGoBack).toBe(true);
	});
	describe('dynamic limits', () => {
		const flush = async () => {
			for (let i = 0; i < 5; i++) await Promise.resolve();
		};

		function dynamicDetail(model: ModelInfo): ModelDetailResponse {
			const detail = makeDetail(model, 50);
			detail.fields = [{ ...detail.fields![0]!, dynamic: ['max'] }];
			return detail;
		}

		async function openDynamicModel() {
			const box = makeModel('lib/box');
			mockApi.getModel.mockResolvedValueOnce(dynamicDetail(box));
			mockApi.renderModel.mockResolvedValue({ ok: true, shapes: { id: '/box' } });
			await state.selectModel('lib/box');
			await flush();
		}

		it('evaluates when a model with dynamic fields opens', async () => {
			mockApi.evaluateDynamic.mockResolvedValue({ ok: true, fields: { width: { max: 9 } } });
			await openDynamicModel();
			expect(mockApi.evaluateDynamic).toHaveBeenCalledTimes(1);
			expect(mockApi.evaluateDynamic.mock.calls[0]!.slice(0, 3)).toEqual(['lib/box', { width: 50 }, {}]);
			expect(state.dynamicState).toEqual({ width: { max: 9 } });
		});

		it('does not evaluate a model without dynamic fields', async () => {
			const box = makeModel('lib/box');
			mockApi.getModel.mockResolvedValueOnce(makeDetail(box, 50));
			mockApi.renderModel.mockResolvedValue({ ok: true, shapes: { id: '/box' } });
			await state.selectModel('lib/box');
			await flush();
			state.updateParam('width', 20, 'preview');
			await flush();
			expect(mockApi.evaluateDynamic).not.toHaveBeenCalled();
		});

		it('evaluates after a preview update and keeps one request in flight', async () => {
			let release: (value: unknown) => void = () => {};
			mockApi.evaluateDynamic.mockResolvedValueOnce({ ok: true, fields: {} });
			await openDynamicModel();
			mockApi.evaluateDynamic.mockReset();
			mockApi.evaluateDynamic.mockImplementationOnce(() => new Promise((resolve) => (release = resolve)));
			mockApi.evaluateDynamic.mockResolvedValueOnce({ ok: true, fields: { width: { max: 3 } } });

			state.updateParam('width', 10, 'preview');
			await flush();
			state.updateParam('width', 11, 'preview');
			state.updateParam('width', 12, 'preview');
			await flush();
			expect(mockApi.evaluateDynamic).toHaveBeenCalledTimes(1);

			release({ ok: true, fields: { width: { max: 5 } } });
			await flush();
			expect(mockApi.evaluateDynamic).toHaveBeenCalledTimes(2);
			expect(mockApi.evaluateDynamic.mock.calls[1]![1]).toEqual({ width: 12 });
			expect(state.dynamicState).toEqual({ width: { max: 3 } });
		});

		it('falls back to static limits when the request fails', async () => {
			const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
			mockApi.evaluateDynamic.mockResolvedValueOnce({ ok: true, fields: { width: { max: 9 } } });
			await openDynamicModel();
			mockApi.evaluateDynamic.mockRejectedValueOnce(new Error('boom'));
			state.updateParam('width', 10, 'preview');
			await flush();
			expect(state.dynamicState).toEqual({});
			expect(warn).toHaveBeenCalled();
			warn.mockRestore();
		});

		it('clears the answers when the model is closed', async () => {
			mockApi.evaluateDynamic.mockResolvedValue({ ok: true, fields: { width: { max: 9 } } });
			await openDynamicModel();
			state.clearActiveModel();
			await flush();
			expect(state.dynamicState).toEqual({});
		});
	});
});

describe('StudioState builds that show their parts first', () => {
	const lug = makeModel('lib/lug', { has_preview: true });
	const part = (name: string, mesh: string, shape?: MeshBuffers): RenderedPart => ({
		id: `/lug/${name}`,
		name,
		mesh,
		...(shape ? { shape } : {}),
	});
	const mesh = { vertices: [0] };
	const render = vi.fn();
	const drawnIds = (call = -1) =>
		(render.mock.calls.slice(call)[0][1] as RenderedShapes).parts!.map(({ id, mesh: key }) => `${id} ${key}`);
	const options = (call = -1) => mockApi.renderModel.mock.calls.slice(call)[0][2] as RenderOptions;
	const parts = (key: string): RenderResponse => ({
		ok: true,
		reference_pending: true,
		has_preview: true,
		shapes: { id: '/lug', parts: [part('Lug', key, mesh)] },
		stages: { parts_ms: 30, reference_ms: 0, layout_ms: 0 },
	});
	const whole = (key: string, reference: string): RenderResponse => ({
		ok: true,
		has_preview: true,
		reference_part_ids: ['/lug/Rail'],
		shapes: { id: '/lug', parts: [part('Lug', key), part('Rail', reference, mesh)] },
		stages: { parts_ms: 0, reference_ms: 900, layout_ms: 0 },
	});
	let state: StudioState;

	beforeEach(async () => {
		vi.clearAllMocks();
		render.mockReturnValue({ ms: 5, kept: 0, drawn: 1 });
		mockApi.getModel.mockResolvedValue(makeDetail(lug, 20));
		state = new StudioState();
		state.config = { ...state.config, libraries: [{ id: 'lib', name: 'Lib', path: '/lib' }] };
		state.attachViewport(makeViewport({ renderShapes: render }));
		mockApi.renderModel.mockResolvedValueOnce(parts('a')).mockResolvedValueOnce(whole('a', 'r1'));
		await state.selectModel(lug.id);
	});

	afterEach(() => {
		state.destroy();
		mockApi.getModel.mockReset();
		mockApi.renderModel.mockReset();
	});

	it('draws the parts, then the reference geometry, and adds up what both took', () => {
		expect(render.mock.calls.map((call) => call[2])).toEqual(['reset', 'settle']);
		expect(drawnIds(0)).toEqual(['/lug/Lug a']);
		expect(drawnIds()).toEqual(['/lug/Lug a', '/lug/Rail r1']);
		expect(options(0)).toMatchObject({ deferReference: true, knownMeshes: [] });
		expect(options()).toMatchObject({ deferReference: false, knownMeshes: ['a'] });
		expect(state.rendering).toBe(false);
		expect(state.status).toMatchObject({ kind: 'ok', timings: { parts: 30, reference: 900, view: 10 } });
	});

	it('keeps the reference geometry on screen while the next is built', async () => {
		let finish!: (build: RenderResponse) => void;
		mockApi.renderModel.mockResolvedValueOnce(parts('b'));
		mockApi.renderModel.mockReturnValueOnce(new Promise((resolve) => (finish = resolve)));
		state.updateParam('width', 30, 'immediate');
		await vi.waitFor(() => expect(state.buildingReference).toBe(true));
		expect(options(-2).knownMeshes).toEqual(['a', 'r1']);
		expect(drawnIds()).toEqual(['/lug/Lug b', '/lug/Rail r1']);
		expect(state.referencePartIds).toEqual(['/lug/Rail']);

		finish(whole('b', 'r2'));
		await vi.waitFor(() => expect(state.rendering).toBe(false));
		expect(drawnIds()).toEqual(['/lug/Lug b', '/lug/Rail r2']);
		expect(render.mock.lastCall![2]).toBe('keep');
	});

	it('drops the reference geometry of an edit that another has replaced', async () => {
		let finish!: (build: RenderResponse) => void;
		mockApi.renderModel.mockResolvedValueOnce(parts('b'));
		mockApi.renderModel.mockReturnValueOnce(new Promise((resolve) => (finish = resolve)));
		state.updateParam('width', 30, 'immediate');
		await vi.waitFor(() => expect(state.buildingReference).toBe(true));

		mockApi.renderModel.mockResolvedValueOnce(parts('c')).mockResolvedValueOnce(whole('c', 'r3'));
		state.updateParam('width', 40, 'immediate');
		finish(whole('b', 'r2'));
		await vi.waitFor(() => expect(state.rendering).toBe(false));
		expect(drawnIds()).toEqual(['/lug/Lug c', '/lug/Rail r3']);
		expect(render.mock.calls.some((_, call) => drawnIds(call).includes('/lug/Rail r2'))).toBe(false);
	});

	it('builds the reference geometry that a slider stopped, once it is back where it was', async () => {
		let finish!: (build: RenderResponse) => void;
		mockApi.renderModel.mockResolvedValueOnce(parts('b'));
		mockApi.renderModel.mockReturnValueOnce(new Promise((resolve) => (finish = resolve)));
		state.updateParam('width', 30, 'immediate');
		await vi.waitFor(() => expect(state.buildingReference).toBe(true));
		state.updateParam('width', 35, 'preview');
		finish(whole('b', 'r2'));
		await vi.waitFor(() => expect(state.rendering).toBe(false));
		expect(drawnIds()).toEqual(['/lug/Lug b', '/lug/Rail r1']);

		mockApi.renderModel.mockResolvedValueOnce(whole('b', 'r2'));
		state.updateParam('width', 30, 'preview');
		state.commitPreviewIfStale();
		await vi.waitFor(() => expect(state.rendering).toBe(false));
		expect(drawnIds()).toEqual(['/lug/Lug b', '/lug/Rail r2']);
	});

	describe('when an edit stops the reference geometry of a model that just opened', () => {
		const slab = makeModel('lib/slab', { has_preview: true });
		/** An answer that has everything at once. */
		const complete = (key: string): RenderResponse => ({ ...parts(key), reference_pending: false });
		const cameras = () => render.mock.calls.map((call) => call[2]);
		const edit = async (width: number) => {
			state.updateParam('width', width, 'immediate');
			await vi.waitFor(() => expect(state.rendering).toBe(false));
		};

		beforeEach(async () => {
			render.mockClear();
			mockApi.getModel.mockResolvedValue(makeDetail(slab, 20));
			mockApi.renderModel.mockResolvedValueOnce(parts('a')).mockReturnValueOnce(new Promise(() => {}));
			void state.selectModel(slab.id);
			await vi.waitFor(() => expect(state.buildingReference).toBe(true));
		});

		it('frames everything once the edit has its own', async () => {
			mockApi.renderModel.mockResolvedValueOnce(parts('b')).mockResolvedValueOnce(whole('b', 'r2'));
			await edit(30);
			expect(cameras()).toEqual(['reset', 'keep', 'settle']);

			mockApi.renderModel.mockResolvedValueOnce(parts('c')).mockResolvedValueOnce(whole('c', 'r3'));
			await edit(40);
			expect(cameras().slice(3)).toEqual(['keep', 'keep']);
		});

		it('frames everything when the edit has one answer', async () => {
			mockApi.renderModel.mockResolvedValueOnce(complete('b')).mockResolvedValueOnce(complete('c'));
			await edit(30);
			await edit(40);
			expect(cameras()).toEqual(['reset', 'settle', 'keep']);
		});

		it('forgets it when another model opens, or the model closes', async () => {
			mockApi.getModel.mockResolvedValue(makeDetail(lug, 20));
			mockApi.renderModel.mockResolvedValueOnce(complete('b')).mockResolvedValueOnce(complete('c'));
			await state.selectModel(lug.id);
			await edit(30);
			expect(cameras()).toEqual(['reset', 'reset', 'keep']);

			await state.closeActiveModel();
			mockApi.renderModel.mockResolvedValueOnce(complete('d')).mockResolvedValueOnce(complete('e'));
			await state.selectModel(lug.id);
			await edit(40);
			expect(cameras().slice(3)).toEqual(['reset', 'keep']);
		});
	});

	it('has what a model printed before it failed', async () => {
		const failed = new ApiRequestError('no reach', 422, '', 'tb', '', undefined, 'reach is 0');
		mockApi.renderModel.mockRejectedValueOnce(failed);
		state.updateParam('width', 30, 'immediate');
		await vi.waitFor(() => expect(state.rendering).toBe(false));
		expect(state.modelFailure).toMatchObject({ stage: 'build', message: 'no reach', output: 'reach is 0' });
	});

	describe('when the worker goes down in a build', () => {
		const crashed = new ApiRequestError('EOF', 502, 'worker_error', '', '', undefined, 'reach is 0');
		const detailed = { kind: 'error', error: 'EOF', output: 'reach is 0' };
		let workerError: (error: string) => void;

		beforeEach(async () => {
			mockApi.getConfig.mockResolvedValueOnce({ config: state.config, needs_onboarding: true });
			await state.init();
			const [handlers] = mockApi.subscribeEvents.mock.lastCall as unknown as [
				{ onWorkerError: typeof workerError },
			];
			workerError = handlers.onWorkerError;
		});

		it('keeps what the model printed when the news of the worker comes after the failed build', async () => {
			mockApi.renderModel.mockRejectedValueOnce(crashed);
			state.updateParam('width', 30, 'immediate');
			await vi.waitFor(() => expect(state.status).toMatchObject(detailed));
			workerError('python worker exited unexpectedly');
			expect(state.status).toMatchObject(detailed);
			expect(state.workerError).toBe('python worker exited unexpectedly');
		});

		it('has what the model printed when the news of the worker comes first', async () => {
			let fail!: (err: unknown) => void;
			mockApi.renderModel.mockReturnValueOnce(new Promise((_, reject) => (fail = reject)));
			state.updateParam('width', 30, 'immediate');
			workerError('python worker exited unexpectedly');
			fail(crashed);
			await vi.waitFor(() => expect(state.status).toMatchObject(detailed));
		});

		it('says so in place of an error in the model, which is not about the worker', async () => {
			mockApi.renderModel.mockRejectedValueOnce(new ApiRequestError('no reach', 422, 'model_build_error'));
			state.updateParam('width', 30, 'immediate');
			await vi.waitFor(() => expect(state.status).toMatchObject({ kind: 'error', error: 'no reach' }));
			workerError('python worker exited unexpectedly');
			expect(state.status).toMatchObject({ action: 'Worker error' });
		});
	});

	it('takes outdated reference geometry off when its build is cancelled', async () => {
		mockApi.cancelRender.mockResolvedValueOnce({ ok: true, cancelled: true, output: '' });
		mockApi.renderModel.mockResolvedValueOnce(parts('b'));
		mockApi.renderModel.mockReturnValueOnce(new Promise(() => {}));
		state.updateParam('width', 30, 'immediate');
		await vi.waitFor(() => expect(state.buildingReference).toBe(true));

		await state.cancelActiveBuild();
		expect(drawnIds()).toEqual(['/lug/Lug b']);
		expect(state.referencePartIds).toEqual([]);
		expect(state.buildingReference).toBe(false);
		expect(state.status).toMatchObject({ kind: 'cancelled', output: '' });
	});

	it('takes it off too when the edit after it is cancelled before its parts are there', async () => {
		mockApi.cancelRender.mockResolvedValueOnce({ ok: true, cancelled: true, output: '' });
		mockApi.renderModel.mockResolvedValueOnce(parts('b')).mockReturnValueOnce(new Promise(() => {}));
		state.updateParam('width', 30, 'immediate');
		await vi.waitFor(() => expect(state.buildingReference).toBe(true));
		mockApi.renderModel.mockReturnValueOnce(new Promise(() => {}));
		state.updateParam('width', 40, 'immediate');

		await state.cancelActiveBuild();
		expect(drawnIds()).toEqual(['/lug/Lug b']);
		expect(state.referencePartIds).toEqual([]);
	});

	it('takes it off when another window has the worker drop the build of its replacement', async () => {
		mockApi.renderModel.mockResolvedValueOnce(parts('b')).mockResolvedValueOnce({ ok: false, superseded: true });
		state.updateParam('width', 30, 'immediate');
		await vi.waitFor(() => expect(state.rendering).toBe(false));
		expect(drawnIds()).toEqual(['/lug/Lug b']);
		expect(state.referencePartIds).toEqual([]);
	});

	it('leaves reference geometry that belongs to the parts on screen when a build is cancelled', async () => {
		mockApi.cancelRender.mockResolvedValueOnce({ ok: true, cancelled: true, output: '' });
		mockApi.renderModel.mockReturnValueOnce(new Promise(() => {}));
		state.updateParam('width', 30, 'immediate');

		await state.cancelActiveBuild();
		expect(drawnIds()).toEqual(['/lug/Lug a', '/lug/Rail r1']);
		expect(state.referencePartIds).toEqual(['/lug/Rail']);
	});

	describe('closing a model while it builds', () => {
		beforeEach(() => {
			vi.useFakeTimers();
			mockApi.cancelRender.mockResolvedValue({ ok: true, cancelled: true, output: '' });
			mockApi.closeModel.mockReturnValue(new Promise(() => {}));
			mockApi.renderModel.mockReturnValueOnce(new Promise(() => {}));
			state.updateParam('width', 30, 'immediate');
		});
		afterEach(() => {
			vi.useRealTimers();
			mockApi.closeModel.mockReset();
			mockApi.closeModel.mockResolvedValue({ ok: true });
		});

		it('leaves a build that is soon over alone', async () => {
			mockApi.closeModel.mockResolvedValue({ ok: true });
			await state.closeActiveModel();
			await vi.advanceTimersByTimeAsync(60_000);
			expect(mockApi.closeModel).toHaveBeenCalledWith(lug.id);
			expect(mockApi.cancelRender).not.toHaveBeenCalled();
			expect([state.activeModelId, state.rendering]).toEqual([null, false]);
		});

		it('stops one that goes on, as the worker answers nothing until it is over', async () => {
			const closing = state.closeActiveModel();
			await vi.advanceTimersByTimeAsync(3000);
			expect(mockApi.cancelRender).not.toHaveBeenCalled();
			await vi.advanceTimersByTimeAsync(1500);
			await closing;
			expect(mockApi.cancelRender).toHaveBeenCalledTimes(1);
		});

		it('stops one at once that has gone on for long', async () => {
			await vi.advanceTimersByTimeAsync(10_000);
			const closing = state.closeActiveModel();
			await vi.advanceTimersByTimeAsync(0);
			await closing;
			expect(mockApi.cancelRender).toHaveBeenCalledTimes(1);
		});

		it('leaves it to the next model when that is open by then', async () => {
			const closing = state.closeActiveModel();
			mockApi.getModel.mockReturnValueOnce(new Promise(() => {}));
			void state.selectModel(lug.id);
			await vi.advanceTimersByTimeAsync(10_000);
			await closing;
			expect(mockApi.cancelRender).not.toHaveBeenCalled();
		});
	});

	/** An answer with every mesh, as for values that are not on screen. */
	const redrawn: RenderResponse = {
		...whole('b', 'r2'),
		shapes: { id: '/lug', parts: [part('Lug', 'b', mesh), part('Rail', 'r2', mesh)] },
	};

	it('rebuilds from scratch, all in one answer', async () => {
		mockApi.renderModel.mockResolvedValueOnce(redrawn);
		await state.rebuild();
		expect(mockApi.renderModel).toHaveBeenCalledTimes(3);
		expect(options()).toMatchObject({ fromScratch: true, deferReference: false });

		mockApi.renderModel.mockResolvedValueOnce(redrawn);
		await state.triggerRender(false, true);
		expect(options()).toMatchObject({ fromScratch: false, deferReference: true });
	});

	it('asks again when presets in a library change, which the code of a model may read', async () => {
		const presetsChanged = async (path: string) => {
			await (state as unknown as { handlePresetsChanged(path: string): Promise<void> }).handlePresetsChanged(
				path,
			);
			return mockApi.renderModel.mock.calls.length;
		};
		mockApi.getPresets.mockResolvedValue({ ok: false, presets: [] });
		mockApi.listModels.mockResolvedValue({ ok: true, models: [lug] });
		mockApi.renderModel.mockResolvedValue(whole('a', 'r1'));
		expect(await presetsChanged('/home/me/.config/slidercad/presets/lib/lug.json')).toBe(2);
		expect(await presetsChanged('/library/lug.presets.json')).toBe(2);
		expect(await presetsChanged('/lib/lug.presets.json')).toBe(3);
	});

	it('draws the model again when an export shows that the view was outdated', async () => {
		mockApi.exportModel.mockResolvedValueOnce({ ok: true, cancelled: false, path: '/out/lug.stl', size: 10 });
		await state.exportActiveModel('stl');
		expect([state.viewWasOutdated, mockApi.renderModel.mock.calls.length]).toEqual([false, 2]);

		mockApi.exportModel.mockResolvedValueOnce({
			ok: true,
			cancelled: false,
			path: '/out/lug.stl',
			size: 10,
			view_outdated: true,
		});
		mockApi.renderModel.mockResolvedValueOnce(redrawn);
		await state.exportActiveModel('stl');
		await vi.waitFor(() => expect(drawnIds()).toEqual(['/lug/Lug b', '/lug/Rail r2']));
		expect(state.viewWasOutdated).toBe(true);
		state.dismissOutdatedView();
		expect(state.viewWasOutdated).toBe(false);
	});

	it('does not let a late cancelRender completion overwrite a newer edit or close', async () => {
		const finishCancels: (() => void)[] = [];
		mockApi.cancelRender.mockImplementation(
			() =>
				new Promise((resolve) => {
					finishCancels.push(() => resolve({ ok: true, cancelled: true, output: 'late' }));
				}),
		);
		mockApi.renderModel.mockReturnValueOnce(new Promise(() => {}));
		state.updateParam('width', 30, 'immediate');
		const cancelling = state.cancelActiveBuild();

		mockApi.renderModel.mockResolvedValueOnce(parts('c')).mockResolvedValueOnce(whole('c', 'r3'));
		state.updateParam('width', 40, 'immediate');
		await vi.waitFor(() => expect(state.rendering).toBe(false));
		expect(state.status.kind).toBe('ok');

		finishCancels[0]();
		await cancelling;
		expect(state.status).toMatchObject({ kind: 'ok', output: undefined });

		// Closing while cancelRender is still in flight leaves status idle.
		mockApi.renderModel.mockReturnValueOnce(new Promise(() => {}));
		state.updateParam('width', 45, 'immediate');
		const cancelling2 = state.cancelActiveBuild();
		await state.closeActiveModel();
		finishCancels[1]();
		await cancelling2;
		expect(state.status).toEqual({ kind: 'idle' });
		mockApi.cancelRender.mockReset();
	});

	describe('what a build prints while it runs', () => {
		const buildIdOf = (call = -1) => options(call).buildId;
		const never = () => new Promise<never>(() => {});

		beforeEach(() => {
			vi.useFakeTimers();
			mockApi.getBuildOutput.mockImplementation(async (id: string) => ({ ok: true, output: `from ${id}` }));
		});

		afterEach(() => {
			vi.useRealTimers();
			mockApi.getBuildOutput.mockReset();
			mockApi.cancelRender.mockReset();
		});

		it('has one name for both requests of an edit, and another for the next edit', async () => {
			mockApi.renderModel.mockResolvedValueOnce(parts('b')).mockResolvedValueOnce(whole('b', 'r2'));
			state.updateParam('width', 30, 'immediate');
			await vi.waitFor(() => expect(state.rendering).toBe(false));
			const [opened, openedReference, edited, editedReference] = [0, 1, 2, 3].map(
				(call) => (mockApi.renderModel.mock.calls[call][2] as RenderOptions).buildId,
			);
			expect(opened).toMatch(/^[0-9a-f]{32}$/);
			expect([openedReference, editedReference]).toEqual([opened, edited]);
			expect(edited).not.toBe(opened);
		});

		it('follows the build under way, and nothing without one', async () => {
			expect(state.followOutput()).toBeUndefined();
			mockApi.renderModel.mockImplementationOnce(never);
			state.updateParam('width', 30, 'immediate');
			const stop = state.followOutput()!;
			expect(state.liveOutput).toBe('');
			await vi.advanceTimersByTimeAsync(OUTPUT_PAUSE_MS);
			expect(state.liveOutput).toBe(`from ${buildIdOf()}`);
			stop();
		});

		it('shows it only for the values that are built, also while a slider is dragged', async () => {
			mockApi.renderModel.mockImplementation(never);
			state.updateParam('width', 30, 'immediate');
			const printed = `from ${buildIdOf()}`;
			const stop = state.followOutput()!;
			await vi.advanceTimersByTimeAsync(OUTPUT_PAUSE_MS);
			expect(state.liveOutput).toBe(printed);

			// What is there goes at once, and what was asked for before the drag does not come.
			let answer!: (output: { ok: true; output: string }) => void;
			mockApi.getBuildOutput.mockReturnValueOnce(new Promise((resolve) => (answer = resolve)));
			await vi.advanceTimersByTimeAsync(OUTPUT_PAUSE_MS);
			state.updateParam('width', 31, 'preview');
			expect(state.liveOutput).toBe('');
			answer({ ok: true, output: `${printed}, and more` });
			await vi.advanceTimersByTimeAsync(0);
			expect(state.liveOutput).toBe('');
			expect([state.rendering, mockApi.renderModel.mock.calls.length]).toEqual([true, 3]);

			state.updateParam('width', 30, 'preview');
			expect(state.liveOutput).toBe(`${printed}, and more`);
			stop();
		});

		it('keeps what the parts printed while their reference geometry is built', async () => {
			mockApi.renderModel.mockResolvedValueOnce({ ...parts('b'), output: 'lug of 30' });
			mockApi.renderModel.mockImplementationOnce(never);
			let answer!: (output: { ok: true; output: string }) => void;
			mockApi.getBuildOutput.mockReturnValueOnce(new Promise((resolve) => (answer = resolve)));
			mockApi.getBuildOutput.mockRejectedValue(new Error('offline'));
			state.updateParam('width', 30, 'immediate');
			const stop = state.followOutput()!;
			await vi.advanceTimersByTimeAsync(OUTPUT_PAUSE_MS);
			expect([state.buildingReference, state.liveOutput]).toEqual([true, 'lug of 30']);

			// Asked for while the parts were still being built.
			answer({ ok: true, output: 'lug' });
			await vi.advanceTimersByTimeAsync(OUTPUT_PAUSE_MS * 3);
			expect(state.liveOutput).toBe('lug of 30');
			stop();
		});

		it('leaves out what comes of a build after the next one began', async () => {
			mockApi.renderModel.mockImplementation(never);
			state.updateParam('width', 30, 'immediate');
			let answer!: (output: { ok: true; output: string }) => void;
			mockApi.getBuildOutput.mockReturnValueOnce(new Promise((resolve) => (answer = resolve)));
			const stop = state.followOutput()!;
			await vi.advanceTimersByTimeAsync(OUTPUT_PAUSE_MS);

			state.updateParam('width', 40, 'immediate');
			answer({ ok: true, output: 'of the older edit' });
			await vi.advanceTimersByTimeAsync(0);
			expect(state.liveOutput).toBe('');
			stop();
		});

		it('keeps the output of a cancelled build, and then has all of it', async () => {
			mockApi.renderModel.mockImplementationOnce(never);
			state.updateParam('width', 30, 'immediate');
			const buildId = buildIdOf();
			const stop = state.followOutput()!;
			await vi.advanceTimersByTimeAsync(OUTPUT_PAUSE_MS);
			let answer!: (cancelled: { ok: true; cancelled: true; output: string }) => void;
			mockApi.cancelRender.mockReturnValueOnce(new Promise((resolve) => (answer = resolve)));

			const cancelling = state.cancelActiveBuild();
			const cancelled = { kind: 'cancelled', buildKey: state.currentKey };
			expect(state.status).toEqual({ ...cancelled, output: `from ${buildId}` });
			expect(mockApi.cancelRender).toHaveBeenCalledWith(buildId);
			answer({ ok: true, cancelled: true, output: `from ${buildId}, all of it` });
			await cancelling;
			expect(state.status).toEqual({ ...cancelled, output: `from ${buildId}, all of it` });
			stop();
		});

		it('keeps what is known of a cancelled build when the rest cannot be had', async () => {
			mockApi.renderModel.mockImplementationOnce(never);
			state.updateParam('width', 30, 'immediate');
			const buildId = buildIdOf();
			const stop = state.followOutput()!;
			await vi.advanceTimersByTimeAsync(OUTPUT_PAUSE_MS);
			mockApi.cancelRender.mockRejectedValueOnce(new Error('gone'));
			await state.cancelActiveBuild();
			expect(state.status).toMatchObject({ kind: 'cancelled', output: `from ${buildId}` });
			stop();
		});

		it('has the output of a cancelled build that nobody followed, also when no worker starts after it', async () => {
			mockApi.renderModel.mockImplementationOnce(never);
			state.updateParam('width', 30, 'immediate');
			mockApi.cancelRender.mockRejectedValueOnce(
				new ApiRequestError('no worker', 502, 'worker_cancel_failed', '', '', undefined, 'lug of 30'),
			);
			await state.cancelActiveBuild();
			expect(state.status).toMatchObject({ kind: 'cancelled', output: 'lug of 30' });
		});

		it('leaves the output of a build out when a later edit is cancelled before its own began', async () => {
			mockApi.renderModel.mockImplementation(never);
			state.updateParam('width', 30, 'immediate');
			state.updateParam('width', 31);
			mockApi.cancelRender.mockResolvedValueOnce({ ok: true, cancelled: true, output: 'of 30' });
			await state.cancelActiveBuild();
			expect(state.status).toEqual({ kind: 'cancelled', buildKey: state.currentKey, output: '' });
		});

		it.each(['preview', 'immediate'] as const)(
			'says of values that are still on screen what their build did, after another was cancelled (%s)',
			async (mode) => {
				state.toggleShowReference(); // so that what is on screen is complete
				mockApi.renderModel.mockResolvedValueOnce({ ok: true, shapes: { id: '/lug' }, output: 'lug of 25' });
				state.updateParam('width', 25, 'immediate');
				await vi.waitFor(() => expect(state.rendering).toBe(false));
				const built = state.status;
				expect(built).toMatchObject({ kind: 'ok', output: 'lug of 25' });

				mockApi.renderModel.mockImplementationOnce(never);
				state.updateParam('width', 30, 'immediate');
				let answer!: (cancelled: { ok: true; cancelled: true; output: string }) => void;
				mockApi.cancelRender.mockReturnValueOnce(new Promise((resolve) => (answer = resolve)));
				const cancelling = state.cancelActiveBuild();
				expect(state.status.kind).toBe('cancelled');
				const builds = mockApi.renderModel.mock.calls.length;

				state.updateParam('width', 25, mode);
				state.commitPreviewIfStale();
				expect(state.status).toEqual(built);
				answer({ ok: true, cancelled: true, output: 'lug of 30' });
				await cancelling;
				expect(state.status).toEqual(built);
				expect(mockApi.renderModel).toHaveBeenCalledTimes(builds);
			},
		);

		it('shows no output of one model under another', async () => {
			mockApi.renderModel.mockImplementation(never);
			state.updateParam('width', 30, 'immediate');
			mockApi.cancelRender.mockResolvedValueOnce({ ok: true, cancelled: true, output: 'of the lug' });
			await state.cancelActiveBuild();
			expect(state.status).toMatchObject({ output: 'of the lug' });

			mockApi.getModel.mockImplementationOnce(never);
			void state.selectModel('lib/box');
			await vi.advanceTimersByTimeAsync(0);
			expect([state.status, state.liveOutput]).toEqual([{ kind: 'idle' }, '']);
		});
	});

	it('closes the model, here and in the worker, and remembers its unsaved values', async () => {
		mockApi.renderModel.mockResolvedValue(whole('b', 'r1'));
		mockApi.renderModel.mockResolvedValueOnce({ ...whole('b', 'r1'), shapes: { id: '/lug', parts: [] } });
		state.updateParam('width', 30, 'immediate');
		await vi.waitFor(() => expect(state.rendering).toBe(false));

		await state.closeActiveModel();
		expect(mockApi.closeModel).toHaveBeenCalledWith(lug.id);
		expect([state.activeModelId, state.hasMesh, state.status.kind]).toEqual([null, false, 'idle']);
		expect([...state.unsavedModelIds]).toEqual([lug.id]);

		mockApi.renderModel.mockResolvedValue({ ok: true, shapes: { id: '/lug', parts: [] } });
		await state.selectModel(lug.id);
		expect(options()).toMatchObject({ knownMeshes: [] });
		expect(state.params.width).toBe(30);
	});

	it('is not left loading when the model closes before it has loaded', async () => {
		let finishLoading = (_detail: ModelDetailResponse) => {};
		mockApi.getModel.mockReturnValueOnce(new Promise((resolve) => (finishLoading = resolve)));
		const loading = state.selectModel('lib/box');
		await vi.waitFor(() => expect(state.modelLoading).toBe(true));

		await state.closeActiveModel();
		expect([state.activeModelId, state.modelLoading]).toEqual([null, false]);
		finishLoading(makeDetail(makeModel('lib/box'), 10));
		await loading;
		expect([state.activeModel, state.modelLoading]).toEqual([null, false]);
	});
});

describe('StudioState export layouts', () => {
	const PRINT = { key: 'print_flat', label: '3D print', description: 'On the bed.', arrange: true };
	const MILL = { key: 'mill_back', label: 'Mill, side 2', description: '', arrange: false };
	const clamp = makeModel('lib/clamp', { has_preview: true });
	const box = makeModel('lib/box');
	const withLayouts = (layouts = [PRINT, MILL], width = 20) => ({ ...makeDetail(clamp, width), layouts });
	let state: StudioState;

	/** Builds as the worker does: the first layout has the plain file name, and `failing` ones raise. */
	const failing = new Set<string>();
	function answerRender(_id: string, _params: unknown, { layout = '' }: RenderOptions) {
		if (failing.has(layout)) {
			return Promise.reject(new ApiRequestError('no such side', 422, 'model_build_error', 'tb', 'sum', 'layout'));
		}
		const suffix = { '': '_assembled', print_flat: '' }[layout] ?? `_${layout}`;
		return Promise.resolve({
			ok: true,
			shapes: { id: `/clamp/${layout}` },
			has_preview: true,
			export_filename: `clamp${suffix}`,
			parts: layout === 'mill_back' ? ['Jaw'] : ['Jaw', 'Lug'],
		});
	}
	const lastRender = () => {
		const { preview, layout } = mockApi.renderModel.mock.lastCall![2] as RenderOptions;
		return [preview, layout];
	};

	beforeEach(async () => {
		vi.clearAllMocks();
		failing.clear();
		mockApi.listModels.mockResolvedValue({ ok: true, models: [clamp, box] });
		mockApi.getModel.mockImplementation(async (id: string) =>
			id === clamp.id ? withLayouts() : makeDetail(box, 10),
		);
		mockApi.renderModel.mockImplementation(answerRender);
		state = new StudioState();
		state.config = { ...state.config, libraries: [{ id: 'lib', name: 'Lib', path: '/lib' }] };
		state.attachViewport(makeViewport());
		await state.selectModel(clamp.id);
	});

	afterEach(() => {
		state.destroy();
		mockApi.listModels.mockReset();
		mockApi.getModel.mockReset();
		mockApi.renderModel.mockReset();
	});

	it('opens assembled, and shows a layout without its reference geometry or a change to the values', async () => {
		expect(state.layouts).toEqual([PRINT, MILL]);
		expect(state.activeLayout).toBe('');
		expect(lastRender()).toEqual([true, '']);
		expect(state.renderParts).toEqual(['Jaw', 'Lug']);
		expect(state.openModelReport).not.toHaveProperty('layout');

		state.setExportFilename('mine');
		state.selectLayout('mill_back');
		await vi.waitFor(() => expect(state.rendering).toBe(false));
		expect(lastRender()).toEqual([false, 'mill_back']);
		expect(state.renderParts).toEqual(['Jaw']);
		expect(state.exportFilename).toBe('clamp_mill_back');
		expect(state.openModelReport.layout).toBe('mill_back');
		expect([state.paramsModified, state.canUndo]).toEqual([false, false]);

		state.selectLayout('no_such_layout');
		expect(state.activeLayout).toBe('mill_back');
		state.selectLayout('');
		await vi.waitFor(() => expect(state.rendering).toBe(false));
		expect(lastRender()).toEqual([true, '']);
	});

	it('keeps the error of a layout to that layout', async () => {
		failing.add('mill_back');
		state.selectLayout('mill_back');
		await vi.waitFor(() => expect(state.rendering).toBe(false));
		expect(state.hasMesh).toBe(false);
		expect(state.modelFailure).toMatchObject({ stage: 'layout', message: 'no such side', summary: 'sum' });
		expect(state.openModelReport).toMatchObject({
			layout: 'mill_back',
			error: { stage: 'layout', message: 'no such side', summary: 'sum', traceback: 'tb' },
		});
		expect(state.activeModelBroken).toBe(false);

		state.selectLayout('');
		await vi.waitFor(() => expect(state.rendering).toBe(false));
		expect(state.modelFailure).toBeNull();
		expect(state.hasMesh).toBe(true);
		expect(state.openModelReport).not.toHaveProperty('error');
	});

	it('goes back to a layout that is still on screen after the build of another was cancelled', async () => {
		state.selectLayout('print_flat');
		await vi.waitFor(() => expect(state.rendering).toBe(false));
		const [built, builds] = [state.status, mockApi.renderModel.mock.calls.length];

		mockApi.renderModel.mockReturnValueOnce(new Promise(() => {}));
		state.selectLayout('mill_back');
		mockApi.cancelRender.mockResolvedValueOnce({ ok: true, cancelled: true, output: 'turned over' });
		await state.cancelActiveBuild();
		expect(state.status).toMatchObject({ kind: 'cancelled', output: 'turned over' });
		state.selectLayout('print_flat');
		expect(state.status).toEqual(built);
		expect(mockApi.renderModel).toHaveBeenCalledTimes(builds + 1);
	});

	it('drops a build of the layout that was on screen before', async () => {
		let finish!: (build: RenderResponse) => void;
		mockApi.renderModel.mockReturnValueOnce(new Promise((resolve) => (finish = resolve)));
		state.selectLayout('mill_back');
		state.selectLayout('print_flat');
		finish({ ok: true, export_filename: 'late', parts: ['Late'] });
		await vi.waitFor(() => expect(state.rendering).toBe(false));
		expect(state.exportFilename).toBe('clamp');
		expect(state.renderParts).toEqual(['Jaw', 'Lug']);
	});

	it('goes back to assembled for another model', async () => {
		state.selectLayout('print_flat');
		await state.selectModel(box.id);
		expect([state.activeLayout, state.layouts]).toEqual(['', []]);
		expect(lastRender()).toEqual([true, '']);

		await state.selectModel(clamp.id);
		state.selectLayout('print_flat');
		state.clearActiveModel();
		expect([state.activeLayout, state.layouts]).toEqual(['', []]);
	});

	it('stays on a layout through a reload of its file, until the file has lost it', async () => {
		state.selectLayout('mill_back');
		await state.handleFileChanged('/lib/clamp/clamp.py');
		expect(state.activeLayout).toBe('mill_back');
		expect(lastRender()).toEqual([false, 'mill_back']);

		mockApi.getModel.mockResolvedValueOnce(withLayouts([PRINT]));
		await state.handleFileChanged('/lib/clamp/clamp.py');
		expect(state.activeLayout).toBe('');
		expect(state.layouts).toEqual([PRINT]);
		expect(lastRender()).toEqual([true, '']);
	});

	it('looks up a layout for an export once, and leaves the 3D view alone', async () => {
		const { status } = state;
		expect(await state.resolveLayoutExportInfo('')).toEqual({
			parts: ['Jaw', 'Lug'],
			exportFilename: 'clamp_assembled',
		});
		expect(mockApi.renderModel).toHaveBeenCalledTimes(1);

		const mill = { parts: ['Jaw'], exportFilename: 'clamp_mill_back' };
		expect(await state.resolveLayoutExportInfo('mill_back')).toEqual(mill);
		expect(await state.resolveLayoutExportInfo('mill_back')).toEqual(mill);
		expect(mockApi.renderModel).toHaveBeenCalledTimes(2);
		expect(lastRender()).toEqual([false, 'mill_back']);
		expect(state.status).toEqual(status);
		expect([state.activeLayout, state.exportFilename]).toEqual(['', 'clamp_assembled']);

		failing.add('print_flat');
		await expect(state.resolveLayoutExportInfo('print_flat')).rejects.toMatchObject({ stage: 'layout' });
		expect(state.status).toEqual(status);

		// Other values can have other parts, and so can a changed file.
		state.updateParam('width', 30, 'immediate');
		await state.resolveLayoutExportInfo('mill_back');
		expect(mockApi.renderModel).toHaveBeenCalledTimes(5);
		await state.handleFileChanged('/lib/clamp/clamp.py');
		await state.resolveLayoutExportInfo('mill_back');
		expect(mockApi.renderModel).toHaveBeenCalledTimes(7);
	});

	it('looks up a layout after the build on its way, which the worker would drop for it', async () => {
		let finish!: () => void;
		mockApi.renderModel.mockImplementationOnce((...args: Parameters<typeof answerRender>) =>
			new Promise<void>((resolve) => (finish = resolve)).then(() => answerRender(...args)),
		);
		void state.triggerRender(false, true);
		const info = state.resolveLayoutExportInfo('mill_back');
		await Promise.resolve();
		expect(lastRender()).toEqual([true, '']);
		// A newer build can still come in between.
		mockApi.renderModel.mockImplementationOnce(answerRender);
		mockApi.renderModel.mockResolvedValueOnce({ ok: false, superseded: true });
		finish();
		expect((await info).parts).toEqual(['Jaw']);

		const abort = new AbortController();
		abort.abort();
		await expect(state.resolveLayoutExportInfo('mill_back', abort.signal)).rejects.toThrow();
	});

	it('exports one file per part to a folder, which can be revealed but not sliced', async () => {
		state.hasDesktop = true;
		mockApi.revealFile.mockResolvedValue({ ok: true });
		const files = ['jaw', 'lug'].map((part) => ({ part, path: `/out/clamp_${part}.stl`, size: 10 }));
		mockApi.exportModel.mockResolvedValueOnce({ ok: true, cancelled: false, output_dir: '/out', files });
		await state.exportActiveModel('stl', { layout: 'print_flat', separate_files: true });
		expect(mockApi.exportModel.mock.lastCall![4]).toMatchObject({ layout: 'print_flat', separate_files: true });
		expect(state.status).toEqual({ kind: 'message', message: 'Exported 2 files to out' });
		expect([state.lastExportPath, state.lastExportIsDir]).toEqual(['/out', true]);
		await state.revealLastExport();
		await state.openLastExportInSlicer();
		expect(mockApi.revealFile).toHaveBeenCalledWith('/out');
		expect(mockApi.openInSlicer).not.toHaveBeenCalled();

		mockApi.exportModel.mockResolvedValueOnce({ ok: true, cancelled: false, path: '/out/clamp.stl', size: 10 });
		await state.exportActiveModel('stl');
		expect([state.lastExportPath, state.lastExportIsDir]).toEqual(['/out/clamp.stl', false]);
	});
});

describe('StudioState export to slicer', () => {
	let state: StudioState;
	const layouts = [
		{ key: 'print_flat', label: '3D print', description: '', arrange: true },
		{ key: 'mill_back', label: 'Mill', description: '', arrange: false },
	];
	const sent = () => {
		const [modelId, , format, , options] = mockApi.exportModel.mock.lastCall!;
		return { modelId, format, options };
	};

	async function open(detail: Partial<ModelDetailResponse> = {}) {
		mockApi.getModel.mockResolvedValue({ ...makeDetail(makeModel('lib/clamp'), 20), ...detail });
		await state.selectModel('lib/clamp');
	}

	beforeEach(() => {
		vi.clearAllMocks();
		localStorage.clear();
		state = new StudioState();
		state.hasDesktop = true;
		mockApi.renderModel.mockResolvedValue({ ok: true, shapes: {}, export_filename: 'clamp_20' });
		mockApi.exportModel.mockResolvedValue({ ok: true, cancelled: false, path: '/out/clamp.3mf', size: 10 });
		mockApi.openInSlicer.mockResolvedValue({ ok: true });
	});

	afterEach(() => state.destroy());

	it('needs the desktop app and an open model', async () => {
		expect((await state.exportToSlicer()).ok).toBe(false);
		await open();
		state.hasDesktop = false;
		expect(await state.exportToSlicer()).toEqual({
			ok: false,
			error: 'Direct slicer export is only available in the desktop app.',
		});
		expect(mockApi.exportModel).not.toHaveBeenCalled();
	});

	it('exports the first layout as the model was last exported, and opens it', async () => {
		localStorage.setItem(
			'slidercad-export-model-prefs',
			JSON.stringify({ 'lib/clamp': { format: 'stl', quality: 'custom', linearDeflection: 0.02 } }),
		);
		await open({ layouts });
		expect(await state.exportToSlicer()).toEqual({
			ok: true,
			path: '/out/clamp.3mf',
			size: 10,
			openedInSlicer: true,
		});
		expect(sent()).toEqual({
			modelId: 'lib/clamp',
			format: 'stl',
			options: {
				quality: 'custom',
				linear_deflection: 0.02,
				angular_deflection: 0.1,
				layout: 'print_flat',
				filename: undefined,
				direct: true,
			},
		});
		expect(mockApi.openInSlicer).toHaveBeenCalledWith('/out/clamp.3mf');
		expect(state.status).toEqual({ kind: 'message', message: 'Opened clamp.3mf in slicer' });
		expect([state.lastExportPath, state.exporting]).toEqual(['/out/clamp.3mf', false]);

		state.selectLayout('mill_back');
		await state.exportToSlicer();
		expect(sent().options).toMatchObject({ layout: 'mill_back' });
	});

	it('uses a typed name only for the layout it was typed for', async () => {
		await open();
		state.setExportFilename('mine');
		await state.exportToSlicer();
		expect(sent()).toMatchObject({ format: '3mf', options: { filename: 'mine', quality: 'standard' } });

		await open({ layouts });
		state.setExportFilename('mine');
		await state.exportToSlicer();
		expect(sent().options.filename).toBeUndefined();
	});

	it('takes what the dialog chose, also the assembled parts', async () => {
		await open({ layouts });
		await state.exportToSlicer({
			format: 'step',
			quality: 'standard',
			layout: '',
			parts: ['Jaw'],
			filename: 'jaw',
		});
		expect(sent()).toMatchObject({ format: 'step', options: { parts: ['Jaw'], filename: 'jaw' } });
		expect(sent().options.layout).toBeUndefined();
	});

	it('reports a failed export and opens nothing', async () => {
		await open();
		mockApi.exportModel.mockResolvedValueOnce({ ok: false, error: 'Geometry invalid' });
		expect(await state.exportToSlicer()).toMatchObject({ ok: false, error: 'Geometry invalid' });
		expect(state.status).toMatchObject({ kind: 'error', action: 'Export failed' });
		mockApi.exportModel.mockRejectedValueOnce(new Error('offline'));
		expect(await state.exportToSlicer()).toMatchObject({ ok: false, error: 'offline' });
		expect(mockApi.openInSlicer).not.toHaveBeenCalled();
		expect(state.exporting).toBe(false);
	});

	it('keeps the file when the slicer does not open, and says what to set', async () => {
		await open();
		mockApi.openInSlicer.mockRejectedValue(new Error('no such program'));
		const result = await state.exportToSlicer();
		expect(result).toMatchObject({ ok: true, path: '/out/clamp.3mf', openedInSlicer: false });
		expect(result.slicerError).toContain('no such program');
		expect(result.slicerError).toContain('Settings → General');
		expect(state.status).toEqual({
			kind: 'error',
			action: "Exported, but couldn't open slicer",
			error: result.slicerError,
		});
		expect(state.lastExportPath).toBe('/out/clamp.3mf');

		// With a command set, that is not what is missing.
		state.config = { ...state.config, slicer_command: 'orca-slicer' };
		expect(await state.openLastExportInSlicer()).toBe('no such program');
		mockApi.openInSlicer.mockResolvedValue({ ok: true });
		expect(await state.openLastExportInSlicer()).toBe('');
		expect(state.status).toEqual({ kind: 'message', message: 'Opened clamp.3mf in slicer' });
	});

	it('sends deflections only when the quality it exports with is custom', async () => {
		localStorage.setItem(
			'slidercad-export-model-prefs',
			JSON.stringify({ 'lib/clamp': { quality: 'custom', linearDeflection: 0.02 } }),
		);
		await open();
		await state.exportToSlicer({ quality: 'fine' });
		expect(sent().options.quality).toBe('fine');
		expect(sent().options).not.toHaveProperty('linear_deflection');
		expect(sent().options).not.toHaveProperty('angular_deflection');

		await state.exportToSlicer({ angular_deflection: 0.3 });
		expect(sent().options).toMatchObject({ quality: 'custom', linear_deflection: 0.02, angular_deflection: 0.3 });
	});

	it('can export again after an export or the slicer failed, but not while the model is broken', async () => {
		expect(state.canExport).toBe(false);
		await open({ layouts });
		expect(state.canExport).toBe(true);

		mockApi.openInSlicer.mockRejectedValueOnce(new Error('no such program'));
		const exporting = state.exportToSlicer();
		expect(state.canExport).toBe(false);
		await exporting;
		expect(state.modelFailure?.stage).toBe('action');
		expect(state.canExport).toBe(true);

		for (const stage of ['build', 'layout']) {
			mockApi.renderModel.mockResolvedValueOnce({ ok: false, error: 'broken', stage });
			await state.triggerRender(false, true);
			expect(state.modelFailure?.stage).toBe(stage);
			expect(state.canExport).toBe(false);
		}

		// A side-action error after a failed build must not re-enable exporting.
		mockApi.openInEditor.mockRejectedValueOnce(new Error('editor missing'));
		await state.openModelInEditor('/lib/clamp.py');
		expect(state.modelFailure?.stage).toBe('action');
		expect(state.canExport).toBe(false);

		// A clean rebuild restores exporting.
		mockApi.renderModel.mockResolvedValueOnce({ ok: true, shapes: {}, parts: ['Jaw'] });
		await state.triggerRender(false, true);
		expect(state.canExport).toBe(true);

		// A failed file reload followed by a side-action error keeps exporting disabled.
		state.config = { ...state.config, libraries: [{ id: 'lib', name: 'Lib', path: '/lib' }] };
		mockApi.listModels.mockResolvedValueOnce({ ok: true, models: [makeModel('lib/clamp')] });
		mockApi.getModel.mockResolvedValueOnce({ ok: false, error: 'reload failed' });
		await state.handleFileChanged('/lib/clamp.py');
		expect(state.canExport).toBe(false);
		mockApi.openInEditor.mockRejectedValueOnce(new Error('editor missing'));
		await state.openModelInEditor('/lib/clamp.py');
		expect(state.canExport).toBe(false);

		mockApi.getModel.mockResolvedValue({ ok: false, error: 'cannot import' });
		await state.selectModel('lib/other');
		expect(state.modelFailure?.stage).toBe('load');
		expect(state.canExport).toBe(false);
	});

	it('ignores stale export and slicer completions after switching models or starting a new build', async () => {
		await open();
		let finishExport!: (res: unknown) => void;
		mockApi.exportModel.mockReturnValueOnce(new Promise((resolve) => (finishExport = resolve)));
		const pending = state.exportToSlicer();

		mockApi.getModel.mockResolvedValueOnce(makeDetail(makeModel('lib/other'), 10));
		mockApi.renderModel.mockResolvedValueOnce({ ok: true, shapes: {}, parts: ['Other'] });
		await state.selectModel('lib/other');
		expect(state.lastExportPath).toBe('');

		finishExport({ ok: true, cancelled: false, path: '/out/clamp.3mf', size: 2048 });
		const res = await pending;
		expect(res).toMatchObject({ ok: true, path: '/out/clamp.3mf', openedInSlicer: true });
		expect(state.lastExportPath).toBe('');
		expect(state.status.kind).toBe('ok');

		// A failing build started while slicer launch is pending must not be overwritten.
		let finishSlicer!: (res: unknown) => void;
		mockApi.openInSlicer.mockReturnValueOnce(new Promise((resolve) => (finishSlicer = resolve)));
		const slicerPending = state.exportToSlicer();
		await vi.waitFor(() => expect(mockApi.openInSlicer).toHaveBeenCalledTimes(2));

		mockApi.renderModel.mockResolvedValueOnce({ ok: false, error: 'new build failed', stage: 'build' });
		await state.triggerRender(false, true);
		expect(state.status).toMatchObject({ kind: 'error', error: 'new build failed' });
		expect(state.canExport).toBe(false);

		finishSlicer({ ok: true });
		await slicerPending;
		expect(state.status).toMatchObject({ kind: 'error', error: 'new build failed' });
		expect(state.canExport).toBe(false);
	});

	it('takes the export preferences along when a model is renamed or moved', async () => {
		localStorage.setItem('slidercad-export-model-prefs', JSON.stringify({ 'lib/clamp': { format: 'step' } }));
		await open();
		mockApi.applyRefactor.mockResolvedValue({
			ok: true,
			new_path: 'clip.py',
			new_model_id: 'lib/clip',
			moved_models: [{ old_id: 'lib/clamp', new_id: 'lib/clip' }],
			updated_importers: [],
		});
		mockApi.listModels.mockResolvedValue({ ok: true, models: [makeModel('lib/clip')] });
		mockApi.getModel.mockResolvedValue(makeDetail(makeModel('lib/clip'), 20));
		await state.applyRefactor('lib', {
			kind: 'model',
			model_id: 'lib/clamp',
			new_name: 'clip',
			fingerprint: 'fp',
		});
		await state.exportToSlicer();
		expect(sent()).toMatchObject({ modelId: 'lib/clip', format: 'step' });
	});

	it('moves directly on drop when no imports or warnings are affected, and opens the dialog otherwise', async () => {
		await open();
		const item = {
			kind: 'model' as const,
			libraryId: 'lib',
			label: 'Clamp',
			modelId: 'lib/clamp',
			currentParent: '',
		};
		const basePreview = {
			ok: true,
			can_apply: true,
			changed: true,
			source_path: 'clamp.py',
			target_path: 'parts/clamp.py',
			target_library_id: 'lib',
			target_library_name: 'Lib',
			moved_models: [{ old_id: 'lib/clamp', new_id: 'lib/parts/clamp' }],
			companion_files: [],
			rewrites: [],
			read_only_importers: [],
			unrewritable: [],
			imports_checked: true,
			fingerprint: 'fp-clean',
			user_presets_count: 0,
		};
		mockApi.previewRefactor.mockResolvedValueOnce(basePreview);
		mockApi.applyRefactor.mockResolvedValueOnce({
			ok: true,
			new_path: 'parts/clamp.py',
			new_model_id: 'lib/parts/clamp',
			moved_models: [{ old_id: 'lib/clamp', new_id: 'lib/parts/clamp' }],
			updated_importers: [],
		});
		mockApi.listModels.mockResolvedValue({ ok: true, models: [makeModel('lib/parts/clamp')] });
		mockApi.getModel.mockResolvedValue(makeDetail(makeModel('lib/parts/clamp'), 20));

		await state.dropExplorerItem(item, { libraryId: 'lib', relPath: 'parts' });
		expect(state.moveTarget).toBeNull();
		expect(mockApi.applyRefactor).toHaveBeenCalledWith('lib', {
			kind: 'model',
			model_id: 'lib/clamp',
			target_library_id: 'lib',
			target_folder: 'parts',
			fingerprint: 'fp-clean',
		});

		mockApi.previewRefactor.mockResolvedValueOnce({
			...basePreview,
			fingerprint: 'fp-imports',
			rewrites: [
				{
					library_id: 'lib',
					library_name: 'Lib',
					path: 'holder.py',
					changes: [{ line: 1, before: 'import clamp', after: 'import parts.clamp' }],
				},
			],
		});
		await state.dropExplorerItem(item, { libraryId: 'lib', relPath: 'parts' });
		expect(mockApi.applyRefactor).toHaveBeenCalledTimes(1);
		expect(state.moveTarget).toMatchObject({
			modelId: 'lib/clamp',
			initialTargetLibraryId: 'lib',
			initialTargetFolder: 'parts',
		});
	});

	it('clears an export or slicer message after a few seconds and restores the build status', async () => {
		vi.useFakeTimers();
		try {
			await open();
			expect(state.status.kind).toBe('ok');

			await state.exportToSlicer();
			expect(state.status).toEqual({ kind: 'message', message: 'Opened clamp.3mf in slicer' });

			// A second flash before the first clears still restores the original build status.
			await state.exportActiveModel('3mf');
			expect(state.status).toEqual({ kind: 'message', message: 'Exported clamp.3mf (1 KB)' });

			vi.advanceTimersByTime(4000);
			expect(state.status.kind).toBe('ok');
		} finally {
			vi.useRealTimers();
		}
	});
});

describe('StudioState folders', () => {
	let state: StudioState;
	const clip = makeModel('lib/parts/clip', { rel_path: 'parts/clip.py', folders: ['parts'] });

	function contents(overrides: Partial<FolderContents> = {}): FolderContents {
		return {
			ok: true,
			path: 'parts',
			empty: false,
			models: [{ id: clip.id, name: 'Clip' }],
			other_files: { count: 0, names: [] },
			repository: false,
			imported_by: [],
			imports_checked: true,
			user_presets: false,
			trash_available: true,
			fingerprint: 'abc',
			...overrides,
		};
	}

	beforeEach(async () => {
		vi.clearAllMocks();
		state = new StudioState();
		state.config = {
			libraries: [{ id: 'lib', name: 'Lib', path: '/lib' }],
			python_path: '',
			export_dir: '',
			theme: 'dark',
		};
		state.models = [clip];
		mockApi.listModels.mockResolvedValue({ ok: true, models: [] });
		mockApi.getModel.mockResolvedValue(makeDetail(clip, 50));
		mockApi.renderModel.mockResolvedValue({ ok: true, shapes: { id: '/clip' } });
		await state.selectModel(clip.id);
	});

	afterEach(() => {
		state.destroy();
	});

	it('deletes an empty folder without asking', async () => {
		mockApi.getFolderContents.mockResolvedValueOnce(contents({ path: 'spare', empty: true, models: [] }));
		mockApi.deleteFolder.mockResolvedValueOnce({ ok: true });

		await state.askToDeleteFolder('lib', 'spare');

		expect(mockApi.deleteFolder).toHaveBeenCalledWith('lib', 'spare', 'abc');
		expect(state.folderDeletion).toBeNull();
	});

	it('asks first about a folder with something in it', async () => {
		mockApi.getFolderContents.mockResolvedValueOnce(contents());

		await state.askToDeleteFolder('lib', 'parts');

		expect(mockApi.deleteFolder).not.toHaveBeenCalled();
		expect(state.folderDeletion?.contents.fingerprint).toBe('abc');
		expect(state.activeModelId).toBe(clip.id);
	});

	it('closes the open model before its folder is deleted', async () => {
		let openWhileDeleting: string | null | undefined;
		mockApi.deleteFolder.mockImplementationOnce(async () => {
			openWhileDeleting = state.activeModelId;
			return { ok: true };
		});

		await state.deleteFolder('lib', 'parts', 'abc');

		expect(openWhileDeleting).toBeNull();
		expect(state.activeModelId).toBeNull();
		expect(state.status).toEqual({ kind: 'idle' });
		expect(state.models).toEqual([]);
	});

	it('opens the model again when its folder could not be deleted', async () => {
		mockApi.deleteFolder.mockRejectedValueOnce(new ApiRequestError('No trash', 500, 'trash_failed'));

		await expect(state.deleteFolder('lib', 'parts', 'abc')).rejects.toThrow('No trash');

		await vi.waitFor(() => expect(state.activeModel?.id).toBe(clip.id));
	});

	it('leaves a model outside the folder open', async () => {
		mockApi.listModels.mockResolvedValue({ ok: true, models: [clip] });
		mockApi.deleteFolder.mockResolvedValueOnce({ ok: true });

		await state.deleteFolder('lib', 'part', 'abc');

		expect(state.activeModelId).toBe(clip.id);
	});
});

describe('StudioState new folder', () => {
	it('lists the folder once it is made, and reveals it', async () => {
		vi.clearAllMocks();
		const state = new StudioState();
		state.config = {
			libraries: [{ id: 'lib', name: 'Lib', path: '/lib' }],
			python_path: '',
			export_dir: '',
			theme: 'dark',
		};
		mockApi.createFolder.mockResolvedValueOnce({ ok: true, path: 'parts/clips' });
		const empty = { library_id: 'lib', path: 'parts/clips', labels: ['Parts', 'Clips'] };
		mockApi.listModels.mockResolvedValueOnce({ ok: true, models: [], empty_folders: [empty] });

		await state.createFolder('lib', 'parts', 'clips');

		expect(mockApi.createFolder).toHaveBeenCalledWith('lib', 'parts', 'clips');
		expect(state.emptyFolders).toEqual([empty]);
		expect(state.explorer.revealRequest).toEqual({ folderKey: 'folder:lib:parts/clips' });
		state.destroy();
	});
});

describe('StudioState rename, move and delete', () => {
	let state: StudioState;
	const box = makeModel('lib/box');
	const moved = makeModel('lib/parts/box', { rel_path: 'parts/box.py', folders: ['parts'] });
	const contents: ItemContents = {
		ok: true,
		kind: 'model',
		name: 'Box',
		path: 'box',
		is_folder: true,
		files: ['box/box.py'],
		file_count: 1,
		repository: false,
		imported_by: [],
		imports_checked: true,
		fingerprint: 'abc',
		user_presets: false,
		trash_available: true,
	};
	const move = { kind: 'model', model_id: box.id, target_folder: 'parts', fingerprint: 'abc' };
	const result: RefactorResult = {
		ok: true,
		changed: true,
		moved_models: [{ old_id: box.id, new_id: moved.id, name: 'Box', has_user_presets: false }],
		rewritten_files: [],
		new_model_id: moved.id,
		new_path: 'parts/box.py',
	};

	beforeEach(async () => {
		vi.clearAllMocks();
		state = new StudioState();
		state.config = {
			libraries: [{ id: 'lib', name: 'Lib', path: '/lib' }],
			python_path: '',
			export_dir: '',
			theme: 'dark',
		};
		state.models = [box];
		mockApi.renderModel.mockResolvedValue({ ok: true, shapes: { id: '/box' } });
		mockApi.getModel.mockResolvedValue(makeDetail(box, 50));
		await state.selectModel(box.id);
		mockApi.listModels.mockResolvedValue({ ok: true, models: [moved] });
		mockApi.getModel.mockResolvedValue(makeDetail(moved, 50));
	});

	afterEach(() => state.destroy());

	it('keeps an open model open when it moves, with its unsaved values, and reveals it', async () => {
		state.updateParam('width', 123, 'preview');
		mockApi.applyRefactor.mockResolvedValueOnce(result);

		await state.applyRefactor('lib', move);

		expect(state.activeModelId).toBe(moved.id);
		expect(state.explorer.revealRequest).toEqual({ modelId: moved.id });
		await vi.waitFor(() => expect(mockApi.getModel).toHaveBeenLastCalledWith(moved.id));
		await vi.waitFor(() => expect(state.activeModel?.rel_path).toBe('parts/box.py'));
		expect(state.params.width).toBe(123);
	});

	it('does not look for the open model where it was while it moves', async () => {
		mockApi.getModel.mockClear();
		mockApi.applyRefactor.mockImplementationOnce(async () => {
			await state.handleFileChanged('');
			return result;
		});

		await state.applyRefactor('lib', move);

		expect(mockApi.getModel).not.toHaveBeenCalledWith(box.id);
	});

	it('reveals a folder in the library it moved to', async () => {
		mockApi.applyRefactor.mockResolvedValueOnce({ ...result, new_model_id: '', new_path: 'all/parts' });
		await state.applyRefactor('lib', {
			kind: 'folder',
			rel_path: 'parts',
			target_library_id: 'other',
			target_folder: 'all',
			fingerprint: 'abc',
		});
		expect(state.explorer.revealRequest).toEqual({ folderKey: 'folder:other:all/parts' });
	});

	it('leaves everything as it is when the move is refused', async () => {
		mockApi.applyRefactor.mockRejectedValueOnce(new ApiRequestError('Changed', 409, 'refactor_changed'));
		await expect(state.applyRefactor('lib', move)).rejects.toThrow('Changed');
		expect(state.activeModelId).toBe(box.id);
	});

	it('asks before deleting a model, reads it again on request, and closes it', async () => {
		mockApi.getItemContents.mockResolvedValueOnce(contents);
		await state.askToDeleteItem('lib', 'model', box.id);
		expect(mockApi.deleteItem).not.toHaveBeenCalled();
		expect(state.itemDeletion?.contents.fingerprint).toBe('abc');

		mockApi.getItemContents.mockResolvedValueOnce({ ...contents, fingerprint: 'def' });
		await state.rereadItemDeletion();
		expect(state.itemDeletion?.contents.fingerprint).toBe('def');

		mockApi.deleteItem.mockResolvedValueOnce({ ok: true });
		mockApi.listModels.mockResolvedValue({ ok: true, models: [] });
		await state.deleteItem('lib', 'model', box.id, 'def');
		expect(mockApi.deleteItem).toHaveBeenCalledWith('lib', 'model', box.id, 'def');
		expect(state.activeModelId).toBeNull();
	});

	it('leaves the open model alone when a helper is deleted', async () => {
		mockApi.deleteItem.mockResolvedValueOnce({ ok: true });
		await state.deleteItem('lib', 'helper', 'box', 'abc');
		expect(state.activeModelId).toBe(box.id);
	});
});

describe('StudioState user variables', () => {
	let state: StudioState;

	beforeEach(() => {
		vi.clearAllMocks();
		state = new StudioState();
		state.config = {
			libraries: [{ id: 'lib', name: 'Lib', path: '/lib' }],
			python_path: '/usr/bin/python3',
			export_dir: '/exports',
			theme: 'dark',
		};
		mockApi.renderModel.mockResolvedValue({ ok: true, shapes: { id: '/box' } });
	});

	afterEach(() => {
		state?.destroy();
	});

	it('links, unlinks, breaks link on plain edit, and restores link with undo', async () => {
		const box = makeModel('lib/box');
		mockApi.getModel.mockResolvedValueOnce(makeDetail(box, 50));
		mockApi.getVariables.mockResolvedValueOnce({
			ok: true,
			libraries: [],
			variables: [{ name: 'wall_w', value: 42, unit: 'mm', scope: 'global', library_id: '', used_by: [] }],
		});
		await state.variables.refresh();
		await state.selectModel('lib/box');

		expect(state.linkVariable('width', 'missing')).toBe('Unknown variable "missing"');
		expect(state.linkVariable('width', 'wall_w')).toBeNull();
		expect(state.paramLinks).toEqual({ width: 'wall_w' });
		expect(state.params.width).toBe(42);
		expect(state.paramsModified).toBe(true);
		expect(state.openModelReport.links).toEqual({ width: 'wall_w' });

		// Breaking the link by typing a plain value can be undone in one step.
		state.updateParam('width', 60, 'immediate');
		expect(state.paramLinks).toEqual({});
		expect(state.params.width).toBe(60);

		expect(state.undoParams()).toBe(true);
		expect(state.paramLinks).toEqual({ width: 'wall_w' });
		expect(state.params.width).toBe(42);

		// Unlink keeps numeric value and can be undone.
		state.unlinkVariable('width');
		expect(state.paramLinks).toEqual({});
		expect(state.params.width).toBe(42);
		expect(state.undoParams()).toBe(true);
		expect(state.paramLinks).toEqual({ width: 'wall_w' });
	});

	it('resets a field back to both preset value and preset link in one step', async () => {
		const box = makeModel('lib/box');
		const detail = makeDetail(box, 50);
		detail.presets = [
			{
				key: 'base',
				label: 'Base',
				description: '',
				source: 'base',
				params: {},
				resolved_links: { width: 'wall_w' },
				resolved_params: { width: 42 },
			},
		];
		mockApi.getModel.mockResolvedValueOnce(detail);
		mockApi.getVariables.mockResolvedValueOnce({
			ok: true,
			libraries: [],
			variables: [{ name: 'wall_w', value: 42, unit: 'mm', scope: 'global', library_id: '', used_by: [] }],
		});
		await state.variables.refresh();
		await state.selectModel('lib/box');
		expect(state.paramLinks).toEqual({ width: 'wall_w' });
		expect(state.paramsModified).toBe(false);

		state.updateParam('width', 99, 'immediate');
		expect(state.paramLinks).toEqual({});
		expect(state.paramsModified).toBe(true);

		state.resetField('width', 42, 'wall_w');
		expect(state.paramLinks).toEqual({ width: 'wall_w' });
		expect(state.params.width).toBe(42);
		expect(state.paramsModified).toBe(false);
	});

	it('resetField applies the displayed component preset value and clears any link', async () => {
		const box = makeModel('lib/box');
		const fields = [
			{ name: 'width', path: 'width', label: 'Width', type: 'float' as const, default: 50, description: '' },
			{
				name: 'tab',
				path: 'tab',
				label: 'Tab',
				type: 'group' as const,
				description: '',
				component_id: 'lib/tab',
				component_preset: 'base',
				group_defaults: { size: 10 },
				children: [
					{
						name: 'size',
						path: 'tab.size',
						label: 'Size',
						type: 'float' as const,
						default: 10,
						description: '',
					},
				],
			},
		];
		const detail = makeDetail(box, 50);
		detail.fields = fields;
		detail.defaults = { width: 50, tab: { size: 10 } };
		detail.presets = [
			{
				key: 'base',
				label: 'Base',
				description: '',
				source: 'base',
				params: { tab: { size: 11 } },
				resolved_links: { 'tab.size': 'model_var' },
				resolved_params: { width: 50, tab: { size: 11 } },
			},
		];
		detail.components = {
			'lib/tab': {
				id: 'lib/tab',
				name: 'Tab',
				library_id: 'lib',
				defaults: { size: 10 },
				fields: fields[1].children!,
				presets: [
					{
						key: 'base',
						label: 'Base',
						description: '',
						source: 'base',
						params: { size: 10 },
						resolved_params: { size: 10 },
					},
					{
						key: 'heavy',
						label: 'Heavy',
						description: '',
						source: 'library',
						params: { size: 16 },
						resolved_params: { size: 16 },
					},
				],
			},
		};
		mockApi.getModel.mockResolvedValueOnce(detail);
		mockApi.getVariables.mockResolvedValueOnce({
			ok: true,
			libraries: [],
			variables: [
				{ name: 'model_var', value: 11, unit: 'mm', scope: 'global', library_id: '', used_by: [] },
				{ name: 'gap', value: 25, unit: 'mm', scope: 'global', library_id: '', used_by: [] },
			],
		});
		await state.variables.refresh();
		await state.selectModel('lib/box');

		state.selectComponentPreset('tab', 'heavy');
		expect((state.params.tab as { size: number }).size).toBe(16);
		state.linkVariable('tab.size', 'gap');
		expect((state.params.tab as { size: number }).size).toBe(25);
		expect(state.paramLinks).toEqual({ 'tab.size': 'gap' });

		// Resetting tab.size resets to heavy's displayed value (16) and clears the link (not restoring model_var or 11).
		state.resetField('tab.size', 16, undefined);
		expect((state.params.tab as { size: number }).size).toBe(16);
		expect(state.paramLinks).toEqual({});
	});

	it('does not overwrite a manually unlinked preset field when its former variable changes', async () => {
		const box = makeModel('lib/box');
		const detail = makeDetail(box, 50);
		detail.presets = [
			{
				key: 'base',
				label: 'Base',
				description: '',
				source: 'base',
				params: {},
				resolved_links: { width: 'gap' },
				resolved_params: { width: 12 },
			},
		];
		mockApi.getModel.mockResolvedValueOnce(detail);
		mockApi.getVariables.mockResolvedValueOnce({
			ok: true,
			libraries: [],
			variables: [{ name: 'gap', value: 12, unit: 'mm', scope: 'global', library_id: '', used_by: [] }],
		});
		await state.variables.refresh();
		await state.selectModel('lib/box');
		expect(state.params.width).toBe(12);
		expect(state.paramLinks).toEqual({ width: 'gap' });

		state.unlinkVariable('width');
		expect(state.params.width).toBe(12);
		expect(state.paramLinks).toEqual({});

		mockApi.getPresets.mockResolvedValueOnce({
			ok: true,
			presets: [
				{
					key: 'base',
					label: 'Base',
					description: '',
					source: 'base',
					params: {},
					resolved_links: { width: 'gap' },
					resolved_params: { width: 18 },
				},
			],
			components: {},
			preferred_key: '',
		});
		mockApi.changeVariable.mockResolvedValueOnce({
			ok: true,
			libraries: [],
			variables: [{ name: 'gap', value: 18, unit: 'mm', scope: 'global', library_id: '', used_by: [] }],
		});
		await state.variables.change({
			scope: 'global',
			library_id: '',
			action: 'update',
			name: 'gap',
			value: 18,
			unit: 'mm',
		});
		await vi.waitFor(() => expect(state.presetDefaults.width).toBe(18));
		expect(state.params.width).toBe(12);
		expect(state.paramLinks).toEqual({});
	});

	it('updates an unsaved component preset pick when a variable it links to changes', async () => {
		const box = makeModel('lib/box');
		const fields = [
			{ name: 'width', path: 'width', label: 'Width', type: 'float' as const, default: 50, description: '' },
			{
				name: 'tab',
				path: 'tab',
				label: 'Tab',
				type: 'group' as const,
				description: '',
				component_id: 'lib/tab',
				component_preset: 'base',
				group_defaults: { size: 10 },
				children: [
					{
						name: 'size',
						path: 'tab.size',
						label: 'Size',
						type: 'float' as const,
						default: 10,
						description: '',
					},
				],
			},
		];
		const detail = makeDetail(box, 50);
		detail.fields = fields;
		detail.defaults = { width: 50, tab: { size: 10 } };
		detail.presets = [
			{
				key: 'base',
				label: 'Base',
				description: '',
				source: 'base',
				params: {},
				resolved_params: { width: 50, tab: { size: 10 } },
			},
		];
		detail.components = {
			'lib/tab': {
				id: 'lib/tab',
				name: 'Tab',
				library_id: 'lib',
				defaults: { size: 10 },
				fields: fields[1].children!,
				presets: [
					{ key: 'base', label: 'Base', description: '', source: 'base', params: { size: 10 } },
					{
						key: 'heavy',
						label: 'Heavy',
						description: '',
						source: 'user',
						params: {},
						resolved_links: { size: 'gap' },
						resolved_params: { size: 12 },
					},
				],
			},
		};
		mockApi.getModel.mockResolvedValueOnce(detail);
		mockApi.getVariables.mockResolvedValueOnce({
			ok: true,
			libraries: [],
			variables: [{ name: 'gap', value: 12, unit: 'mm', scope: 'global', library_id: '', used_by: [] }],
		});
		await state.variables.refresh();
		await state.selectModel('lib/box');

		state.selectComponentPreset('tab', 'heavy');
		expect((state.params.tab as { size: number }).size).toBe(12);

		mockApi.getPresets.mockResolvedValueOnce({
			ok: true,
			presets: detail.presets,
			components: {
				'lib/tab': {
					...detail.components['lib/tab'],
					presets: [
						detail.components['lib/tab'].presets[0],
						{
							...detail.components['lib/tab'].presets[1],
							resolved_params: { size: 18 },
						},
					],
				},
			},
			preferred_key: '',
		});
		mockApi.changeVariable.mockResolvedValueOnce({
			ok: true,
			libraries: [],
			variables: [{ name: 'gap', value: 18, unit: 'mm', scope: 'global', library_id: '', used_by: [] }],
		});
		await state.variables.change({
			scope: 'global',
			library_id: '',
			action: 'update',
			name: 'gap',
			value: 18,
			unit: 'mm',
		});
		await vi.waitFor(() => expect((state.params.tab as { size: number }).size).toBe(18));
	});

	it('preserves linked fields inside an optional group across off/on toggle and applies updated variable value', async () => {
		const box = makeModel('lib/box');
		const lidField = {
			name: 'lid',
			path: 'lid',
			label: 'Lid',
			type: 'group' as const,
			nullable: true,
			description: '',
			group_defaults: { lip: 2 },
			children: [
				{ name: 'lip', path: 'lid.lip', label: 'Lip', type: 'float' as const, default: 2, description: '' },
			],
		};
		const detail = makeDetail(box, 50);
		detail.fields = [...detail.fields, lidField];
		detail.defaults = { width: 50, lid: { lip: 2 } };
		detail.presets = [
			{
				key: 'base',
				label: 'Base',
				description: '',
				source: 'base',
				params: {},
				resolved_params: { width: 50, lid: { lip: 2 } },
			},
		];
		mockApi.getModel.mockResolvedValueOnce(detail);
		mockApi.getPresets.mockResolvedValue({
			ok: true,
			presets: detail.presets,
			components: {},
			preferred_key: '',
		});
		mockApi.getVariables.mockResolvedValueOnce({
			ok: true,
			libraries: [],
			variables: [{ name: 'lip_var', value: 3, unit: 'mm', scope: 'global', library_id: '', used_by: [] }],
		});
		await state.variables.refresh();
		await state.selectModel('lib/box');

		state.linkVariable('lid.lip', 'lip_var');
		expect(state.paramLinks).toEqual({ 'lid.lip': 'lip_var' });
		expect((state.params.lid as { lip: number }).lip).toBe(3);

		// Toggle optional group off: link is removed from active paramLinks.
		state.toggleNullableGroup('lid', lidField, false);
		expect(state.params.lid).toBeNull();
		expect(state.paramLinks).toEqual({});

		// Update the variable while the group is off.
		mockApi.changeVariable.mockResolvedValueOnce({
			ok: true,
			libraries: [],
			variables: [{ name: 'lip_var', value: 6, unit: 'mm', scope: 'global', library_id: '', used_by: [] }],
		});
		await state.variables.change({
			scope: 'global',
			library_id: '',
			action: 'update',
			name: 'lip_var',
			value: 6,
			unit: 'mm',
		});

		// Toggle optional group back on: link is restored with the current variable value (6).
		state.toggleNullableGroup('lid', lidField, true);
		expect(state.paramLinks).toEqual({ 'lid.lip': 'lip_var' });
		expect((state.params.lid as { lip: number }).lip).toBe(6);
	});

	it('re-applies linked variable values on source reload when the linked value matched the old default', async () => {
		const box = makeModel('lib/box');
		mockApi.getModel.mockResolvedValueOnce(makeDetail(box, 40));
		mockApi.getVariables.mockResolvedValueOnce({
			ok: true,
			libraries: [],
			variables: [{ name: 'wall_w', value: 40, unit: 'mm', scope: 'global', library_id: '', used_by: [] }],
		});
		await state.variables.refresh();
		await state.selectModel('lib/box');

		// Link width to wall_w whose value (40) equals the old source default (40).
		state.linkVariable('width', 'wall_w');
		expect(state.params.width).toBe(40);
		expect(state.paramLinks).toEqual({ width: 'wall_w' });

		// Source reload changes the default width from 40 to 50.
		mockApi.listModels.mockResolvedValueOnce({ ok: true, models: [box] });
		mockApi.getModel.mockResolvedValueOnce(makeDetail(box, 50));
		await state.handleFileChanged(box.path);

		expect(state.paramLinks).toEqual({ width: 'wall_w' });
		expect(state.params.width).toBe(40);
	});

	it('updates live values on variable edit, renames live links, and unlinks on delete', async () => {
		const box = makeModel('lib/box');
		mockApi.getModel.mockResolvedValueOnce(makeDetail(box, 50));
		mockApi.getPresets.mockResolvedValue({
			ok: true,
			presets: [{ key: 'base', label: 'Base', description: '', source: 'base', params: { width: 50 } }],
			components: {},
			preferred_key: '',
		});
		mockApi.changeVariable.mockResolvedValueOnce({
			ok: true,
			libraries: [],
			variables: [{ name: 'gap', value: 12, unit: 'mm', scope: 'global', library_id: '', used_by: [] }],
		});
		await state.selectModel('lib/box');
		await state.createAndLinkVariable('width', {
			action: 'create',
			name: 'gap',
			scope: 'global',
			library_id: '',
			value: 12,
			unit: 'mm',
		});
		expect(state.paramLinks).toEqual({ width: 'gap' });
		expect(state.params.width).toBe(12);

		// Live usage includes unsaved link without duplicating saved usages.
		expect(state.liveVariableUsages(state.modelVariables.get('gap')!)).toEqual([
			expect.objectContaining({ model_id: 'lib/box', field_path: 'width', unsaved: true }),
		]);

		// Updating variable value updates open model params and triggers render.
		mockApi.renderModel.mockClear();
		mockApi.changeVariable.mockResolvedValueOnce({
			ok: true,
			libraries: [],
			variables: [{ name: 'gap', value: 18, unit: 'mm', scope: 'global', library_id: '', used_by: [] }],
		});
		await state.variables.change({
			scope: 'global',
			library_id: '',
			action: 'update',
			name: 'gap',
			value: 18,
			unit: 'mm',
		});
		await vi.waitFor(() => expect(state.params.width).toBe(18));
		expect(mockApi.renderModel).toHaveBeenCalled();

		// Renaming updates live paramLinks.
		mockApi.changeVariable.mockResolvedValueOnce({
			ok: true,
			libraries: [],
			variables: [{ name: 'clearance', value: 18, unit: 'mm', scope: 'global', library_id: '', used_by: [] }],
		});
		await state.variables.change({
			scope: 'global',
			library_id: '',
			action: 'rename',
			name: 'gap',
			new_name: 'clearance',
		});
		expect(state.paramLinks).toEqual({ width: 'clearance' });

		// Deleting unlinks live paramLinks while keeping current numeric value.
		mockApi.changeVariable.mockResolvedValueOnce({ ok: true, libraries: [], variables: [] });
		await state.variables.change({ scope: 'global', library_id: '', action: 'delete', name: 'clearance' });
		expect(state.paramLinks).toEqual({});
		expect(state.params.width).toBe(18);
	});

	it('includes links in createPreset payload', async () => {
		const box = makeModel('lib/box');
		mockApi.getModel.mockResolvedValueOnce(makeDetail(box, 50));
		mockApi.getVariables.mockResolvedValueOnce({
			ok: true,
			libraries: [],
			variables: [{ name: 'wall_w', value: 42, unit: 'mm', scope: 'global', library_id: '', used_by: [] }],
		});
		mockApi.createPreset.mockResolvedValueOnce({
			ok: true,
			presets: [
				{
					key: 'custom',
					label: 'Custom',
					description: '',
					source: 'user',
					params: {},
					resolved_links: { width: 'wall_w' },
					resolved_params: { width: 42 },
				},
			],
			components: {},
			preferred_key: '',
			selected_key: 'custom',
			preset_save_scope: 'user',
		});
		await state.variables.refresh();
		await state.selectModel('lib/box');
		state.linkVariable('width', 'wall_w');
		await state.createPreset('Custom', '', 'user', []);
		expect(mockApi.createPreset).toHaveBeenCalledWith(
			'lib/box',
			expect.objectContaining({ links: { width: 'wall_w' } }),
		);
	});

	it('updates open model when a variable linked inside a component preset changes', async () => {
		const box = makeModel('lib/box');
		const fields = [
			{ name: 'width', path: 'width', label: 'Width', type: 'float' as const, default: 50, description: '' },
			{
				name: 'tab',
				path: 'tab',
				label: 'Tab',
				type: 'group' as const,
				description: '',
				component_id: 'lib/tab',
				component_preset: 'linked_tab',
				group_defaults: { size: 10, depth: 5 },
				children: [
					{
						name: 'size',
						path: 'tab.size',
						label: 'Size',
						type: 'float' as const,
						default: 10,
						description: '',
					},
					{
						name: 'depth',
						path: 'tab.depth',
						label: 'Depth',
						type: 'float' as const,
						default: 5,
						description: '',
					},
				],
			},
		];
		const detail = makeDetail(box, 50);
		detail.fields = fields;
		detail.defaults = { width: 50, tab: { size: 10, depth: 5 } };
		detail.presets = [
			{
				key: 'base',
				label: 'Base',
				description: '',
				source: 'base',
				params: {},
				resolved_links: { 'tab.size': 'tab_size' },
				resolved_params: { width: 50, tab: { size: 10, depth: 5 } },
			},
		];
		detail.components = {
			'lib/tab': {
				id: 'lib/tab',
				name: 'Tab',
				library_id: 'lib',
				defaults: { size: 10, depth: 5 },
				fields: fields[1].children!,
				presets: [
					{
						key: 'linked_tab',
						label: 'Linked Tab',
						description: '',
						source: 'user',
						params: {},
						resolved_links: { size: 'tab_size' },
						resolved_params: { size: 10, depth: 5 },
					},
				],
			},
		};
		mockApi.getModel.mockResolvedValueOnce(detail);
		mockApi.getVariables.mockResolvedValueOnce({
			ok: true,
			libraries: [],
			variables: [{ name: 'tab_size', value: 10, unit: 'mm', scope: 'global', library_id: '', used_by: [] }],
		});
		await state.variables.refresh();
		await state.selectModel('lib/box');
		expect(state.paramLinks).toEqual({ 'tab.size': 'tab_size' });
		expect(state.paramsModified).toBe(false);

		// (a) Unmodified model picks up the refreshed component preset value, stays unmodified, and renders.
		mockApi.renderModel.mockClear();
		mockApi.getPresets.mockResolvedValueOnce({
			ok: true,
			presets: [
				{
					key: 'base',
					label: 'Base',
					description: '',
					source: 'base',
					params: {},
					resolved_links: { 'tab.size': 'tab_size' },
					resolved_params: { width: 50, tab: { size: 14, depth: 5 } },
				},
			],
			components: {
				'lib/tab': {
					...detail.components['lib/tab'],
					presets: [
						{
							...detail.components['lib/tab'].presets[0],
							resolved_params: { size: 14, depth: 5 },
						},
					],
				},
			},
			preferred_key: '',
		});
		mockApi.changeVariable.mockResolvedValueOnce({
			ok: true,
			libraries: [],
			variables: [{ name: 'tab_size', value: 14, unit: 'mm', scope: 'global', library_id: '', used_by: [] }],
		});
		await state.variables.change({
			scope: 'global',
			library_id: '',
			action: 'update',
			name: 'tab_size',
			value: 14,
			unit: 'mm',
		});
		await vi.waitFor(() => expect((state.params.tab as { size: number }).size).toBe(14));
		expect(state.paramsModified).toBe(false);
		expect(mockApi.renderModel).toHaveBeenCalled();

		// (b) Modified model preserves manual edits on other fields while updating unedited linked component fields.
		state.updateParam('width', 75, 'immediate');
		expect(state.paramsModified).toBe(true);
		mockApi.renderModel.mockClear();
		mockApi.getPresets.mockResolvedValueOnce({
			ok: true,
			presets: [
				{
					key: 'base',
					label: 'Base',
					description: '',
					source: 'base',
					params: {},
					resolved_links: { 'tab.size': 'tab_size' },
					resolved_params: { width: 50, tab: { size: 20, depth: 5 } },
				},
			],
			components: {
				'lib/tab': {
					...detail.components['lib/tab'],
					presets: [
						{
							...detail.components['lib/tab'].presets[0],
							resolved_params: { size: 20, depth: 5 },
						},
					],
				},
			},
			preferred_key: '',
		});
		mockApi.changeVariable.mockResolvedValueOnce({
			ok: true,
			libraries: [],
			variables: [{ name: 'tab_size', value: 20, unit: 'mm', scope: 'global', library_id: '', used_by: [] }],
		});
		await state.variables.change({
			scope: 'global',
			library_id: '',
			action: 'update',
			name: 'tab_size',
			value: 20,
			unit: 'mm',
		});
		await vi.waitFor(() => expect((state.params.tab as { size: number }).size).toBe(20));
		expect(state.params.width).toBe(75);
		expect(state.paramsModified).toBe(true);
		expect(mockApi.renderModel).toHaveBeenCalled();
	});

	it('undo restores current variable values and tracks variable renames and deletions', async () => {
		const box = makeModel('lib/box');
		mockApi.getModel.mockResolvedValueOnce(makeDetail(box, 50));
		mockApi.getPresets.mockResolvedValue({
			ok: true,
			presets: [{ key: 'base', label: 'Base', description: '', source: 'base', params: { width: 50 } }],
			components: {},
			preferred_key: '',
		});
		mockApi.getVariables.mockResolvedValueOnce({
			ok: true,
			libraries: [],
			variables: [{ name: 'gap', value: 12, unit: 'mm', scope: 'global', library_id: '', used_by: [] }],
		});
		await state.variables.refresh();
		await state.selectModel('lib/box');

		// Link width -> gap (12), then edit width to plain 30 so history holds { width: 12, resolved_links: { width: 'gap' } }.
		state.linkVariable('width', 'gap');
		expect(state.params.width).toBe(12);
		state.updateParam('width', 30, 'immediate');
		expect(state.paramLinks).toEqual({});

		// Update gap to 18 while unlinked, then undo -> should restore link with current value 18 (not stale 12).
		mockApi.changeVariable.mockResolvedValueOnce({
			ok: true,
			libraries: [],
			variables: [{ name: 'gap', value: 18, unit: 'mm', scope: 'global', library_id: '', used_by: [] }],
		});
		await state.variables.change({
			scope: 'global',
			library_id: '',
			action: 'update',
			name: 'gap',
			value: 18,
			unit: 'mm',
		});

		expect(state.undoParams()).toBe(true);
		expect(state.paramLinks).toEqual({ width: 'gap' });
		expect(state.params.width).toBe(18);

		// Edit width again to put the linked snapshot back into past, then rename gap -> clearance.
		state.updateParam('width', 45, 'immediate');
		mockApi.changeVariable.mockResolvedValueOnce({
			ok: true,
			libraries: [],
			variables: [{ name: 'clearance', value: 18, unit: 'mm', scope: 'global', library_id: '', used_by: [] }],
		});
		await state.variables.change({
			scope: 'global',
			library_id: '',
			action: 'rename',
			name: 'gap',
			new_name: 'clearance',
		});

		expect(state.undoParams()).toBe(true);
		expect(state.paramLinks).toEqual({ width: 'clearance' });
		expect(state.params.width).toBe(18);

		// Edit width again so past holds `clearance`, then delete `clearance` -> undo must not resurrect deleted link.
		state.updateParam('width', 60, 'immediate');
		mockApi.changeVariable.mockResolvedValueOnce({ ok: true, libraries: [], variables: [] });
		await state.variables.change({ scope: 'global', library_id: '', action: 'delete', name: 'clearance' });

		expect(state.undoParams()).toBe(true);
		expect(state.paramLinks).toEqual({});
		expect(state.liveLinkErrors).toEqual({});
	});
});
