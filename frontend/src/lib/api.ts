import type {
	BuildOutputResponse,
	CancelRenderRequest,
	CancelRenderResponse,
	AdoptLibraryRequest,
	AppearanceUpdate,
	AppUpdateStatus,
	ApplyRefactorRequest,
	CliStatus,
	CompleteSetupRequest,
	ConfigResponse,
	ConfigUpdate,
	CopyItemRequest,
	CopyItemResponse,
	CreateFolderRequest,
	CreateFolderResponse,
	CreatePresetRequest,
	VariableEdit,
	VariableImpact,
	VariableRequest,
	MovePresetRequest,
	DeleteFolderRequest,
	DeleteItemRequest,
	DiagnosticsReport,
	DiagnosticsSaveRequest,
	DiagnosticsSaveResponse,
	DialogRequest,
	DialogResponse,
	DismissUpdateRequest,
	DownloadStarterRequest,
	DynamicRequest,
	DynamicResponse,
	ErrorResponse,
	ExportFormat,
	ExportOptions,
	ExportRequest,
	ExportResult,
	FolderContents,
	GitActionResponse,
	GitCommitRequest,
	GitDiffResponse,
	GitLibraryStatus,
	GitOverviewResponse,
	InitContextRequest,
	InstallEnvRequest,
	InstallLibraryRequest,
	InstallLibraryResponse,
	ItemContents,
	LayoutsUpdate,
	LibrariesStatusResponse,
	Library,
	LibraryAdoptResponse,
	LibraryUpdateResponse,
	ModelDetailResponse,
	ModelsResponse,
	ModelTagsRequest,
	ModelTagsResponse,
	OkResponse,
	OpenModelReport,
	OpenURLRequest,
	PageError,
	ParamsRecord,
	PathEvent,
	PathRequest,
	PreferredPresetRequest,
	PreferredPresetResponse,
	PresetsResponse,
	PresetVerificationRequest,
	ReadmeResponse,
	ReadOnlyLibraryChange,
	RefactorPreview,
	RefactorRequest,
	RefactorResult,
	RenameModelRequest,
	RenameModelResponse,
	RenamePresetRequest,
	RenamePresetResponse,
	RenderRequest,
	RenderResponse,
	ResolvedLibrarySource,
	Result,
	SavedLayout,
	SavePresetResponse,
	ScaffoldRequest,
	ScaffoldResponse,
	SetupDefaultsResponse,
	SetupDownloadResponse,
	SetupInspectDirResponse,
	SetupInstallEnvResponse,
	SetupLogEvent,
	SetupProbeRequest,
	SetupProbeResponse,
	SetupProgressEvent,
	SetupUpgradePreviewResponse,
	SkillChangeResponse,
	SkillInstallCustomResponse,
	SkillInstallRequest,
	SkillInstallResponse,
	SkillRemoveRequest,
	SkillsStatusResponse,
	Stoppable,
	TransferFilesRequest,
	TransferFilesResponse,
	UpdateCheck,
	UpdateDefaultsRequest,
	UpdateDefaultsResponse,
	UpdateLibraryRequest,
	UpdatePresetRequest,
	UpgradePreviewRequest,
	VariablesResponse,
	WindowState,
	WorkerErrorEvent,
} from './types';
import { downloadBlob } from './download';

export class ApiRequestError extends Error {
	status: number;
	code?: string;
	traceback?: string;
	summary?: string;
	stage?: string;
	output?: string;

	constructor(
		message: string,
		status: number,
		code?: string,
		traceback?: string,
		summary?: string,
		stage?: string,
		output?: string,
	) {
		super(message);
		this.name = 'ApiRequestError';
		this.status = status;
		this.code = code;
		this.traceback = traceback;
		this.summary = summary;
		this.stage = stage;
		this.output = output;
	}
}

/** Every request goes through here. One with a body sends it as JSON, which the server asks of all but GET and DELETE. */
function send(method: string, url: string, body?: unknown, signal?: AbortSignal): Promise<Response> {
	const json = { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) };
	return fetch(url, { method, cache: 'no-store', signal, ...(body === undefined ? {} : json) });
}

