import type {
	AppearanceConfig,
	AppUpdateStatus,
	LibrariesStatusResponse,
	LibraryChangeResponse,
	CancelRenderResponse,
	DynamicResponse,
	CliStatus,
	ConfigResponse,
	DeletePresetResponse,
	DesktopActionResponse,
	DialogResponse,
	ExportFormat,
	ExportQuality,
	ExportResult,
	HealthCheckResponse,
	InstallLibraryRequest,
	InstallLibraryResponse,
	Library,
	ModelDetailResponse,
	ModelsResponse,
	OpenModelReport,
	ReadmeResponse,
	ParamsRecord,
	PresetsResponse,
	RenameModelRequest,
	RenameModelResponse,
	RenamePresetResponse,
	RenderResponse,
	ResolvedLibrarySource,
	SavedLayout,
	SavePresetResponse,
	ReadOnlyLibraryChange,
	ScaffoldRequest,
	ScaffoldResponse,
	SetModelTagsResponse,
	SetPreferredPresetResponse,
	SetPresetVerificationResponse,
	SetupDefaultsResponse,
	SetupDownloadResponse,
	SetupInspectDirResponse,
	SetupInstallEnvResponse,
	SetupUpgradePreviewResponse,
	SetupLogEvent,
	SetupProbeResponse,
	SetupProgressEvent,
	SkillDismissUpdateResponse,
	SkillInstallCustomResponse,
	SkillInstallResponse,
	SkillRemoveCustomResponse,
	SkillsStatusResponse,
	LibraryInitContextResponse,
	TransferFilesRequest,
	TransferFilesResponse,
	UpdateCheck,
	UpdateDefaultsResponse,
	VerificationStatus,
} from './types';

export class ApiRequestError extends Error {
	status: number;
	code?: string;
	traceback?: string;
	summary?: string;

	constructor(message: string, status: number, code?: string, traceback?: string, summary?: string) {
		super(message);
		this.name = 'ApiRequestError';
		this.status = status;
		this.code = code;
		this.traceback = traceback;
		this.summary = summary;
	}
}

async function fetchJSON<T>(url: string, init?: RequestInit): Promise<T> {
	const method = (init?.method ?? 'GET').toUpperCase();
	const needsJsonBody = method === 'POST' || method === 'PUT' || method === 'PATCH';
	const body = needsJsonBody && init?.body === undefined ? '{}' : init?.body;

	const res = await fetch(url, {
		cache: 'no-store',
		...init,
		...(body !== undefined ? { body } : {}),
		headers: {
			...(needsJsonBody || body !== undefined ? { 'Content-Type': 'application/json' } : {}),
			...(init?.headers ?? {}),
		},
	});
	const text = await res.text();
	if (!text) {
		if (!res.ok) {
			throw new ApiRequestError(`Request failed (${res.status})`, res.status);
		}
		return undefined as T;
	}
	let parsed: unknown;
	try {
		parsed = JSON.parse(text);
	} catch {
		throw new ApiRequestError(
			res.ok ? `Invalid JSON response from ${url}` : `HTTP ${res.status}: ${text}`,
			res.status,
		);
	}
	if (!res.ok && typeof parsed === 'object' && parsed !== null) {
		const obj = parsed as Record<string, unknown>;
		const errMsg =
			'error' in obj && obj.error !== undefined && obj.error !== ''
				? String(obj.error)
				: `HTTP ${res.status}: ${text}`;
		const code = typeof obj.code === 'string' ? obj.code : undefined;
		const traceback = typeof obj.traceback === 'string' ? obj.traceback : undefined;
		const summary = typeof obj.summary === 'string' ? obj.summary : undefined;
		throw new ApiRequestError(errMsg, res.status, code, traceback, summary);
	}
	if (!res.ok) {
		throw new ApiRequestError(`HTTP ${res.status}: ${text}`, res.status);
	}
	return parsed as T;
}

export function getConfig(): Promise<ConfigResponse> {
	return fetchJSON<ConfigResponse>('/api/config');
}

