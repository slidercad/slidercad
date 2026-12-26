import { vi } from 'vitest';
import type { CadViewportController } from '../cadViewer';
import { DEFAULT_ARRANGEMENT } from '../layout';
import type { ConfigResponse, ModelDetailResponse, ModelInfo, ParamsRecord, Preset } from '../types';
import { workspaceLayout } from '../workspaceLayout.svelte';

/** Stands in for the API client's calls, in files that have `vi.mock('./api', mockedApi)` in the form below. */
export const mockApi = {
	getConfig: vi.fn(),
	saveConfig: vi.fn(),
	saveAppearance: vi.fn(async () => {}),
	listModels: vi.fn(),
	getModel: vi.fn(),
	renderModel: vi.fn(),
	evaluateDynamic: vi.fn(),
	cancelRender: vi.fn(),
	exportModel: vi.fn(),
	getPresets: vi.fn(),
	createPreset: vi.fn(),
	updatePreset: vi.fn(),
	revertPreset: vi.fn(),
	movePresetToLibrary: vi.fn(),
	setPresetVerification: vi.fn(),
	deletePreset: vi.fn(),
	renamePreset: vi.fn(),
	renameModel: vi.fn(),
	setPreferredPreset: vi.fn(),
	setModelTags: vi.fn(),
	updateModelDefaults: vi.fn(),
	scaffoldModel: vi.fn(),
	createFolder: vi.fn(),
	getFolderContents: vi.fn(),
	deleteFolder: vi.fn(),
	openInEditor: vi.fn(),
	revealFile: vi.fn(),
	openInSlicer: vi.fn(),
	subscribeEvents: vi.fn(() => () => {}),
	getSkillsStatus: vi.fn(),
	dismissSkillUpdate: vi.fn(),
	getAppUpdateStatus: vi.fn(),
	dismissAppUpdate: vi.fn(),
	getLibrariesStatus: vi.fn(),
	adoptLibrary: vi.fn(),
	updateLibrary: vi.fn(),
	installLibrarySource: vi.fn(),
	transferLibraryFiles: vi.fn(),
};

/** `vi.mock('./api', async () => (await import('./testing/studio')).mockedApi());` */
export async function mockedApi() {
	return { ...(await vi.importActual<typeof import('../api')>('../api')), ...mockApi };
}

/** A model with a folder of its own: `lib/box` is /lib/box/box.py. `parts` replaces some of it. */
export function makeModel(id: string, parts: Partial<ModelInfo> = {}): ModelInfo {
	const [libraryId, ...path] = id.split('/');
	const localId = path.join('/');
	return {
		id,
		local_id: localId,
		library_id: libraryId,
		library_name: 'Lib',
		folders: [],
		folder_labels: [],
		name: localId,
		path: `/${libraryId}/${localId}/${localId}.py`,
		rel_path: `${localId}/${localId}.py`,
		parametric: true,
		description: '',
		params_class: 'Params',
		entrypoint: `create_${localId}`,
		dir: `/${libraryId}/${localId}`,
		...parts,
	};
}

function basePreset(params: ParamsRecord = {}): Preset {
	return { key: 'base', label: 'Base', description: '', source: 'base', params };
}

/** A model whose one parameter is its width. */
export function makeDetail(model: ModelInfo, width: number, preferredKey = ''): ModelDetailResponse {
	return {
		ok: true,
		model,
		fields: [{ name: 'width', path: 'width', label: 'Width', type: 'float', default: width, description: '' }],
		defaults: { width },
		presets: [basePreset({ width })],
		components: {},
		preferred_key: preferredKey,
	};
}

/** The server's answer with the settings it has now. */
function makeConfigResponse(config: Partial<ConfigResponse['config']> = {}): ConfigResponse {
	return {
		config: { libraries: [], python_path: '', export_dir: '', theme: 'slider-dark', ...config },
		needs_onboarding: false,
		has_desktop: true,
		updates_check_enabled: true,
		os: 'linux',
		version: 'v1.0.0',
		resolved_python: '/venv/bin/python',
		worker_running: true,
		worker_error: '',
	};
}

/** A 3D view that draws nothing, with `parts` of it replaced. */
export function makeViewport(parts: Partial<CadViewportController> = {}): CadViewportController {
	return {
		setTheme: vi.fn(),
		clear: vi.fn(),
		renderShapes: vi.fn(),
		getShowReference: () => true,
		getShowReferenceEdges: () => true,
		getReferenceEdgeOpacity: () => 0.2,
		setReferenceVisibility: vi.fn(),
		setReferenceOpacities: vi.fn(),
		setReferenceEdges: vi.fn(),
		setReferenceEdgeOpacity: vi.fn(),
		...parts,
	} as unknown as CadViewportController;
}

/** Puts the README back in a tab behind the parameters, with room to move it. */
export function resetPanes(): void {
	workspaceLayout.width = 1600;
	workspaceLayout.setArrangement(DEFAULT_ARRANGEMENT);
	workspaceLayout.show('params');
}