/** What the server says went wrong, or nothing when the answer is not its JSON. */
function readFailure(text: string): Partial<Omit<ErrorResponse, 'ok'>> {
	let answer: unknown;
	try {
		answer = JSON.parse(text);
	} catch {
		return {};
	}
	const fields = (answer ?? {}) as Record<string, unknown>;
	const textOf = (name: string) => (typeof fields[name] === 'string' ? fields[name] : undefined);
	return {
		error: textOf('error'),
		code: textOf('code'),
		traceback: textOf('traceback'),
		summary: textOf('summary'),
		stage: textOf('stage'),
		output: textOf('output'),
	};
}

/** Sends a request and reads the answer's JSON, undefined when it has none. Throws an ApiRequestError when it failed. */
async function request<T>(method: string, url: string, body?: unknown, signal?: AbortSignal): Promise<T> {
	return readResponse(await send(method, url, body, signal), url);
}

async function readResponse<T>(res: Response, url: string): Promise<T> {
	const text = await res.text();
	if (!res.ok) {
		const { error, code, traceback, summary, stage, output } = readFailure(text);
		const message = error || (text ? `HTTP ${res.status}: ${text}` : `Request failed (${res.status})`);
		throw new ApiRequestError(message, res.status, code, traceback, summary, stage, output);
	}
	if (!text) return undefined as T;
	try {
		return JSON.parse(text) as T;
	} catch {
		throw new ApiRequestError(`Invalid JSON response from ${url}`, res.status);
	}
}

function get<T>(url: string, signal?: AbortSignal): Promise<T> {
	return request('GET', url, undefined, signal);
}

function post<T>(url: string, body: unknown = {}, signal?: AbortSignal): Promise<T> {
	return request('POST', url, body, signal);
}

function modelUrl(modelId: string, rest = ''): string {
	return `/api/models/${encodeURIComponent(modelId)}${rest}`;
}

function presetUrl(modelId: string, key: string, rest = ''): string {
	return modelUrl(modelId, `/presets/${encodeURIComponent(key)}${rest}`);
}

function libraryUrl(libraryId: string, rest: string): string {
	return `/api/libraries/${encodeURIComponent(libraryId)}${rest}`;
}

function withCheck(url: string, check?: UpdateCheck): string {
	return check ? `${url}?check=${check}` : url;
}

export function getConfig(): Promise<ConfigResponse> {
	return get('/api/config');
}

export function saveConfig(
	libraries: Library[],
	pythonPath: string,
	exportDir: string,
	extra?: Omit<ConfigUpdate, 'libraries' | 'python_path' | 'export_dir'>,
): Promise<ConfigResponse> {
	const update = { libraries, python_path: pythonPath, export_dir: exportDir, ...extra };
	return post('/api/config', update satisfies ConfigUpdate);
}

/** Saves how the app looks. Anything left out of `change` keeps its value. */
export function saveAppearance(change: AppearanceUpdate): Promise<void> {
	return post('/api/config/appearance', change);
}

/** Saves the user's own pane layouts, all of them at once. */
export function saveLayouts(layouts: SavedLayout[]): Promise<void> {
	return post('/api/config/layouts', { layouts } satisfies LayoutsUpdate);
}

export function getSetupDefaults(): Promise<SetupDefaultsResponse> {
	return get('/api/setup/defaults');
}

export function inspectSetupDir(path: string): Promise<SetupInspectDirResponse> {
	return post('/api/setup/inspect-dir', { path } satisfies PathRequest);
}

export function probeSetup(libraryRoots: string[], pythonPath = ''): Promise<SetupProbeResponse> {
	return post('/api/setup/probe', {
		library_roots: libraryRoots,
		python_path: pythonPath,
	} satisfies SetupProbeRequest);
}