export function saveConfig(
	libraries: Library[],
	pythonPath: string,
	exportDir: string,
	extra?: {
		onboarding_skipped?: boolean;
		editor_command?: string;
		slicer_command?: string;
		export_quality?: ExportQuality;
		check_for_updates?: boolean;
	},
): Promise<ConfigResponse> {
	const body: Record<string, unknown> = {
		libraries,
		python_path: pythonPath,
		export_dir: exportDir,
	};
	if (extra) {
		if (extra.onboarding_skipped !== undefined) body.onboarding_skipped = extra.onboarding_skipped;
		if (extra.editor_command !== undefined) body.editor_command = extra.editor_command;
		if (extra.slicer_command !== undefined) body.slicer_command = extra.slicer_command;
		if (extra.export_quality !== undefined) body.export_quality = extra.export_quality;
		if (extra.check_for_updates !== undefined) body.check_for_updates = extra.check_for_updates;
	}
	return fetchJSON<ConfigResponse>('/api/config', {
		method: 'POST',
		body: JSON.stringify(body),
	});
}

/** Saves how the app looks. Anything left out of `change` keeps its value. */
export function saveAppearance(change: Partial<AppearanceConfig>): Promise<void> {
	return fetchJSON<void>('/api/config/appearance', {
		method: 'POST',
		body: JSON.stringify(change),
	});
}

/** Saves the user's own pane layouts, all of them at once. */
export function saveLayouts(layouts: SavedLayout[]): Promise<void> {
	return fetchJSON<void>('/api/config/layouts', {
		method: 'POST',
		body: JSON.stringify({ layouts }),
	});
}

export function getHealth(): Promise<HealthCheckResponse> {
	return fetchJSON<HealthCheckResponse>('/api/health');
}

export function getSetupDefaults(): Promise<SetupDefaultsResponse> {
	return fetchJSON<SetupDefaultsResponse>('/api/setup/defaults');
}

export function inspectSetupDir(path: string): Promise<SetupInspectDirResponse> {
	return fetchJSON<SetupInspectDirResponse>('/api/setup/inspect-dir', {
		method: 'POST',
		body: JSON.stringify({ path }),
	});
}

export function probeSetup(libraryRoots: string[], pythonPath = ''): Promise<SetupProbeResponse> {
	return fetchJSON<SetupProbeResponse>('/api/setup/probe', {
		method: 'POST',
		body: JSON.stringify({
			library_roots: libraryRoots,
			python_path: pythonPath,
		}),
	});
}

/** Downloads the official starter library into `targetDir`; the server decides what is fetched. */
export function downloadStarterProject(targetDir: string): Promise<SetupDownloadResponse> {
	return fetchJSON<SetupDownloadResponse>('/api/setup/download-project', {
		method: 'POST',
		body: JSON.stringify({ target_dir: targetDir }),
	});
}

/** Creates (or reuses) a folder for the user's own models, with an AGENTS.md for agents. */
export function createLibrary(path: string): Promise<SetupInspectDirResponse> {
	return fetchJSON<SetupInspectDirResponse>('/api/setup/create-library', {
		method: 'POST',
		body: JSON.stringify({ path }),
	});
}

/** Dry-runs an upgrade of build123d and ocp_tessellate in the managed environment. Changes nothing. */
export function previewEnvUpgrade(libraryRoots: string[]): Promise<SetupUpgradePreviewResponse> {
	return fetchJSON<SetupUpgradePreviewResponse>('/api/setup/upgrade-preview', {
		method: 'POST',
		body: JSON.stringify({ library_roots: libraryRoots }),
	});
}

/** With `upgrade`, moves build123d and ocp_tessellate to newer versions instead of keeping what is installed. */
export function installSetupEnv(payload: {
	library_roots: string[];
	upgrade?: boolean;
}): Promise<SetupInstallEnvResponse> {
	return fetchJSON<SetupInstallEnvResponse>('/api/setup/install-env', {
		method: 'POST',
		body: JSON.stringify(payload),
	});
}

export function cancelSetupTask(): Promise<{ ok: boolean; cancelled: boolean }> {
	return fetchJSON<{ ok: boolean; cancelled: boolean }>('/api/setup/cancel', {
		method: 'POST',
	});
}

export function completeSetup(payload: {
	libraries: Library[];
	export_dir?: string;
	python_path?: string;
}): Promise<ConfigResponse> {
	return fetchJSON<ConfigResponse>('/api/setup/complete', {
		method: 'POST',
		body: JSON.stringify(payload),
	});
}

