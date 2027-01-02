import { vi } from 'vitest';
import type { CadViewportController } from '../cadViewer';
import type {
	GitFileChange,
	GitFileStatus,
	GitLibraryStatus,
	GitOverviewResponse,
	HelperInfo,
	ModelDetailResponse,
	ModelInfo,
	RefactorPreview,
	ParamsRecord,
	Preset,
	VariablesResponse,
} from '../types';
import { workspaceLayout } from '../workspaceLayout.svelte';
import { TABBED_ARRANGEMENT } from './arrangements';

/** Stands in for the API client's calls, in files that have `vi.mock('./api', mockedApi)` in the form below. */
export const mockApi = {
	getConfig: vi.fn(),
	saveConfig: vi.fn(),
	saveAppearance: vi.fn(async () => {}),
	listModels: vi.fn(),
	getModel: vi.fn(),
	renderModel: vi.fn(),
	closeModel: vi.fn(async () => ({ ok: true })),
	evaluateDynamic: vi.fn(),
	cancelRender: vi.fn(),
	getBuildOutput: vi.fn(),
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
	previewRefactor: vi.fn(),
	applyRefactor: vi.fn(),
	getItemContents: vi.fn(),
	deleteItem: vi.fn(),
	copyItem: vi.fn(),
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
	getGitOverview: vi.fn(async (): Promise<GitOverviewResponse> => ({ libraries: [] })),
	getLibraryGitStatus: vi.fn(),
	getLibraryGitDiff: vi.fn(),
	commitLibraryGit: vi.fn(),
	fetchLibraryGit: vi.fn(),
	pullLibraryGit: vi.fn(),
	pushLibraryGit: vi.fn(),
	syncLibraryGit: vi.fn(),
	getVariables: vi.fn(async (): Promise<VariablesResponse> => ({ ok: true, variables: [] })),
	createVariable: vi.fn(async (): Promise<VariablesResponse> => ({ ok: true, variables: [] })),
	updateVariable: vi.fn(async (): Promise<VariablesResponse> => ({ ok: true, variables: [] })),
	renameVariable: vi.fn(async (): Promise<VariablesResponse> => ({ ok: true, variables: [] })),
	deleteVariable: vi.fn(async (): Promise<VariablesResponse> => ({ ok: true, variables: [] })),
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
		entrypoint: 'create',
		dir: `/${libraryId}/${localId}`,
		...parts,
	};
}

/** A helper by its path in a library: `makeHelper('lib', 'helpers/screws.py')`. */
export function makeHelper(libraryId: string, relPath: string, parts: Partial<HelperInfo> = {}): HelperInfo {
	const folders = relPath.split('/').slice(0, -1);
	const localId = relPath.replace(/\.py$/, '');
	return {
		id: `${libraryId}/${localId}`,
		local_id: localId,
		library_id: libraryId,
		library_name: 'Lib',
		folders,
		folder_labels: folders,
		name: localId.split('/').pop()!,
		path: `/${libraryId}/${relPath}`,
		rel_path: relPath,
		description: '',
		dir: `/${[libraryId, ...folders].join('/')}`,
		...parts,
	};
}

/** A clean clone on main with nothing to push or pull, with `parts` of it replaced. */
export function makeGitStatus(parts: Partial<GitLibraryStatus> = {}): GitLibraryStatus {
	return {
		library_id: 'lib',
		library_name: 'Lib',
		read_only: false,
		is_git_repo: true,
		git_available: true,
		nested_in_repo: false,
		branch: 'main',
		detached: false,
		unborn: false,
		upstream: 'origin/main',
		ahead: 0,
		behind: 0,
		changes: [],
		commits: [],
		...parts,
	};
}

export function makeGitChange(path: string, status: GitFileStatus = 'modified'): GitFileChange {
	return { path, status, staged: false, unstaged: true };
}

/** What moving lib/box.py to parts/ would do, with no import to change. */
export function makeRefactorPreview(parts: Partial<RefactorPreview> = {}): RefactorPreview {
	return {
		ok: true,
		can_apply: true,
		changed: true,
		source_path: 'box.py',
		target_path: 'parts/box.py',
		target_library_id: 'lib',
		target_library_name: 'Lib',
		moved_models: [],
		companion_files: [],
		rewrites: [],
		read_only_importers: [],
		unrewritable: [],
		imports_checked: true,
		fingerprint: 'abc',
		user_presets_count: 0,
		...parts,
	};
}

/** What happy-dom lacks of a dialog. */
export function supportDialogs(): void {
	HTMLDialogElement.prototype.showModal ??= function (this: HTMLDialogElement) {
		this.open = true;
	};
	HTMLDialogElement.prototype.close ??= function (this: HTMLDialogElement) {
		this.open = false;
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
		layouts: [],
		presets: [basePreset({ width })],
		components: {},
		preferred_key: preferredKey,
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
	workspaceLayout.setArrangement(TABBED_ARRANGEMENT);
	workspaceLayout.show('params');
}