/** Downloads the official starter library into `targetDir`; the server decides what is fetched. */
export function downloadStarterProject(targetDir: string): Promise<Stoppable<SetupDownloadResponse>> {
	return post('/api/setup/download-project', { target_dir: targetDir } satisfies DownloadStarterRequest);
}

/** Creates (or reuses) a folder for the user's own models, with an AGENTS.md for agents. */
export function createLibrary(path: string): Promise<SetupInspectDirResponse> {
	return post('/api/setup/create-library', { path } satisfies PathRequest);
}

/** Dry-runs an upgrade of build123d and ocp_tessellate in the managed environment. Changes nothing. */
export function previewEnvUpgrade(libraryRoots: string[]): Promise<Stoppable<SetupUpgradePreviewResponse>> {
	const preview = { library_roots: libraryRoots } satisfies UpgradePreviewRequest;
	return post('/api/setup/upgrade-preview', preview);
}

/** With `upgrade`, moves build123d and ocp_tessellate to newer versions instead of keeping what is installed. */
export function installSetupEnv(payload: InstallEnvRequest): Promise<Stoppable<SetupInstallEnvResponse>> {
	return post('/api/setup/install-env', payload);
}

export function cancelSetupTask(): Promise<void> {
	return post('/api/setup/cancel');
}

export function completeSetup(payload: CompleteSetupRequest): Promise<ConfigResponse> {
	return post('/api/setup/complete', payload);
}

export function browseProject(current = ''): Promise<DialogResponse> {
	return post('/api/dialogs/project', { current } satisfies DialogRequest);
}

export function browsePython(current = ''): Promise<DialogResponse> {
	return post('/api/dialogs/python', { current } satisfies DialogRequest);
}

export function browseExportDir(current = ''): Promise<DialogResponse> {
	return post('/api/dialogs/export-dir', { current } satisfies DialogRequest);
}

export function windowMinimize(): Promise<void> {
	return post('/api/window/minimize');
}

export function windowToggleMaximize(): Promise<WindowState> {
	return post('/api/window/toggle-maximize');
}

export function windowState(): Promise<WindowState> {
	return get('/api/window/state');
}

export function windowClose(): Promise<void> {
	return post('/api/window/close');
}

/** Stops the worker, and answers with what the build called `buildId` had printed. */
export function cancelRender(buildId = ''): Promise<CancelRenderResponse> {
	return post('/api/render/cancel', (buildId ? { build_id: buildId } : {}) satisfies CancelRenderRequest);
}

/** What a build that is still going on has printed so far. */
export function getBuildOutput(buildId: string, signal?: AbortSignal): Promise<BuildOutputResponse> {
	return get(`/api/render/${encodeURIComponent(buildId)}/output`, signal);
}

export function scaffoldModel(payload: ScaffoldRequest): Promise<ScaffoldResponse> {
	return post('/api/models/scaffold', payload);
}

export function openInEditor(path: string): Promise<OkResponse> {
	return post('/api/desktop/open-editor', { path } satisfies PathRequest);
}

export function revealFile(path: string): Promise<OkResponse> {
	return post('/api/desktop/reveal-file', { path } satisfies PathRequest);
}

export function openInSlicer(path: string): Promise<OkResponse> {
	return post('/api/desktop/open-slicer', { path } satisfies PathRequest);
}

export function listModels(): Promise<ModelsResponse & Result> {
	return get('/api/models');
}

/** Renders the README.md in a library folder: `dir` is its slash path from the root, '' for the library's own. */
export function getReadme(libraryId: string, dir: string): Promise<ReadmeResponse> {
	return get(libraryUrl(libraryId, `/readme?dir=${encodeURIComponent(dir)}`));
}

export function getModel(modelId: string): Promise<ModelDetailResponse & Result> {
	return get(modelUrl(modelId));
}

export interface RenderOptions {
	/** Builds the reference geometry too. */
	preview?: boolean;
	/** The key of the export layout to draw, '' for the assembled parts. */
	layout?: string;
	/** Answers without the reference geometry when that is slow to build. */
	deferReference?: boolean;
	/** The keys of the meshes the page has, which the answer leaves out. */
	knownMeshes?: string[];
	/** Reads the model's files again and uses nothing that was made before. */
	fromScratch?: boolean;
	/** What getBuildOutput and cancelRender find this build by: see newBuildId. */
	buildId?: string;
}