export function browseProject(current?: string): Promise<DialogResponse> {
	return fetchJSON<DialogResponse>('/api/dialogs/project', {
		method: 'POST',
		body: JSON.stringify({ current: current ?? '' }),
	});
}

export function browsePython(current?: string): Promise<DialogResponse> {
	return fetchJSON<DialogResponse>('/api/dialogs/python', {
		method: 'POST',
		body: JSON.stringify({ current: current ?? '' }),
	});
}

export function browseExportDir(current?: string): Promise<DialogResponse> {
	return fetchJSON<DialogResponse>('/api/dialogs/export-dir', {
		method: 'POST',
		body: JSON.stringify({ current: current ?? '' }),
	});
}

export function windowMinimize(): Promise<void> {
	return fetchJSON<void>('/api/window/minimize', { method: 'POST' });
}

export function windowToggleMaximize(): Promise<{ maximized: boolean }> {
	return fetchJSON<{ maximized: boolean }>('/api/window/toggle-maximize', {
		method: 'POST',
	});
}

export function windowState(): Promise<{ maximized: boolean }> {
	return fetchJSON<{ maximized: boolean }>('/api/window/state');
}

export function windowClose(): Promise<void> {
	return fetchJSON<void>('/api/window/close', { method: 'POST' });
}

export function cancelRender(): Promise<CancelRenderResponse> {
	return fetchJSON<CancelRenderResponse>('/api/render/cancel', { method: 'POST' });
}

export function scaffoldModel(payload: ScaffoldRequest): Promise<ScaffoldResponse> {
	return fetchJSON<ScaffoldResponse>('/api/models/scaffold', {
		method: 'POST',
		body: JSON.stringify(payload),
	});
}

export function openInEditor(path: string): Promise<DesktopActionResponse> {
	return fetchJSON<DesktopActionResponse>('/api/desktop/open-editor', {
		method: 'POST',
		body: JSON.stringify({ path }),
	});
}

export function revealFile(path: string): Promise<DesktopActionResponse> {
	return fetchJSON<DesktopActionResponse>('/api/desktop/reveal-file', {
		method: 'POST',
		body: JSON.stringify({ path }),
	});
}

export function openInSlicer(path: string): Promise<DesktopActionResponse> {
	return fetchJSON<DesktopActionResponse>('/api/desktop/open-slicer', {
		method: 'POST',
		body: JSON.stringify({ path }),
	});
}

export function listModels(): Promise<ModelsResponse> {
	return fetchJSON<ModelsResponse>('/api/models');
}

/** Renders the README.md in a library folder: `dir` is its slash path from the root, '' for the library's own. */
export function getReadme(libraryId: string, dir: string): Promise<ReadmeResponse> {
	return fetchJSON<ReadmeResponse>(
		`/api/libraries/${encodeURIComponent(libraryId)}/readme?dir=${encodeURIComponent(dir)}`,
	);
}

export function getModel(modelId: string): Promise<ModelDetailResponse> {
	return fetchJSON<ModelDetailResponse>(`/api/models/${encodeURIComponent(modelId)}`);
}

export function renderModel(
	modelId: string,
	params: ParamsRecord,
	signal?: AbortSignal,
	includePreview?: boolean,
): Promise<RenderResponse> {
	const payload: { params: ParamsRecord; include_preview?: boolean } = { params };
	if (includePreview === false) {
		payload.include_preview = false;
	}
	return fetchJSON<RenderResponse>(`/api/models/${encodeURIComponent(modelId)}/render`, {
		method: 'POST',
		body: JSON.stringify(payload),
		signal,
	});
}

/** Says which model is on screen, for `slidercad-cli show --current`. Desktop only. */
export function reportOpenModel(report: OpenModelReport): Promise<void> {
	return fetchJSON<void>('/api/open-model', { method: 'PUT', body: JSON.stringify(report) });
}

/** What the model's functions say about the current values: limits, visibility and fitting presets. */
export function evaluateDynamic(
	modelId: string,
	params: ParamsRecord,
	specPresets: Record<string, Record<string, ParamsRecord>>,
	signal?: AbortSignal,
): Promise<DynamicResponse> {
	return fetchJSON<DynamicResponse>(`/api/models/${encodeURIComponent(modelId)}/dynamic`, {
		method: 'POST',
		body: JSON.stringify({ params, spec_presets: specPresets }),
		signal,
	});
}