/** Builds a model for the 3D view, assembled and with its reference geometry unless `options` say otherwise. */
export function renderModel(
	modelId: string,
	params: ParamsRecord,
	{
		preview = true,
		layout = '',
		deferReference = false,
		knownMeshes = [],
		fromScratch = false,
		buildId = '',
	}: RenderOptions = {},
	signal?: AbortSignal,
): Promise<RenderResponse> {
	const render = {
		params,
		...(preview ? {} : { include_preview: false }),
		...(layout ? { layout } : {}),
		...(deferReference ? { defer_reference: true } : {}),
		...(knownMeshes.length > 0 ? { known_meshes: knownMeshes } : {}),
		...(fromScratch ? { from_scratch: true } : {}),
		...(buildId ? { build_id: buildId } : {}),
	} satisfies RenderRequest;
	return post(modelUrl(modelId, '/render'), render, signal);
}

/** Lets the worker forget a model that is no longer open, to free its memory. */
export function closeModel(modelId: string): Promise<OkResponse> {
	return post(modelUrl(modelId, '/close'));
}

/** Says which model is on screen, for `slidercad-cli show --current`. Desktop only. */
export function reportOpenModel(report: OpenModelReport): Promise<void> {
	return request('PUT', '/api/open-model', report);
}

/** What the model's functions say about the current values: limits, visibility and fitting presets. */
export function evaluateDynamic(
	modelId: string,
	params: ParamsRecord,
	specPresets: Record<string, Record<string, ParamsRecord>>,
	signal?: AbortSignal,
): Promise<DynamicResponse> {
	const request = { params, spec_presets: specPresets } satisfies DynamicRequest;
	return post(modelUrl(modelId, '/dynamic'), request, signal);
}

function parseContentDispositionFilename(header: string | null, fallback: string): string {
	if (!header) return fallback;
	const match = /filename="([^"]+)"/i.exec(header) || /filename=([^;\s]+)/i.exec(header);
	return match && match[1] ? match[1] : fallback;
}

/** Exports to a file: on this computer in the desktop app, or as the browser's own download. */
export async function exportModel(
	modelId: string,
	params: ParamsRecord,
	format: ExportFormat,
	hasDesktop: boolean,
	options: ExportOptions = {},
): Promise<ExportResult> {
	const url = modelUrl(modelId, '/export');
	const payload = { params, format, ...options } satisfies ExportRequest;
	if (hasDesktop) return post(url, payload);

	const res = await send('POST', url, payload);
	if (!res.ok) {
		const text = await res.text();
		const failure = readFailure(text);
		return { ok: false, ...failure, error: failure.error || text || `Export failed (${res.status})` };
	}
	const blob = await res.blob();
	const safeStem = (options.filename?.trim() || modelId).replace(/[/:\\]+/g, '_');
	const extension = options.separate_files ? 'zip' : format;
	const fallback = `${safeStem}.${extension}`;
	const filename = parseContentDispositionFilename(res.headers.get('Content-Disposition'), fallback);
	downloadBlob(blob, filename);
	const outdated = res.headers.has('X-SliderCAD-View-Outdated');
	return {
		ok: true,
		cancelled: false,
		path: filename,
		size: blob.size,
		...(outdated ? { view_outdated: true } : {}),
	};
}

export function getPresets(modelId: string): Promise<PresetsResponse> {
	return get(modelUrl(modelId, '/presets'));
}

/** Adds a new preset; a name already in use is refused with 409 `preset_exists`. */
export function createPreset(modelId: string, payload: CreatePresetRequest): Promise<SavePresetResponse> {
	return post(modelUrl(modelId, '/presets'), payload);
}

/**
 * Saves the current values into an existing preset. In `user` scope on a library or base preset
 * this saves the user's customizations over it.
 */
export function updatePreset(modelId: string, key: string, payload: UpdatePresetRequest): Promise<SavePresetResponse> {
	return request('PUT', presetUrl(modelId, key), payload);
}

/** Moves a preset of the user's own into the library's presets file. */
export function movePresetToLibrary(
	modelId: string,
	key: string,
	payload: MovePresetRequest = {},
): Promise<SavePresetResponse> {
	return post(presetUrl(modelId, key, '/move-to-library'), payload);
}

/** Drops the user's changes to a library or base preset. */
export function revertPreset(modelId: string, key: string): Promise<SavePresetResponse> {
	return request('DELETE', presetUrl(modelId, key, '/user-layer'));
}

export function setPresetVerification(
	modelId: string,
	key: string,
	payload: PresetVerificationRequest,
): Promise<PresetsResponse> {
	return request('PUT', presetUrl(modelId, key, '/verification'), payload);
}

export function deletePreset(modelId: string, key: string, scope: string): Promise<PresetsResponse> {
	return request('DELETE', presetUrl(modelId, key, `?scope=${encodeURIComponent(scope)}`));
}

export function renamePreset(
	modelId: string,
	key: string,
	payload: RenamePresetRequest,
): Promise<RenamePresetResponse> {
	return request('PATCH', presetUrl(modelId, key), payload);
}

export function setPreferredPreset(modelId: string, key: string): Promise<PreferredPresetResponse> {
	return post(modelUrl(modelId, '/presets/preferred'), { key } satisfies PreferredPresetRequest);
}

export function updateModelDefaults(modelId: string, payload: UpdateDefaultsRequest): Promise<UpdateDefaultsResponse> {
	return post(modelUrl(modelId, '/update-defaults'), payload);
}

export function renameModel(modelId: string, payload: RenameModelRequest): Promise<RenameModelResponse> {
	return post(modelUrl(modelId, '/rename'), payload);
}

export function setModelTags(modelId: string, tags: string[], scope?: 'library' | 'user'): Promise<ModelTagsResponse> {
	return request('PUT', modelUrl(modelId, '/tags'), { tags, scope } satisfies ModelTagsRequest);
}

// ---------------------------------------------------------------------------
// Variables

export function getVariables(): Promise<VariablesResponse> {
	return get('/api/variables');
}

/** A shared edit can answer with a new preview if the confirmed files have changed. */
export async function changeVariable(
	edit: VariableEdit,
	options: Pick<VariableRequest, 'dry_run' | 'expected_plan'> = {},
): Promise<VariablesResponse | VariableImpact> {
	const { action, name, ...fields } = edit;
	const payload = { ...fields, ...options };
	const url = '/api/variables/' + encodeURIComponent(name);
	const method = { create: 'POST', update: 'PUT', rename: 'PATCH', delete: 'DELETE', promote: 'POST' }[action];
	let target = url;
	if (action === 'delete') {
		const query = new URLSearchParams();
		for (const [key, value] of Object.entries(payload)) query.set(key, String(value));
		target += '?' + query;
	} else if (action === 'create') target = '/api/variables';
	else if (action === 'promote') target += '/promote';
	const body = action === 'delete' ? undefined : action === 'create' ? { name, ...payload } : payload;
	const response = await send(method, target, body);
	if (response.status === 409 || response.status === 422) {
		const impact = (await response
			.clone()
			.json()
			.catch(() => null)) as VariableImpact | null;
		if (impact?.plan) return impact;
	}
	return readResponse(response, target);
}

/** The libraries that are in a git repository, without their commits. Desktop only, as is all that runs git. */
export function getGitOverview(): Promise<GitOverviewResponse> {
	return get('/api/git/status');
}

export function getLibraryGitStatus(libraryId: string): Promise<GitLibraryStatus> {
	return get(libraryUrl(libraryId, '/git/status'));
}

/** How a changed file differs from the last commit. `relPath` is relative to the library. */
export function getLibraryGitDiff(libraryId: string, relPath: string): Promise<GitDiffResponse> {
	return get(libraryUrl(libraryId, `/git/diff?path=${encodeURIComponent(relPath)}`));
}