function parseContentDispositionFilename(header: string | null, fallback: string): string {
	if (!header) return fallback;
	const match = /filename="([^"]+)"/i.exec(header) || /filename=([^;\s]+)/i.exec(header);
	return match && match[1] ? match[1] : fallback;
}

export async function exportModel(
	modelId: string,
	params: ParamsRecord,
	format: ExportFormat,
	hasDesktop: boolean,
	options?: {
		quality?: ExportQuality;
		linear_deflection?: number;
		angular_deflection?: number;
		filename?: string;
	},
): Promise<ExportResult> {
	const url = `/api/models/${encodeURIComponent(modelId)}/export`;
	const payload = {
		params,
		format,
		...(options ?? {}),
	};

	if (hasDesktop) {
		return fetchJSON<ExportResult>(url, {
			method: 'POST',
			body: JSON.stringify(payload),
		});
	}

	const res = await fetch(url, {
		method: 'POST',
		cache: 'no-store',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify(payload),
	});
	if (!res.ok) {
		const errText = await res.text();
		try {
			const parsed: unknown = JSON.parse(errText);
			if (typeof parsed === 'object' && parsed !== null) {
				const obj = parsed as Record<string, unknown>;
				return {
					ok: false,
					error:
						'error' in obj && obj.error !== undefined
							? String(obj.error)
							: errText || `Export failed (${res.status})`,
					code: typeof obj.code === 'string' ? obj.code : undefined,
					traceback: typeof obj.traceback === 'string' ? obj.traceback : undefined,
					summary: typeof obj.summary === 'string' ? obj.summary : undefined,
				};
			}
		} catch {
			// non-JSON error text
		}
		return { ok: false, error: errText || `Export failed (${res.status})` };
	}
	const blob = await res.blob();
	const safeStem = (options?.filename?.trim() || modelId).replace(/[/:\\]+/g, '_');
	const filename = parseContentDispositionFilename(res.headers.get('Content-Disposition'), `${safeStem}.${format}`);
	const blobUrl = URL.createObjectURL(blob);
	const a = document.createElement('a');
	a.href = blobUrl;
	a.download = filename;
	document.body.appendChild(a);
	a.click();
	a.remove();
	setTimeout(() => URL.revokeObjectURL(blobUrl), 60_000);
	return { ok: true, cancelled: false, path: filename, size: blob.size };
}

export function getPresets(modelId: string): Promise<PresetsResponse> {
	return fetchJSON<PresetsResponse>(`/api/models/${encodeURIComponent(modelId)}/presets`);
}

/** The values a preset save stores: the current values and component preset picks. */
export interface PresetValuesPayload {
	params: ParamsRecord;
	component_presets?: Record<string, string>;
}

/** Adds a new preset; a name already in use is refused with 409 `preset_exists`. */
export function createPreset(
	modelId: string,
	payload: PresetValuesPayload & { label: string; description: string; scope: string; tags?: string[] },
): Promise<SavePresetResponse> {
	return fetchJSON<SavePresetResponse>(`/api/models/${encodeURIComponent(modelId)}/presets`, {
		method: 'POST',
		body: JSON.stringify(payload),
	});
}

/**
 * Saves the current values into an existing preset. In `user` scope on a library or base preset
 * this saves the user's customizations over it.
 */
export function updatePreset(
	modelId: string,
	key: string,
	payload: PresetValuesPayload & { scope: string },
): Promise<SavePresetResponse> {
	return fetchJSON<SavePresetResponse>(
		`/api/models/${encodeURIComponent(modelId)}/presets/${encodeURIComponent(key)}`,
		{
			method: 'PUT',
			body: JSON.stringify(payload),
		},
	);
}

/** Moves a preset of the user's own into the library's presets file. */
export function movePresetToLibrary(modelId: string, key: string): Promise<SavePresetResponse> {
	return fetchJSON<SavePresetResponse>(
		`/api/models/${encodeURIComponent(modelId)}/presets/${encodeURIComponent(key)}/move-to-library`,
		{ method: 'POST' },
	);
}