export function commitLibraryGit(libraryId: string, req: GitCommitRequest): Promise<GitActionResponse> {
	return post(libraryUrl(libraryId, '/git/commit'), req);
}

export function fetchLibraryGit(libraryId: string): Promise<GitActionResponse> {
	return post(libraryUrl(libraryId, '/git/fetch'));
}

/** Moves the branch forward to its upstream. Git refuses when that would need a merge. */
export function pullLibraryGit(libraryId: string): Promise<GitActionResponse> {
	return post(libraryUrl(libraryId, '/git/pull'));
}

export function pushLibraryGit(libraryId: string): Promise<GitActionResponse> {
	return post(libraryUrl(libraryId, '/git/push'));
}

/** Pulls and then pushes. The `stage` of an error is the half that failed. */
export function syncLibraryGit(libraryId: string): Promise<GitActionResponse> {
	return post(libraryUrl(libraryId, '/git/sync'));
}

interface SSEHandlers {
	onFileChanged: (path: string) => void;
	onPresetsChanged: (path: string) => void;
	onVariablesChanged?: (path: string) => void;
	onWorkerError: (error: string) => void;
	onReadOnlyLibraryChanged: (event: ReadOnlyLibraryChange) => void;
	onReadmeChanged: () => void;
	/** A folder with no model in it appeared or went. */
	onFoldersChanged: () => void;
	onSetupProgress: (event: SetupProgressEvent) => void;
	onSetupLog: (event: SetupLogEvent) => void;
	/** The connection is back, so events in between may have been missed. */
	onReconnect: () => void;
}

const SSE_RETRY_MS = 3000;

/** Listens to the server's events, connecting again whenever the connection is lost. Call the result to stop. */
export function subscribeEvents(handlers: SSEHandlers): () => void {
	let closed = false;
	let source: EventSource | undefined;
	let reconnectTimer: ReturnType<typeof setTimeout> | undefined;
	let hasConnectedOnce = false;

	const connect = () => {
		let opened = false;
		source = new EventSource('/events');

		const handleOpen = () => {
			if (closed || opened) return;
			opened = true;
			if (hasConnectedOnce) handlers.onReconnect();
			hasConnectedOnce = true;
		};
		source.onopen = handleOpen;
		source.addEventListener('connected', handleOpen);
		source.onerror = () => {
			source?.close();
			if (closed) return;
			clearTimeout(reconnectTimer);
			reconnectTimer = setTimeout(connect, SSE_RETRY_MS);
		};

		const on = <T>(name: string, handle: (data: T) => void) =>
			source?.addEventListener(name, (evt: MessageEvent<string>) => handle(JSON.parse(evt.data) as T));
		on<PathEvent>('file-changed', ({ path }) => handlers.onFileChanged(path));
		on<PathEvent>('presets-changed', ({ path }) => handlers.onPresetsChanged(path));
		on<PathEvent>('variables-changed', ({ path }) => handlers.onVariablesChanged?.(path));
		on('readme-changed', handlers.onReadmeChanged);
		on('folders-changed', handlers.onFoldersChanged);
		on('readonly-library-changed', handlers.onReadOnlyLibraryChanged);
		on<WorkerErrorEvent>('worker-error', ({ error }) => handlers.onWorkerError(error));
		on('setup-progress', handlers.onSetupProgress);
		on('setup-log', handlers.onSetupLog);
	};

	connect();

	return () => {
		closed = true;
		clearTimeout(reconnectTimer);
		source?.close();
	};
}

// ---------------------------------------------------------------------------
// Agent skill install & library AI context
// ---------------------------------------------------------------------------

export function getSkillsStatus(): Promise<SkillsStatusResponse> {
	return get('/api/skills/status');
}

export interface SkillInstallOptions {
	/** Targets whose copy with local changes may be replaced; any other such copy fails the request. */
	replaceIds?: string[];
	/** Of those, the ones to copy into SliderCAD's config folder first. */
	backupIds?: string[];
}

/**
 * Installs or updates the bundled skill for the given targets. The backend
 * validates every target before writing any, so this either installs all of
 * them or fails as a whole with an ApiRequestError.
 */
export function installSkills(
	targetIds: string[],
	{ replaceIds = [], backupIds = [] }: SkillInstallOptions = {},
): Promise<SkillInstallResponse> {
	return post('/api/skills/install', {
		target_ids: targetIds,
		replace_ids: replaceIds,
		backup_ids: backupIds,
	} satisfies SkillInstallRequest);
}

/**
 * Installs into a folder chosen in a native dialog. The path never comes from
 * the client, and a copy with local changes there is tracked, not replaced.
 */
export function installSkillCustom(): Promise<SkillInstallCustomResponse> {
	return post('/api/skills/install-custom');
}

/** Stops tracking a custom skill folder by its server-issued ID without deleting files on disk. */
export function removeSkillCustom(targetId: string): Promise<SkillChangeResponse> {
	return post('/api/skills/custom/remove', { target_id: targetId } satisfies SkillRemoveRequest);
}

/** Hides the skill-update notice until the embedded skill changes again. */
export function dismissSkillUpdate(): Promise<SkillChangeResponse> {
	return post('/api/skills/dismiss-update');
}

// ---------------------------------------------------------------------------
// Library updates
// ---------------------------------------------------------------------------

/** Each configured library's upstream and update state; `check` says whether GitHub may be asked. */
export function getLibrariesStatus(check?: UpdateCheck): Promise<LibrariesStatusResponse> {
	return get(withCheck('/api/libraries/status', check));
}

/** The latest commit of a GitHub repository, for the install confirmation. Desktop mode only. */
export function resolveLibrarySource(source: string): Promise<ResolvedLibrarySource> {
	return get(`/api/libraries/resolve-source?source=${encodeURIComponent(source)}`);
}

/** Installs a library from GitHub at an approved commit, or adds one already downloaded. Desktop mode only. */
export function installLibrarySource(req: InstallLibraryRequest): Promise<Stoppable<InstallLibraryResponse>> {
	return post('/api/libraries/install-source', req);
}

/** Starts tracking an untracked library if its files match `commit` exactly. Desktop mode only. */
export function adoptLibrary(id: string, commit: string): Promise<Stoppable<LibraryAdoptResponse>> {
	return post(libraryUrl(id, '/adopt'), { commit } satisfies AdoptLibraryRequest);
}

/**
 * Replaces a downloaded library with exactly `commit`. Local edits block it
 * unless `discard_modified` is set; `force` lets it replace a library that is
 * not read-only. Desktop mode only.
 */
export function updateLibrary(id: string, opts: UpdateLibraryRequest): Promise<Stoppable<LibraryUpdateResponse>> {
	return post(libraryUrl(id, '/update'), opts);
}

/**
 * Copies model files (with their presets files) from one library into a writable
 * one, pointing their imports at the library they came from. With `delete_source`
 * the originals are removed: a move. All or nothing.
 */
export function transferLibraryFiles(libraryId: string, req: TransferFilesRequest): Promise<TransferFilesResponse> {
	return post(libraryUrl(libraryId, '/transfer-files'), req);
}

// ---------------------------------------------------------------------------
// slidercad-cli command
// ---------------------------------------------------------------------------

export function getCliStatus(): Promise<CliStatus> {
	return get('/api/cli');
}

/** Links slidercad-cli into /usr/local/bin; macOS asks for an administrator password. */
export function installCli(): Promise<CliStatus> {
	return post('/api/cli/install');
}

// ---------------------------------------------------------------------------
// Release update notice
// ---------------------------------------------------------------------------

/** Latest SliderCAD release; `check` says whether GitHub may be asked. */
export function getAppUpdateStatus(check?: UpdateCheck): Promise<AppUpdateStatus> {
	return get(withCheck('/api/updates/status', check));
}