/** Drops the user's changes to a library or base preset. */
export function revertPreset(modelId: string, key: string): Promise<SavePresetResponse> {
	return fetchJSON<SavePresetResponse>(
		`/api/models/${encodeURIComponent(modelId)}/presets/${encodeURIComponent(key)}/user-layer`,
		{ method: 'DELETE' },
	);
}

export function setPresetVerification(
	modelId: string,
	key: string,
	payload: {
		scope: string;
		status: VerificationStatus;
		note: string;
	},
): Promise<SetPresetVerificationResponse> {
	return fetchJSON<SetPresetVerificationResponse>(
		`/api/models/${encodeURIComponent(modelId)}/presets/${encodeURIComponent(key)}/verification`,
		{
			method: 'PUT',
			body: JSON.stringify(payload),
		},
	);
}

export function deletePreset(modelId: string, key: string, scope: string): Promise<DeletePresetResponse> {
	const qs = `?scope=${encodeURIComponent(scope)}`;
	return fetchJSON<DeletePresetResponse>(
		`/api/models/${encodeURIComponent(modelId)}/presets/${encodeURIComponent(key)}${qs}`,
		{ method: 'DELETE' },
	);
}

export function renamePreset(
	modelId: string,
	key: string,
	payload: { scope: string; label: string; description: string; tags?: string[] },
): Promise<RenamePresetResponse> {
	return fetchJSON<RenamePresetResponse>(
		`/api/models/${encodeURIComponent(modelId)}/presets/${encodeURIComponent(key)}`,
		{
			method: 'PATCH',
			body: JSON.stringify(payload),
		},
	);
}

export function setPreferredPreset(modelId: string, key: string): Promise<SetPreferredPresetResponse> {
	return fetchJSON<SetPreferredPresetResponse>(`/api/models/${encodeURIComponent(modelId)}/presets/preferred`, {
		method: 'POST',
		body: JSON.stringify({ key }),
	});
}

export function updateModelDefaults(
	modelId: string,
	payload: {
		params: ParamsRecord;
		component_presets?: Record<string, string>;
		dry_run: boolean;
		expected_sha256?: string;
	},
): Promise<UpdateDefaultsResponse> {
	return fetchJSON<UpdateDefaultsResponse>(`/api/models/${encodeURIComponent(modelId)}/update-defaults`, {
		method: 'POST',
		body: JSON.stringify(payload),
	});
}

export function renameModel(modelId: string, payload: RenameModelRequest): Promise<RenameModelResponse> {
	return fetchJSON<RenameModelResponse>(`/api/models/${encodeURIComponent(modelId)}/rename`, {
		method: 'POST',
		body: JSON.stringify(payload),
	});
}

export function setModelTags(
	modelId: string,
	tags: string[],
	scope?: 'library' | 'user',
): Promise<SetModelTagsResponse> {
	return fetchJSON<SetModelTagsResponse>(`/api/models/${encodeURIComponent(modelId)}/tags`, {
		method: 'PUT',
		body: JSON.stringify({
			tags,
			...(scope !== undefined ? { scope } : {}),
		}),
	});
}

export interface SSEHandlers {
	onFileChanged: (path: string) => void;
	onPresetsChanged: (path: string) => void;
	onWorkerError: (error: string) => void;
	onReadOnlyLibraryChanged?: (event: ReadOnlyLibraryChange) => void;
	onReadmeChanged?: (path: string) => void;
	onSetupProgress?: (event: SetupProgressEvent) => void;
	onSetupLog?: (event: SetupLogEvent) => void;
	onOpen?: () => void;
	onReconnect?: () => void;
}