/** Clears the update badge for `version` until a newer release appears. */
export function dismissAppUpdate(version: string): Promise<AppUpdateStatus> {
	return post('/api/updates/dismiss', { version } satisfies DismissUpdateRequest);
}

/** Opens a release or compare page in the default browser. Desktop mode only. */
export function openExternalUrl(url: string): Promise<OkResponse> {
	return post('/api/desktop/open-url', { url } satisfies OpenURLRequest);
}

/** Builds the diagnostics report. The server keeps the latest one for saveDiagnostics. */
export function getDiagnosticsReport(): Promise<DiagnosticsReport> {
	return get('/api/diagnostics/report');
}

/** Saves that report where the user chooses. Desktop mode only; a browser downloads the text it has. */
export function saveDiagnostics(id: string): Promise<DiagnosticsSaveResponse> {
	return post('/api/diagnostics/save', { id } satisfies DiagnosticsSaveRequest);
}

/** Desktop mode only. */
export function openLogFolder(): Promise<OkResponse> {
	return post('/api/diagnostics/open-folder');
}

export function reportPageError(error: PageError): Promise<OkResponse> {
	return post('/api/diagnostics/page-error', error);
}

/** Stops saying that the launch before this one crashed. */
export function dismissCrash(): Promise<OkResponse> {
	return post('/api/diagnostics/dismiss-crash');
}

/** Browser-download URL for the skill zip. Used in server mode only. */
export function skillDownloadUrl(): string {
	return '/api/skills/download';
}

/** Writes an AGENTS.md for AI agents into each library that has none. */
export function initLibraryContext(libraryIds: string[]): Promise<void> {
	return post('/api/libraries/init-context', { library_ids: libraryIds } satisfies InitContextRequest);
}

/** Makes a folder in `parent`, a folder of the library as `parts/clips`, or its root when empty. */
export function createFolder(libraryId: string, parent: string, name: string): Promise<CreateFolderResponse> {
	return post(libraryUrl(libraryId, '/folders'), { parent, name } satisfies CreateFolderRequest);
}

export function getFolderContents(libraryId: string, path: string): Promise<FolderContents> {
	return get(libraryUrl(libraryId, `/folders/contents?path=${encodeURIComponent(path)}`));
}

/** Deletes a folder that still holds what `fingerprint` was given for. */
export function deleteFolder(libraryId: string, path: string, fingerprint: string): Promise<OkResponse> {
	return post(libraryUrl(libraryId, '/folders/delete'), { path, fingerprint } satisfies DeleteFolderRequest);
}

/** What renaming or moving a model, helper or folder of a library would do. */
export function previewRefactor(libraryId: string, payload: RefactorRequest): Promise<RefactorPreview> {
	return post(libraryUrl(libraryId, '/refactor/preview'), payload);
}

/** Does what the preview with this fingerprint said, unless the files have changed since. */
export function applyRefactor(libraryId: string, payload: ApplyRefactorRequest): Promise<RefactorResult> {
	return post(libraryUrl(libraryId, '/refactor/apply'), payload);
}

export type DeletableKind = 'model' | 'helper';

/** `target` is a model's ID, or a helper's path from the library's root. */
export function getItemContents(libraryId: string, kind: DeletableKind, target: string): Promise<ItemContents> {
	return get(libraryUrl(libraryId, `/items/contents?kind=${kind}&target=${encodeURIComponent(target)}`));
}

/** Moves a model or helper to the trash if it still has the files `fingerprint` was given for. */
export function deleteItem(
	libraryId: string,
	kind: DeletableKind,
	target: string,
	fingerprint: string,
): Promise<OkResponse> {
	return post(libraryUrl(libraryId, '/items/delete'), { kind, target, fingerprint } satisfies DeleteItemRequest);
}

/** Copies a model (and its folder or sidecar presets) or a helper under a new name in the same folder. */
export function copyItem(libraryId: string, payload: CopyItemRequest): Promise<CopyItemResponse> {
	return post(libraryUrl(libraryId, '/items/copy'), payload);
}