export function subscribeEvents(handlers: SSEHandlers): () => void {
	let closed = false;
	let es: EventSource | null = null;
	let reconnectTimer: ReturnType<typeof setTimeout> | null = null;
	let hasConnectedOnce = false;

	const connect = () => {
		if (closed) return;
		reconnectTimer = null;
		let openedThisConn = false;
		es = new EventSource('/events');

		const handleOpen = () => {
			if (closed || openedThisConn) return;
			openedThisConn = true;
			const isReconnect = hasConnectedOnce;
			hasConnectedOnce = true;
			handlers.onOpen?.();
			if (isReconnect) {
				handlers.onReconnect?.();
			}
		};

		es.onopen = handleOpen;
		es.addEventListener('connected', handleOpen);

		es.addEventListener('file-changed', (evt) => {
			try {
				const data = JSON.parse((evt as MessageEvent).data) as { path?: string };
				handlers.onFileChanged(data.path ?? '');
			} catch {
				handlers.onFileChanged('');
			}
		});

		es.addEventListener('readme-changed', (evt) => {
			try {
				const data = JSON.parse((evt as MessageEvent).data) as { path?: string };
				handlers.onReadmeChanged?.(data.path ?? '');
			} catch {
				handlers.onReadmeChanged?.('');
			}
		});

		es.addEventListener('presets-changed', (evt) => {
			try {
				const data = JSON.parse((evt as MessageEvent).data) as { path?: string };
				handlers.onPresetsChanged(data.path ?? '');
			} catch {
				handlers.onPresetsChanged('');
			}
		});

		es.addEventListener('readonly-library-changed', (evt) => {
			try {
				handlers.onReadOnlyLibraryChanged?.(JSON.parse((evt as MessageEvent).data) as ReadOnlyLibraryChange);
			} catch {
				// ignore malformed payload
			}
		});

		es.addEventListener('worker-error', (evt) => {
			try {
				const data = JSON.parse((evt as MessageEvent).data) as { error?: string };
				handlers.onWorkerError(data.error ?? 'Worker reload error');
			} catch {
				handlers.onWorkerError('Worker reload error');
			}
		});

		es.addEventListener('setup-progress', (evt) => {
			try {
				const data = JSON.parse((evt as MessageEvent).data) as SetupProgressEvent;
				handlers.onSetupProgress?.(data);
			} catch {
				// ignore malformed progress payload
			}
		});

		es.addEventListener('setup-log', (evt) => {
			try {
				const data = JSON.parse((evt as MessageEvent).data) as SetupLogEvent;
				handlers.onSetupLog?.(data);
			} catch {
				// ignore malformed log payload
			}
		});

		es.onerror = () => {
			es?.close();
			es = null;
			if (!closed && reconnectTimer === null) {
				reconnectTimer = setTimeout(connect, 3000);
			}
		};
	};

	connect();

	return () => {
		closed = true;
		if (reconnectTimer) {
			clearTimeout(reconnectTimer);
			reconnectTimer = null;
		}
		es?.close();
		es = null;
	};
}

// ---------------------------------------------------------------------------
// Agent skill install & library AI context
// ---------------------------------------------------------------------------

export function getSkillsStatus(): Promise<SkillsStatusResponse> {
	return fetchJSON<SkillsStatusResponse>('/api/skills/status');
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
	return fetchJSON<SkillInstallResponse>('/api/skills/install', {
		method: 'POST',
		body: JSON.stringify({
			target_ids: targetIds,
			replace_ids: replaceIds,
			backup_ids: backupIds,
		}),
	});
}

/**
 * Installs into a folder chosen in a native dialog. The path never comes from
 * the client, and a copy with local changes there is tracked, not replaced.
 */
export function installSkillCustom(): Promise<SkillInstallCustomResponse> {
	return fetchJSON<SkillInstallCustomResponse>('/api/skills/install-custom', {
		method: 'POST',
		body: '{}',
	});
}

/** Stops tracking a custom skill folder by its server-issued ID without deleting files on disk. */
export function removeSkillCustom(targetId: string): Promise<SkillRemoveCustomResponse> {
	return fetchJSON<SkillRemoveCustomResponse>('/api/skills/custom/remove', {
		method: 'POST',
		body: JSON.stringify({ target_id: targetId }),
	});
}

/** Hides the skill-update notice until the embedded skill changes again. */
export function dismissSkillUpdate(): Promise<SkillDismissUpdateResponse> {
	return fetchJSON<SkillDismissUpdateResponse>('/api/skills/dismiss-update', { method: 'POST' });
}

// ---------------------------------------------------------------------------
// Library updates
// ---------------------------------------------------------------------------

/** Each configured library's upstream and update state; `check` says whether GitHub may be asked. */
export function getLibrariesStatus(check?: UpdateCheck): Promise<LibrariesStatusResponse> {
	return fetchJSON<LibrariesStatusResponse>(check ? `/api/libraries/status?check=${check}` : '/api/libraries/status');
}

/** The latest commit of a GitHub repository, for the install confirmation. Desktop mode only. */
export function resolveLibrarySource(source: string): Promise<ResolvedLibrarySource> {
	return fetchJSON<ResolvedLibrarySource>(`/api/libraries/resolve-source?source=${encodeURIComponent(source)}`);
}

/** Installs a library from GitHub at an approved commit, or adds one already downloaded. Desktop mode only. */
export function installLibrarySource(req: InstallLibraryRequest): Promise<InstallLibraryResponse> {
	return fetchJSON<InstallLibraryResponse>('/api/libraries/install-source', {
		method: 'POST',
		body: JSON.stringify(req),
	});
}

/** Starts tracking an untracked library if its files match `commit` exactly. Desktop mode only. */
export function adoptLibrary(id: string, commit: string): Promise<LibraryChangeResponse> {
	return fetchJSON<LibraryChangeResponse>(`/api/libraries/${encodeURIComponent(id)}/adopt`, {
		method: 'POST',
		body: JSON.stringify({ commit }),
	});
}

/**
 * Replaces a downloaded library with exactly `commit`. Local edits block it
 * unless `discard_modified` is set; `force` lets it replace a library that is
 * not read-only. Desktop mode only.
 */
export function updateLibrary(
	id: string,
	opts: { commit: string; discard_modified?: boolean; force?: boolean },
): Promise<LibraryChangeResponse> {
	return fetchJSON<LibraryChangeResponse>(`/api/libraries/${encodeURIComponent(id)}/update`, {
		method: 'POST',
		body: JSON.stringify(opts),
	});
}

/**
 * Copies model files (with their presets files) from one library into a writable
 * one, pointing their imports at the library they came from. With `delete_source`
 * the originals are removed: a move. All or nothing.
 */
export function transferLibraryFiles(libraryId: string, req: TransferFilesRequest): Promise<TransferFilesResponse> {
	return fetchJSON<TransferFilesResponse>(`/api/libraries/${encodeURIComponent(libraryId)}/transfer-files`, {
		method: 'POST',
		body: JSON.stringify(req),
	});
}

// ---------------------------------------------------------------------------
// slidercad-cli command
// ---------------------------------------------------------------------------

export function getCliStatus(): Promise<CliStatus> {
	return fetchJSON<CliStatus>('/api/cli');
}

/** Links slidercad-cli into /usr/local/bin; macOS asks for an administrator password. */
export function installCli(): Promise<CliStatus> {
	return fetchJSON<CliStatus>('/api/cli/install', { method: 'POST' });
}

// ---------------------------------------------------------------------------
// Release update notice
// ---------------------------------------------------------------------------

/** Latest SliderCAD release; `check` says whether GitHub may be asked. */
export function getAppUpdateStatus(check?: UpdateCheck): Promise<AppUpdateStatus> {
	return fetchJSON<AppUpdateStatus>(check ? `/api/updates/status?check=${check}` : '/api/updates/status');
}

/** Clears the update badge for `version` until a newer release appears. */
export function dismissAppUpdate(version: string): Promise<AppUpdateStatus> {
	return fetchJSON<AppUpdateStatus>('/api/updates/dismiss', {
		method: 'POST',
		body: JSON.stringify({ version }),
	});
}

/** Opens a release or compare page in the default browser. Desktop mode only. */
export function openExternalUrl(url: string): Promise<DesktopActionResponse> {
	return fetchJSON<DesktopActionResponse>('/api/desktop/open-url', {
		method: 'POST',
		body: JSON.stringify({ url }),
	});
}

/** Browser-download URL for the skill zip. Used in server mode only. */
export function skillDownloadUrl(): string {
	return '/api/skills/download';
}

export function initLibraryContext(
	libraryIds: string[],
	options?: { writeAgentsMD?: boolean },
): Promise<LibraryInitContextResponse> {
	return fetchJSON<LibraryInitContextResponse>('/api/libraries/init-context', {
		method: 'POST',
		body: JSON.stringify({
			library_ids: libraryIds,
			...(options?.writeAgentsMD !== undefined ? { write_agents_md: options.writeAgentsMD } : {}),
		}),
	});
}
