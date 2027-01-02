import { SvelteMap } from 'svelte/reactivity';
import type { AccentColors, AccentRole } from './accentColors';
import { applyAccentColors } from './accentColorsDom';
import { updatableSkillTargetIds } from './agentSkills';
import * as api from './api';
import { ApiRequestError } from './api';
import { followBuildOutput, newBuildId } from './buildOutput';
import { addTimings, timingsOf, type BuildTimings } from './buildTimings';
import type { CadViewportController } from './cadViewer';
import { ExplorerState } from './explorerState.svelte';
import { refactorSubject, type MovableItem, type MoveDestination, type MoveTarget } from './explorerDrag';
import { isModelRenderable } from './modelTree';
import { collectKnownTags, normalizeTags, type KnownTag } from './tags';
import {
	clampReferenceOpacity,
	DEFAULT_REFERENCE_EDGE_OPACITY,
	DEFAULT_SHOW_REFERENCE_EDGES,
	extractReferenceParts,
	isReferenceDisplayCustomized,
	modelReferenceOpacities,
	referenceOpacityRange,
	uniformOpacities,
	type ReferencePartInfo,
} from './referenceDisplay';
import { loadModelExportPrefs, qualityOptions, renameModelExportPrefs } from './exportPrefs';
import { MeshStore } from './meshStore';
import { PaneSearch } from './paneSearch.svelte';
import { modelFailure } from './modelFailure';
import { NavigationHistory, type Place } from './navigation.svelte';
import { ParamHistory, type ParamSnapshot } from './paramHistory';
import { withShownReferences } from './partUpdates';
import { pathBasename } from './paths';
import { BASE_PRESET_KEY, hasCustomBaseMeta, isCustomBaseLabel, openingPresetKey } from './presetSelection';
import { addReadOnlyChange, movablePaths, moveTarget, removeReadOnlyNotice } from './readOnlyNotices';
import { DynamicEvaluation } from './dynamicEvaluation.svelte';
import { RequestSequence } from './requestSequence';
// The two import each other, which works because neither uses the other while it loads.
import { sourceControl } from './sourceControlState.svelte';
import { DEFAULT_THEME, normalizeTheme } from './themes';
import { errorMessage } from './errors';
import type { PaneId } from './layout';
import { readStored, writeStored } from './storage';
import {
	applyVariableValuesToParams,
	collectBoundFieldPaths,
	extractPresetLinks,
	findFieldByPath,
	isVariableCompatibleWithField,
	removeLinksUnderPrefix,
} from './variables';
import { VariablesState } from './variablesState.svelte';
import { workspaceLayout } from './workspaceLayout.svelte';
import {
	applyBindings,
	changedParams,
	collectComponentFields,
	componentPresetValues,
	deepClone,
	extractComponentPresetSelections,
	findUserComponentPresetWarnings,
	getGroupDefaultsForField,
	getParamByPath,
	isPlainObject,
	isSpecField,
	mergeWithDefaults,
	normalizeParamsWithFields,
	paramsEqual,
	presetValues,
	setParamByPath,
	significantComponentPresets,
	withComponentPick,
} from './params';
import type {
	ApplyRefactorRequest,
	CopyItemRequest,
	CopyItemResponse,
	RefactorRequest,
	EmptyFolder,
	FolderContents,
	HelperInfo,
	ItemContents,
	AppearanceConfig,
	CameraChange,
	DrawResult,
	RenderedShapes,
	SectionStyle,
	AppUpdateStatus,
	UpdateCheck,
	InstallLibraryRequest,
	InstallLibraryResponse,
	LayoutInfo,
	LibraryAdoptResponse,
	LibraryUpdateResponse,
	OkResponse,
	UpdateLibraryRequest,
	PresetValuesPayload,
	Stoppable,
	LibraryStatus,
	ComponentPresetBundle,
	Config,
	SkillsStatusResponse,
	ConfigResponse,
	ExportFormat,
	ExportOptions,
	ExportQuality,
	ExportResult,
	ModelDetailResponse,
	ModelInfo,
	ModelResult,
	OpenModelReport,
	ScreenError,
	Result,
	ParamField,
	ParamsRecord,
	ParamUpdateMode,
	Preset,
	PreviousCrash,
	PresetSummary,
	ReadOnlyLibraryChange,
	TransferFilesResponse,
	ScaffoldRequest,
	RenderResponse,
	SavePresetResponse,
	ScaffoldResponse,
	SetupProgressEvent,
	StatusState,
	UpdateDefaultsResponse,
	VariableUsage,
	VerificationStatus,
} from './types';

const THEME_STORAGE_KEY = 'slidercad-theme';
const RENDER_DEBOUNCE_MS = 180;
/** How long a build may go on after its model closes. Stopping one takes restarting Python, which is about as long. */
const CLOSE_PATIENCE_MS = 4000;
const MAX_SETUP_LOG_LINES = 300;

/** Why a read-only library takes no library presets, where a save offers Library. */
export const READ_ONLY_LIBRARY_HINT = 'This library is read-only, so its presets cannot be changed.';

function refactorRowKey(libraryId: string, payload: RefactorRequest): string | null {
	if (payload.kind === 'model') return payload.model_id ?? null;
	if (payload.kind === 'folder' && payload.rel_path) return `folder:${libraryId}:${payload.rel_path}`;
	if (payload.kind === 'helper' && payload.rel_path) return `helper:${libraryId}:${payload.rel_path}`;
	return null;
}

function normalizeSlash(p: string): string {
	return p.replace(/\\/g, '/');
}

function isInFolder(path: string, folder: string): boolean {
	return normalizeSlash(path).startsWith(`${normalizeSlash(folder).replace(/\/$/, '')}/`);
}

function shouldReloadActiveModel(changedPath: string, activeModel: ModelInfo | null, allModels: ModelInfo[]): boolean {
	if (!changedPath) return true;
	const target = normalizeSlash(changedPath);
	if (!activeModel) return false;

	if (activeModel.rel_path && target.endsWith('/' + normalizeSlash(activeModel.rel_path))) {
		return true;
	}

	// A component or spec may be embedded or referenced by the active model, so a
	// change to one is a change to us. Both are identified by their declared role,
	// not by living in a specific folder -- they can sit beside the models that
	// use them.
	const changedModel = allModels.find((m) => m.rel_path && target.endsWith('/' + normalizeSlash(m.rel_path)));
	if (!changedModel || changedModel.id === activeModel.id) {
		// Nothing we recognise: rebuild rather than risk a stale viewport.
		return true;
	}
	return changedModel.role === 'component' || changedModel.role === 'spec';
}

/** What went wrong, as the status bar and the export dialog show it. */
export interface Failure {
	error: string;
	traceback?: string;
	summary?: string;
	stage?: string;
	/** The server's word for what went wrong, such as WORKER_ERROR. */
	code?: string;
	/** What the model printed before it failed. */
	output?: string;
}

/** The code of a request that the worker did not live to answer. */
const WORKER_ERROR = 'worker_error';

/** What to build, and whether something newer has taken its place since. */
interface BuildRequest {
	modelId: string;
	params: ParamsRecord;
	layout: string;
	/** The values and the layout, as makeRenderKey has them. */
	key: string;
	withPreview: boolean;
	fromScratch: boolean;
	buildId: string;
	signal: AbortSignal;
	isStale: () => boolean;
}

/** An answer to one, with every mesh in it. */
interface BuildAnswer {
	build: RenderResponse;
	roundTripMs: number;
	decodeMs: number;
}

/** The failure in an answer, with `fallback` for one that does not say what it was. */
function failureIn({ error, traceback, summary, stage, output }: ModelResult, fallback: string): Failure {
	return { error: error || fallback, traceback, summary, stage, output };
}

export function failureOf(err: unknown): Failure {
	const error = errorMessage(err);
	if (!(err instanceof ApiRequestError)) return { error };
	const { traceback, summary, stage, code, output } = err;
	return { error, traceback, summary, stage, code, output };
}

/** Throws what the server said when it refused, or `fallback` when it did not say why. */
function throwIfRefused(resp: Result, fallback: string): void {
	if (!resp.ok) throw new Error(resp.error || fallback);
}

function statusesById(statuses: LibraryStatus[]): Record<string, LibraryStatus> {
	return Object.fromEntries(statuses.map((status) => [status.id, status]));
}

/** A preset as the Explorer lists it. */
function presetSummary({ key, label, description, source, tags, user_layer }: Preset): PresetSummary {
	return {
		key,
		label,
		...(description ? { description } : {}),
		source,
		...(tags?.length ? { tags: [...tags] } : {}),
		...(user_layer ? { user_layer: true } : {}),
	};
}

/** What the Explorer's preset menu can do to one preset, each in its own dialog. */
export type PresetAction = 'rename' | 'tags' | 'verify' | 'delete' | 'revert' | 'move';

/** A folder waiting for the user to confirm its deletion. */
export interface FolderDeletion {
	libraryId: string;
	/** Inside the library, with forward slashes. */
	path: string;
	contents: FolderContents;
}

/** The same for a model, by its ID, or a helper, by its path in the library. */
export interface ItemDeletion {
	libraryId: string;
	kind: api.DeletableKind;
	target: string;
	contents: ItemContents;
}

/** What to export straight to the slicer. What is left out is as the model was last exported. */
export type DirectSlicerExportOptions = Omit<ExportOptions, 'direct' | 'separate_files'> & { format?: ExportFormat };

/** An export to the slicer. The file stays where it is when the slicer does not open, and slicerError says why. */
export type DirectSlicerExportResult = ExportResult & { openedInSlicer?: boolean; slicerError?: string };

/** What the export dialog has to know of an export layout: its separate parts, and what to call the file. */
export interface LayoutExportInfo {
	parts: string[];
	exportFilename: string;
}

/** Where an update to a preset can go: its library's presets file (or code), or this device. */
export type PresetScope = 'library' | 'user';

export class StudioState {
	// Config & environment
	config = $state<Config>({ libraries: [], python_path: '', export_dir: '', theme: DEFAULT_THEME });
	hasLibraries = $derived(this.config.libraries.length > 0);

	/** Libraries SliderCAD must not write into (see `Library.read_only`). */
	readOnlyLibraryIds = $derived(new Set(this.config.libraries.filter((l) => l.read_only).map((l) => l.id)));

	/** Libraries that can take new models, in configured order. */
	writableLibraries = $derived(this.config.libraries.filter((l) => !l.read_only));

	/** Files that appeared in a read-only library, one notice per library, until dealt with. */
	readOnlyNotices = $state<ReadOnlyLibraryChange[]>([]);
	/** Libraries whose notice was dismissed or acted on; they stay quiet for the session. */
	private handledReadOnlyLibraries = new Set<string>();
	hasDesktop = $state(false);
	os = $state('');
	appVersion = $state('dev');
	windowMaximized = $state(false);
	workerError = $state('');
	/** Set when config.json could not be read at startup, until the user dismisses it. */
	configProblem = $state<{ error: string; backupPath: string } | null>(null);
	previousCrash = $state<PreviousCrash | null>(null);
	paramSearch = new PaneSearch();
	diagnosticsOpen = $state(false);
	theme = $state(DEFAULT_THEME);
	needsOnboarding = $state(false);
	onboardingOpen = $state(false);
	setupProgress = $state<SetupProgressEvent | null>(null);
	setupLogs = $state<string[]>([]);
	skillsStatus = $state<SkillsStatusResponse | null>(null);
	/**
	 * Derived from the server-reported dismissed hash rather than config, because
	 * POST /api/skills/dismiss-update persists to config.json without returning a
	 * ConfigResponse.
	 */
	hasPendingSkillUpdate = $derived(
		Boolean(
			this.skillsStatus?.has_updates
			&& this.skillsStatus.embedded_hash
			&& this.skillsStatus.embedded_hash !== this.skillsStatus.dismissed_hash,
		),
	);
	/** Whether SliderCAD checks for updates on its own (server-resolved default). */
	updatesCheckEnabled = $state(false);
	appUpdate = $state<AppUpdateStatus | null>(null);
	private appUpdateSeq = new RequestSequence();
	private libraryStatusSeq = new RequestSequence();
	/** A newer release the user has not yet seen in Settings → General. */
	hasPendingAppUpdate = $derived(Boolean(this.appUpdate?.update_available && !this.appUpdate.dismissed));
	/** Upstream and update state by library ID (GET /api/libraries/status). */
	libraryStatuses = $state<Record<string, LibraryStatus>>({});
	/** The last GitHub library check that failed, if any. */
	libraryCheckError = $state('');
	hasLibraryUpdates = $derived(Object.values(this.libraryStatuses).some((s) => s.updatable && s.update_available));
	hasMissingRequires = $derived(Object.values(this.libraryStatuses).some((s) => s.missing_requires.length > 0));
	/** A library row Manage Libraries should scroll to when it opens. */
	librariesFocusId = $state<string | null>(null);
	/** The library the Ask AI Agent dialog asks for a new model in. Null when closed. */
	agentPrompt = $state.raw<{ libraryId: string } | null>(null);
	/** The library whose own README is open in a dialog. */
	readmeLibraryId = $state<string | null>(null);
	settingsOpen = $state(false);
	librariesOpen = $state(false);
	presetDetailsModalOpen = $state(false);
	/** The preset the verification dialog shows; null for the selected one. */
	presetDetailsKey = $state<string | null>(null);
	/** The active model's preset a rename, tags, delete or revert dialog is open for. */
	presetActionTarget = $state<{
		modelId: string;
		key: string;
		action: Exclude<PresetAction, 'verify'>;
	} | null>(null);
	createPresetModalOpen = $state(false);
	updatePresetModalOpen = $state(false);
	comparePresetModalOpen = $state(false);
	updateSourceModalOpen = $state(false);
	managePresetsModalOpen = $state(false);
	exportModalOpen = $state(false);
	savingPreset = $state(false);
	reloadedVisible = $state(false);

	// Models & Explorer tree
	models = $state<ModelInfo[]>([]);
	librariesWithReadme = $state<Set<string>>(new Set());
	/** Rises when a README.md changes on disk, so an open one renders again. */
	readmeRevision = $state(0);
	/** The component or spec whose README shows in place of the open model's, if any. */
	private readmeModelId = $state<string | null>(null);
	/** Where to scroll a model's README, once it is showing: to a heading, or back to where it was. */
	readmeTarget = $state.raw<{ modelId: string; headingId: string } | { modelId: string; top: number } | null>(null);
	/** Where to scroll a model's parameters back to, once they are showing. */
	parametersTarget = $state.raw<{ modelId: string; top: number } | null>(null);
	/** The scrolling element of each pane, while it is on screen. */
	parametersPane = $state.raw<HTMLElement | null>(null);
	readmePane = $state.raw<HTMLElement | null>(null);

	/** Every tag of the models and their presets, for the tag fields to suggest. */
	knownTags = $derived<KnownTag[]>(collectKnownTags(this.models));
	readonly explorer = new ExplorerState(this);
	readonly variables = new VariablesState({
		onVariablesUpdated: () => {
			void this.handleVariablesUpdated();
		},
		onVariableRenamed: (oldName, newName) => {
			void this.handleVariableRenamed(oldName, newName);
		},
		onVariableDeleted: (name) => {
			void this.handleVariableDeleted(name);
		},
	});

	private navigation = new NavigationHistory();
	canGoBack = $derived(this.navigation.back.some((place) => this.canVisit(place)));
	canGoForward = $derived(this.navigation.forward.some((place) => this.canVisit(place)));
	libraryErrors = $state<Record<string, string>>({});
	/** The folders with nothing in them, which the Explorer lists beside those of the models. */
	emptyFolders = $state<EmptyFolder[]>([]);
	/** The Python files that are not models. */
	helpers = $state<HelperInfo[]>([]);
	/** The Explorer row key currently being moved or renamed. */
	movingKey = $state<string | null>(null);
	/** The folder the delete dialog asks about, with what was in it when it was last read. */
	folderDeletion = $state.raw<FolderDeletion | null>(null);
	/** The same for a model or helper. */
	itemDeletion = $state.raw<ItemDeletion | null>(null);
	/** What the move dialog is open for, from the Explorer's menu or a drag. */
	moveTarget = $state.raw<MoveTarget | null>(null);
	/** Status bar label while a rename or move refactor is in flight ("Moving…" or "Renaming…"). */
	refactorLabel = $state<string | null>(null);
	/** While files are renamed or moved, the open model may already be gone from where it was. */
	refactoring = $derived(this.refactorLabel !== null);
	modelsLoading = $state(false);
	modelsError = $state('');
	async openComponent(componentId: string): Promise<void> {
		this.explorer.reveal(componentId);
		await this.selectModel(componentId);
	}

	// Active model workspace
	activeModelId = $state<string | null>(null);
	/** The model whose export showed that the 3D view had older geometry, until the user has read so. */
	private outdatedViewOf = $state<string | null>(null);
	viewWasOutdated = $derived(this.outdatedViewOf !== null && this.outdatedViewOf === this.activeModelId);
	activeModel = $state<ModelInfo | null>(null);
	modelLoading = $state(false);
	modelLoadError = $state('');
	modelLoadTraceback = $state('');
	modelLoadSummary = $state('');
	private modelLoadOutput = $state('');
	fields = $state<ParamField[]>([]);
	defaults = $state<ParamsRecord>({});
	#params = $state<ParamsRecord>({});

	/** The current values. Setting them applies `bind=`, so a bound field always matches its source. */
	get params(): ParamsRecord {
		return this.#params;
	}

	set params(values: ParamsRecord) {
		this.#params = applyBindings(values, this.fields);
		this.layoutExportInfo = new Map();
		this.dynamic.request();
	}
	presets = $state<Preset[]>([]);

	/** The active model's export layouts, in the order it defines them. */
	layouts = $state<LayoutInfo[]>([]);
	/** The key of the export layout on screen, '' for the assembled parts. Not saved, and not one of the values. */
	activeLayout = $state('');
	/** The names of the separate parts in the last build shown. */
	renderParts = $state<string[]>([]);
	/** What is known of the layouts, by render key. Replaced when the values change or the model is built anew. */
	private layoutExportInfo = new Map<string, LayoutExportInfo>();

	#components = $state<Record<string, ComponentPresetBundle>>({});

	/** The spec and component bundles the open model uses. A change re-asks which spec presets fit. */
	get components(): Record<string, ComponentPresetBundle> {
		return this.#components;
	}

	set components(bundles: Record<string, ComponentPresetBundle>) {
		this.#components = bundles;
		this.dynamic.request();
	}

	/** What the model's own functions say about the current values. */
	private dynamic = new DynamicEvaluation(() => {
		// While a model loads, the fields belong to the previous one; loading sets the values when done.
		if (!this.activeModelId || this.modelLoading) return null;
		return { modelId: this.activeModelId, params: this.params, fields: this.fields, components: this.components };
	});
	dynamicState = $derived(this.dynamic.state);

	selectedComponentPresets = $state<Record<string, string>>({});
	selectedPresetKey = $state(BASE_PRESET_KEY);
	/** Live `{ dottedPath: varName }` variable links for the active model. */
	paramLinks = $state<Record<string, string>>({});
	/** Validation errors for currently linked fields (e.g. external edit broke a linked variable). */
	liveLinkErrors = $state<Record<string, string>>({});
	boundFieldPaths = $derived(collectBoundFieldPaths(this.fields));
	preferredKey = $state('');
	defaultExportFilename = $state('');
	exportFilename = $state('');
	exportFilenameEdited = $state(false);
	/** The mesh quality for models that have none of their own yet, from the settings. */
	defaultExportQuality = $derived<ExportQuality>(this.config.export_quality ?? 'standard');
	/** The layout an export starts on. The assembled parts are seldom what is made, so they give way to the first. */
	defaultExportLayout = $derived(this.activeLayout || (this.layouts[0]?.key ?? ''));
	/** The last exported file, or the folder that one file per part went in. */
	lastExportPath = $state('');
	lastExportIsDir = $state(false);

	/**
	 * The active model cannot be built right now: either its source does not
	 * parse (static) or loading its schema failed (runtime). The two stay
	 * separate fields; only the combination lives here, because every consumer
	 * asked both questions and several got it wrong.
	 */
	activeModelBroken = $derived(Boolean(this.activeModel?.parse_error) || Boolean(this.modelLoadError));

	/** The active model is a plain build123d script with no parameter schema. */
	activeModelIsScript = $derived(this.activeModel?.parametric === false);
	activeModelRenderable = $derived(isModelRenderable(this.activeModel));

	/** The active model is a spec: values only, so no Base preset, no source defaults and no geometry. */
	activeModelIsSpec = $derived(this.activeModel?.role === 'spec');

	/** The model whose README shows: the open one, unless it is showing one of a component's or spec's. */
	readmeModel = $derived(this.models.find((m) => m.id === this.readmeModelId) ?? this.activeModel);
	/** That README belongs to another model than the open one. */
	readmeIsBorrowed = $derived(
		this.readmeModelId !== null
			&& this.readmeModelId !== this.activeModelId
			&& this.readmeModel?.id === this.readmeModelId,
	);

	/** The active model sits in a read-only library: only user-scope presets can change. */
	activeLibraryReadOnly = $derived(
		Boolean(this.activeModel && this.readOnlyLibraryIds.has(this.activeModel.library_id)),
	);

	selectedPreset = $derived(this.presetByKey(this.selectedPresetKey));

	/** The active model has loaded. Until then `activeModel` and `params` belong to the one before it. */
	private activeModelLoaded = $derived(
		this.activeModel !== null && this.activeModel.id === this.activeModelId && !this.modelLoading,
	);

	/** The active model is loaded, and can be edited and saved. */
	activeModelReady = $derived(this.activeModelLoaded && !this.activeModelBroken);
	canSearchParams = $derived(this.activeModelReady && !this.activeModelIsScript && this.fields.length > 0);

	/**
	 * The failure of what is on screen. A load or build still running has none yet: what is in hand belongs to
	 * the model or values before it.
	 */
	private screenError = $derived.by<ScreenError | undefined>(() => {
		if (!this.activeModelId || this.modelLoading) return undefined;
		const failure = this.modelFailure;
		if (failure?.stage === 'load' || failure?.stage === 'parse') {
			const { summary, message, traceback } = failure;
			return { stage: 'load', message, summary, traceback };
		}

		const status = this.status;
		if (this.rendering || (status.kind !== 'ok' && status.kind !== 'error')) return undefined;
		// Values changed since, by a slider still being dragged, have not been built.
		if (this.isOutdated(status.buildKey)) return undefined;
		if (status.kind === 'ok') {
			const { previewWarning, previewTraceback } = status;
			return previewWarning
				? { stage: 'reference', message: previewWarning, traceback: previewTraceback }
				: undefined;
		}
		// A failed export or the like says nothing about the model.
		if (status.action) return undefined;
		const { error, summary, traceback } = status;
		const stage = status.stage === 'layout' ? 'layout' : status.buildKey ? 'build' : 'load';
		return { stage, message: error, summary, traceback };
	});

	/**
	 * What is on screen, for `slidercad-cli show --current`. While a model loads or cannot be read, only which
	 * one it is and what failed: the values still belong to the model before it.
	 */
	openModelReport = $derived.by<OpenModelReport>(() => {
		if (!this.activeModelId) return { model: '' };
		const model = this.activeModelId;
		const failed = this.screenError && { error: this.screenError };
		if (!this.activeModelReady || this.activeModelIsScript) return { model, ...failed };
		const links = $state.snapshot(this.paramLinks);
		return {
			model,
			...failed,
			preset: this.selectedPresetKey,
			params: $state.snapshot(this.params),
			component_presets: $state.snapshot(this.selectedComponentPresets),
			...(Object.keys(links).length > 0 ? { links } : {}),
			...(this.activeLayout ? { layout: this.activeLayout } : {}),
		};
	});

	private isCurrentModel(modelId: string): boolean {
		return this.activeModelId === modelId;
	}

	private presetByKey(key: string): Preset | null {
		return this.presets.find((p) => p.key === key) ?? null;
	}

	/** Whether the active model has a preset. All but a spec have the base preset, listed or not. */
	private hasPreset(key: string): boolean {
		return this.presetByKey(key) !== null || (key === BASE_PRESET_KEY && !this.activeModelIsSpec);
	}

	/** Selects a preset with its values; null is the base preset. */
	private applyPreset(preset: Preset | null): void {
		this.selectedPresetKey = preset?.key ?? BASE_PRESET_KEY;
		this.selectedComponentPresets = extractComponentPresetSelections(preset, this.fields, this.components);
		this.paramLinks = extractPresetLinks(preset, this.fields);
		this.liveLinkErrors = {};
		this.params = presetValues(preset, this.defaults);
		this.refreshLiveLinkErrors();
	}

	/** The open model's defaults can be rewritten in its source file (update-defaults). */
	canUpdateSource = $derived(
		Boolean(this.activeModel?.parametric && !this.activeModelIsSpec && !this.activeLibraryReadOnly),
	);

	presetDefaults = $derived.by<ParamsRecord>(() => presetValues(this.selectedPreset, this.defaults));

	presetLinks = $derived.by<Record<string, string>>(() => extractPresetLinks(this.selectedPreset, this.fields));

	presetComponentPresets = $derived.by<Record<string, string>>(() =>
		extractComponentPresetSelections(this.selectedPreset, this.fields, this.components),
	);

	effectiveComponentPresets = $derived.by<Record<string, string>>(() =>
		significantComponentPresets(this.selectedComponentPresets, this.params, this.defaults, this.fields),
	);

	/**
	 * Groups whose picked component preset is a user preset, which a library preset cannot carry
	 * with it: one warning each, for a save into the library.
	 */
	userComponentPresetWarnings = $derived<string[]>(
		findUserComponentPresetWarnings(this.fields, this.components, this.effectiveComponentPresets),
	);

	effectivePresetComponentPresets = $derived.by<Record<string, string>>(() =>
		significantComponentPresets(this.presetComponentPresets, this.presetDefaults, this.defaults, this.fields),
	);

	paramsModified = $derived(
		!paramsEqual(this.params, this.presetDefaults)
			|| !paramsEqual(this.effectiveComponentPresets, this.effectivePresetComponentPresets)
			|| !paramsEqual(this.paramLinks, this.presetLinks),
	);

	// Render & status
	buildStartedAt = $state<number | null>(null);
	rendering = $derived(this.buildStartedAt !== null);
	/** The values and the layout now chosen, built or not, as makeRenderKey has them. */
	currentKey = $derived.by(() => (this.activeModelId ? this.makeRenderKey(this.activeModelId, this.params) : ''));
	/** The build under way: what it is called, for its output, and what it is of, as currentKey has it. */
	private building = $state.raw<{ id: string; key: string } | null>(null);
	/** What that build has printed, as far as is known: see followOutput. */
	private printed = $state('');
	/** The same, and '' while a change that is not built yet makes it the output of other values. */
	liveOutput = $derived(this.building?.key === this.currentKey ? this.printed : '');
	exporting = $state(false);
	hasMesh = $state(false);
	/** The reference parts on screen, as the active model has them. */
	referenceParts = $state<ReferencePartInfo[]>([]);
	referencePartIds = $derived(this.referenceParts.map(({ id }) => id));
	/** Whether they are of values before those of the parts on screen, until their replacement is built. */
	private referenceOutdated = false;
	observedHasPreview = $state(false);
	showReference = $state(true);
	/** Opacities picked in the Reference menu, by model: a model-wide override and/or per-part overrides. Kept only until the app closes. */
	private referenceOpacityOverrides = $state<Record<string, { all?: number; parts: Record<string, number> }>>({});
	private activeReferenceOverride = $derived(
		this.referenceOpacityOverrides[this.activeModelId ?? ''] ?? { parts: {} },
	);
	/** Overridden opacities resolved for the reference parts currently on screen, by part ID. */
	private activeReferenceOverrides = $derived.by<Record<string, number>>(() => {
		const { all, parts } = this.activeReferenceOverride;
		const resolved: Record<string, number> = {};
		for (const id of this.referencePartIds) {
			if (id in parts) resolved[id] = parts[id];
			else if (all !== undefined) resolved[id] = all;
		}
		return resolved;
	});
	/** The opacity of each reference part on screen, by part ID. */
	effectiveReferenceOpacities = $derived<Record<string, number>>(
		Object.fromEntries(
			this.referenceParts.map(({ id, defaultOpacity }) => [
				id,
				this.activeReferenceOverrides[id] ?? defaultOpacity,
			]),
		),
	);
	/** Lowest and highest reference opacity on screen; they differ when the parts do. */
	referenceOpacity = $derived(referenceOpacityRange(this.effectiveReferenceOpacities));
	showReferenceEdges = $state(DEFAULT_SHOW_REFERENCE_EDGES);
	referenceEdgeOpacity = $state(DEFAULT_REFERENCE_EDGE_OPACITY);
	referenceDisplayCustomized = $derived(
		isReferenceDisplayCustomized(
			this.activeReferenceOverride.all !== undefined
				|| this.referencePartIds.some((id) => id in this.activeReferenceOverride.parts),
			this.showReferenceEdges,
			this.referenceEdgeOpacity,
		),
	);
	activeModelHasPreview = $derived(
		Boolean(this.activeModel?.has_preview) || this.observedHasPreview || this.referencePartIds.length > 0,
	);
	status = $state<StatusState>({ kind: 'idle' });
	/** Whether the latest build of the active model failed; kept separate from `status` so side-action errors cannot hide it. */
	private buildFailed = $state(false);

	/** Which stage of the active model failed, if any: the one answer the viewport and parameters pane share. */
	modelFailure = $derived(
		modelFailure({
			activeModel: this.activeModel,
			modelLoadError: this.modelLoadError,
			modelLoadTraceback: this.modelLoadTraceback,
			modelLoadSummary: this.modelLoadSummary,
			modelLoadOutput: this.modelLoadOutput,
			status: this.status,
		}),
	);

	/** The active model can be exported now. A failed export or slicer says nothing about it, so it may try again. */
	canExport = $derived(
		this.activeModel !== null
			&& this.activeModelRenderable
			&& !this.activeModelBroken
			&& !this.buildFailed
			&& !this.rendering
			&& !this.exporting
			&& !this.modelLoading
			&& (this.modelFailure === null || this.modelFailure.stage === 'action'),
	);

	private viewport: CadViewportController | null = null;
	/** The last build, while there is no 3D view yet to draw it in. */
	private pendingRender: { modelId: string; shapes: RenderedShapes; camera: CameraChange } | null = null;
	/** The open model has not been framed with its reference geometry yet, only with its parts or not at all. */
	private needsSettling = false;
	private meshes = new MeshStore();
	/** The parts on screen are built, and their reference geometry is still on its way. */
	buildingReference = $state(false);
	/** Unsaved values by model, for when one opens again. */
	private paramMemory = new SvelteMap<string, ParamSnapshot>();
	/** The models whose values are changed and not saved in a preset. */
	unsavedModelIds = $derived.by<ReadonlySet<string>>(() => {
		const ids = new Set(this.paramMemory.keys());
		// What is remembered of the open model is from when it opened.
		if (this.activeModelId && this.activeModelReady) {
			if (this.paramsModified) ids.add(this.activeModelId);
			else ids.delete(this.activeModelId);
		}
		return ids;
	});
	private nullableGroupMemory = new Map<string, { values: ParamsRecord; links: Record<string, string> }>();
	/** Undo and redo for the active model's parameters; cleared when another model opens. */
	private history = new ParamHistory();
	canUndo = $state(false);
	canRedo = $state(false);
	private latestRenderSeq = 0;
	/** Settles when the build on its way does, however it ends. */
	private currentBuild: Promise<void> = Promise.resolve();
	private renderAbort: AbortController | null = null;
	/** What is on screen: its values, as currentKey has them, whether with reference geometry, and its status. */
	private lastRendered: { key: string; withPreview: boolean; status: StatusState } | null = null;
	private inFlightRenderWithPreview: boolean | null = null;
	private debounceTimer: ReturnType<typeof setTimeout> | null = null;
	private reloadBadgeTimer: ReturnType<typeof setTimeout> | null = null;
	private statusMessageTimer: ReturnType<typeof setTimeout> | null = null;
	private statusBeforeMessage: StatusState | null = null;
	private unsubscribeSSE: (() => void) | null = null;
	private initialized = false;
	private fileReloadInFlight: Promise<void> | null = null;
	/** The file to reload next, '' for several and null for none. */
	private queuedFileChangedPath: string | null = null;

	attachViewport(controller: CadViewportController | null): void {
		this.viewport = controller;
		if (controller) {
			controller.setTheme(this.theme);
			this.showReference = controller.getShowReference();
			this.showReferenceEdges = controller.getShowReferenceEdges();
			this.referenceEdgeOpacity = controller.getReferenceEdgeOpacity();
			this.renderPending();
		}
	}

	/** Draws the last build, once there is a 3D view to draw it in. */
	private renderPending(): DrawResult | null {
		if (!this.viewport || !this.pendingRender || !this.isCurrentModel(this.pendingRender.modelId)) return null;
		const { modelId, shapes, camera } = this.pendingRender;
		this.pendingRender = null;
		this.hasMesh = true;
		return this.viewport.renderShapes(
			modelId,
			shapes,
			camera,
			this.referencePartIds,
			this.activeReferenceOverrides,
		);
	}

	toggleShowReference(): void {
		this.showReference = !this.showReference;
		this.viewport?.setReferenceVisibility(this.referencePartIds, this.showReference);
		const needsPreviewRender = this.rendering
			? this.inFlightRenderWithPreview === false
			: !this.lastRendered?.withPreview;
		if (this.showReference && this.activeModelHasPreview && needsPreviewRender) {
			void this.triggerRender(false, true);
		}
	}

	/** Overrides the opacity of all the active model's reference geometry, including parts added in later builds. */
	setReferenceOpacity(opacity: number): void {
		if (!this.activeModelId) return;
		const clamped = clampReferenceOpacity(opacity);
		this.referenceOpacityOverrides[this.activeModelId] = { all: clamped, parts: {} };
		this.viewport?.setReferenceOpacities(uniformOpacities(this.referencePartIds, clamped));
	}

	/** Overrides the opacity of one of the active model's reference parts. */
	setReferencePartOpacity(partId: string, opacity: number): void {
		if (!this.activeModelId) return;
		const clamped = clampReferenceOpacity(opacity);
		const prev = this.activeReferenceOverride;
		this.referenceOpacityOverrides[this.activeModelId] = {
			...prev,
			parts: { ...prev.parts, [partId]: clamped },
		};
		this.viewport?.setReferenceOpacities({ [partId]: clamped });
	}

	toggleShowReferenceEdges(): void {
		this.showReferenceEdges = !this.showReferenceEdges;
		this.viewport?.setReferenceEdges(this.referencePartIds, this.showReferenceEdges);
	}

	setReferenceEdgeOpacity(opacity: number): void {
		const clamped = clampReferenceOpacity(opacity);
		this.referenceEdgeOpacity = clamped;
		this.viewport?.setReferenceEdgeOpacity(this.referencePartIds, clamped);
	}

	resetReferenceDisplay(): void {
		delete this.referenceOpacityOverrides[this.activeModelId ?? ''];
		this.viewport?.setReferenceOpacities(modelReferenceOpacities(this.referenceParts));
		this.setReferenceEdgeOpacity(DEFAULT_REFERENCE_EDGE_OPACITY);
		if (this.showReferenceEdges !== DEFAULT_SHOW_REFERENCE_EDGES) {
			this.toggleShowReferenceEdges();
		}
	}

	async init(): Promise<void> {
		if (this.initialized) return;
		this.initialized = true;

		const savedTheme = readStored(THEME_STORAGE_KEY);
		if (savedTheme) this.applyThemeDom(savedTheme);

		this.unsubscribeSSE = api.subscribeEvents({
			onFileChanged: (path) => {
				void this.handleFileChanged(path);
			},
			onPresetsChanged: (path) => {
				void this.handlePresetsChanged(path);
			},
			onVariablesChanged: () => {
				void this.handleVariablesChangedSSE();
			},
			onReadOnlyLibraryChanged: (event) => this.noteReadOnlyChange(event),
			onReadmeChanged: () => this.handleReadmeChanged(),
			onFoldersChanged: () => {
				void this.refreshModels();
			},
			onWorkerError: (err) => {
				this.workerError = err;
				// The request that it ended may have failed already, which says more: what the model had printed.
				const isShown = this.status.kind === 'error' && this.status.code === WORKER_ERROR;
				if (this.activeModelId && !isShown) {
					this.status = { kind: 'error', action: 'Worker error', error: err };
				}
			},
			onSetupProgress: (evt) => {
				this.setupProgress = evt;
			},
			onSetupLog: ({ line }) => {
				if (line) this.setupLogs = [...this.setupLogs, line].slice(-MAX_SETUP_LOG_LINES);
			},
			onReconnect: () => {
				void this.handleSSEReconnect();
			},
		});

		await this.loadConfig();
		void this.variables.refresh();
		if (this.hasDesktop) {
			void this.refreshSkillsStatus();
		}
		if (this.needsOnboarding) {
			this.onboardingOpen = true;
			return;
		}
		void this.refreshAppUpdate();
		await this.refreshModels();
		// Library info comes from the worker's model discovery, so ask only after it ran.
		void this.refreshLibraryStatus('auto');
	}

	/** Refreshes agent skill status. Failures are non-fatal and leave the badge off. */
	async refreshSkillsStatus(): Promise<void> {
		if (!this.hasDesktop) return;
		try {
			this.skillsStatus = await api.getSkillsStatus();
		} catch {
			// A missing or failing status must never block the app.
		}
	}

	/** Updates every out-of-date copy of the skill that SliderCAD wrote and nobody has edited. */
	async updateSkills(): Promise<void> {
		try {
			const outdated = updatableSkillTargetIds(this.skillsStatus?.targets ?? []);
			this.skillsStatus = (await api.installSkills(outdated)).status;
		} catch (err) {
			// A folder may have changed since the list was read; show it as it is now.
			void this.refreshSkillsStatus();
			throw err;
		}
	}

	private acknowledgingSkillUpdate = false;

	/**
	 * Clears the update dot once the user has seen the AI Agents tab. The rows
	 * there still say what is out of date, so nothing is lost by clearing it.
	 */
	async acknowledgeSkillUpdate(): Promise<void> {
		if (!this.hasPendingSkillUpdate || this.acknowledgingSkillUpdate) return;
		this.acknowledgingSkillUpdate = true;
		try {
			this.skillsStatus = (await api.dismissSkillUpdate()).status;
		} catch {
			// The dot simply stays; it must never block the dialog.
		} finally {
			this.acknowledgingSkillUpdate = false;
		}
	}

	/**
	 * The automatic release check made when the app starts. The server decides
	 * whether it reaches GitHub (automatic checks on and the cached answer
	 * expired). Offline and other failures leave the notice as it was.
	 */
	async refreshAppUpdate(): Promise<void> {
		const ticket = this.appUpdateSeq.begin();
		try {
			const status = await api.getAppUpdateStatus('auto');
			if (this.appUpdateSeq.isLatest(ticket)) this.appUpdate = status;
		} catch {
			// An update check must never get in the way.
		}
	}

	/**
	 * Refreshes library update state, from the cache unless `check` lets it ask
	 * GitHub. Failures of the user's own check (`now`) are thrown for the caller
	 * to show; others leave the state as it was.
	 */
	async refreshLibraryStatus(check?: UpdateCheck): Promise<void> {
		const ticket = this.libraryStatusSeq.begin();
		try {
			const resp = await api.getLibrariesStatus(check);
			if (!this.libraryStatusSeq.isLatest(ticket)) return;
			this.libraryStatuses = statusesById(resp.libraries);
			this.libraryCheckError = resp.check_error ?? '';
		} catch (err) {
			if (check === 'now') throw err;
		}
	}

	/**
	 * The user's Check for updates: asks GitHub for every library's latest
	 * version, then records where each library SliderCAD did not download came
	 * from, if its files are that version exactly. One that differs is left to
	 * its row, which offers Update with the usual warning.
	 */
	async checkLibraryUpdates(): Promise<void> {
		await this.refreshLibraryStatus('now');
		for (const st of Object.values(this.libraryStatuses)) {
			if (!st.adoptable || !st.latest_commit) continue;
			try {
				await this.adoptLibrary(st.id, st.latest_commit);
			} catch (err) {
				if (!(err instanceof ApiRequestError && err.code === 'library_modified')) throw err;
			}
		}
	}

	/** Records an untracked library's origin when it matches `commit`; throws ApiRequestError otherwise. */
	async adoptLibrary(id: string, commit: string): Promise<Stoppable<LibraryAdoptResponse>> {
		const resp = await api.adoptLibrary(id, commit);
		await this.afterLibraryChange(resp);
		return resp;
	}

	/** Updates a library to `commit`. The worker reloads and the model list refreshes through file-changed. */
	async updateLibrary(id: string, opts: UpdateLibraryRequest): Promise<Stoppable<LibraryUpdateResponse>> {
		const resp = await api.updateLibrary(id, opts);
		await this.afterLibraryChange(resp);
		return resp;
	}

	/**
	 * Installs a library from GitHub, or adds one already downloaded, and points
	 * the app at it. Throws ApiRequestError when the server refuses.
	 */
	async installLibrary(req: InstallLibraryRequest): Promise<Stoppable<InstallLibraryResponse>> {
		const resp = await api.installLibrarySource(req);
		if (!resp.ok) return resp;
		if (resp.config) await this.applySavedConfig(resp.config);
		if (resp.statuses) this.libraryStatuses = statusesById(resp.statuses);
		return resp;
	}

	private async afterLibraryChange(resp: OkResponse): Promise<void> {
		if (!resp.ok) return;
		// The library's origin lives in config, so re-read it alongside the status.
		await Promise.all([this.loadConfig(), this.refreshLibraryStatus()]);
	}

	/** Adds files reported in a read-only library to its notice, unless the user already dealt with that library. */
	noteReadOnlyChange(event: ReadOnlyLibraryChange): void {
		this.readOnlyNotices = addReadOnlyChange(this.readOnlyNotices, this.handledReadOnlyLibraries, event);
	}

	/** Closes a read-only library's notice and keeps it from coming back this session. */
	dismissReadOnlyNotice(libraryId: string): void {
		this.handledReadOnlyLibraries.add(libraryId);
		this.readOnlyNotices = removeReadOnlyNotice(this.readOnlyNotices, libraryId);
	}

	/**
	 * Moves the new model files a notice lists into the first writable library.
	 * Throws ApiRequestError when the server refuses; nothing has moved then.
	 */
	async moveReadOnlyFiles(notice: ReadOnlyLibraryChange): Promise<TransferFilesResponse> {
		const target = moveTarget(this.config.libraries);
		const paths = movablePaths(notice);
		if (!target || paths.length === 0) throw new Error('There is nothing to move.');
		const resp = await api.transferLibraryFiles(notice.library_id, {
			paths,
			to_library_id: target.id,
			delete_source: true,
		});
		// Acted on: no further notices for this library, even if the notice stays up to say so.
		this.handledReadOnlyLibraries.add(notice.library_id);
		await this.refreshModels();
		return resp;
	}

	/** Lets SliderCAD write into a library again (clears its read-only lock) and closes its notice. */
	async unlockLibrary(libraryId: string): Promise<void> {
		const libraries = this.config.libraries.map((l) => ({
			id: l.id,
			name: l.name,
			path: l.path,
			read_only: l.id === libraryId ? false : Boolean(l.read_only),
		}));
		const resp = await api.saveConfig(libraries, this.config.python_path, this.config.export_dir);
		await this.applySavedConfig(resp);
		this.dismissReadOnlyNotice(libraryId);
	}

	/** Opens the Ask AI Agent dialog for a new model in a library. */
	askForNewModel(libraryId: string): void {
		this.agentPrompt = { libraryId };
	}

	/** Opens a model with its README showing. */
	async viewModelReadme(modelId: string): Promise<void> {
		if (this.activeModelId === modelId) {
			this.showReadme(modelId);
			return;
		}
		this.leavePlace();
		workspaceLayout.show('readme');
		this.explorer.reveal(modelId);
		await this.loadModel(modelId);
	}

	/**
	 * Puts a pane on screen. Beside the README's tab, changing which is in front is a step to go back from,
	 * and the README then opens on the open model's own.
	 */
	showTab(pane: PaneId): void {
		if (workspaceLayout.isOnScreen(pane)) return;
		if (workspaceLayout.frontOf(pane) !== pane && workspaceLayout.tabsWith(pane).includes('readme')) {
			this.leavePlace();
			this.readmeModelId = null;
		}
		workspaceLayout.show(pane);
	}

	/** Puts a pane on screen, in front of its tabs, or collapses it when it already is there. */
	togglePane(pane: PaneId): void {
		if (workspaceLayout.isOnScreen(pane)) workspaceLayout.collapse([pane]);
		else this.showTab(pane);
	}

	/**
	 * Shows a README at one of its headings or from the top, while the open model stays open: its own, or
	 * that of a component or spec it uses.
	 */
	showReadme(modelId: string, headingId?: string): void {
		const sameReadme = modelId === this.readmeModel?.id;
		if (!sameReadme || !workspaceLayout.isOnScreen('readme')) this.leavePlace();
		workspaceLayout.show('readme');
		this.readmeModelId = modelId;
		this.readmeTarget = headingId ? { modelId, headingId } : { modelId, top: 0 };
	}

	goBack(): void {
		this.goTo(this.navigation.step('back', this.currentPlace(), (place) => this.canVisit(place)));
	}

	goForward(): void {
		this.goTo(this.navigation.step('forward', this.currentPlace(), (place) => this.canVisit(place)));
	}

	private currentPlace(): Place | null {
		if (!this.activeModelId) return null;
		return {
			modelId: this.activeModelId,
			tab: workspaceLayout.frontOf('readme'),
			readmeModelId: this.readmeModelId ?? this.activeModelId,
			presetKey: this.activeModelLoaded ? this.selectedPresetKey : undefined,
			parametersTop: this.parametersPane?.scrollTop ?? 0,
			readmeTop: this.readmePane?.scrollTop ?? 0,
		};
	}

	/** Remembers the place on screen. Call it just before showing another model or tab in its place. */
	private leavePlace(): void {
		const place = this.currentPlace();
		if (place) this.navigation.leave(place);
	}

	/** Whether a place still exists and would look different from the one on screen. */
	private canVisit(place: Place): boolean {
		if (!this.models.some((m) => m.id === place.modelId)) return false;
		if (place.modelId !== this.activeModelId) return true;
		const otherReadme =
			place.readmeModelId !== (this.readmeModelId ?? this.activeModelId)
			&& this.models.some((m) => m.id === place.readmeModelId);
		// What is collapsed stays so, and looks the same whichever tab it has in front.
		const otherTab = !workspaceLayout.isCollapsed(place.tab) && !workspaceLayout.isOnScreen(place.tab);
		return otherTab || (otherReadme && workspaceLayout.isOnScreen('readme'));
	}

	private goTo(place: Place | null): void {
		if (!place) return;
		const { modelId, readmeModelId } = place;
		if (modelId !== this.activeModelId) {
			this.explorer.reveal(modelId);
			// Unsaved edits are remembered with their preset, and naming one would discard them.
			void this.loadModel(modelId, this.paramMemory.has(modelId) ? undefined : place.presetKey);
		}
		workspaceLayout.bringToFront(place.tab);
		this.readmeModelId = readmeModelId;
		this.parametersTarget = { modelId, top: place.parametersTop };
		this.readmeTarget = { modelId: readmeModelId, top: place.readmeTop };
	}

	/**
	 * Opens the dialog for `action` on one of a model's presets. Presets are
	 * loaded only for the open model, so another model opens first, with that
	 * preset applied; the open model's selection is left as it is.
	 */
	async openPresetAction(modelId: string, presetKey: string, action: PresetAction): Promise<void> {
		if (!(await this.openModelForPresets(modelId, presetKey))) return;
		if (action === 'verify') {
			this.presetDetailsKey = presetKey;
			this.presetDetailsModalOpen = true;
		} else {
			this.presetActionTarget = { modelId, key: presetKey, action };
		}
	}

	/** The preset an open `action` dialog is for, while its model is still the open one. */
	presetForAction(action: Exclude<PresetAction, 'verify'>): Preset | null {
		const target = this.presetActionTarget;
		if (!target || target.action !== action || this.activeModel?.id !== target.modelId) return null;
		return this.presetByKey(target.key);
	}

	/** Opens Manage Presets for a model, opening the model first if needed. */
	async openManagePresets(modelId: string): Promise<void> {
		if (await this.openModelForPresets(modelId)) {
			this.managePresetsModalOpen = true;
		}
	}

	private async openModelForPresets(modelId: string, presetKey?: string): Promise<boolean> {
		if (this.activeModelId !== modelId) {
			await this.selectModel(modelId, presetKey);
		}
		return this.activeModel?.id === modelId;
	}

	viewLibraryReadme(libraryId: string): void {
		this.readmeLibraryId = libraryId;
	}

	private handleReadmeChanged(): void {
		this.readmeRevision++;
		// Which models and libraries have a README may have changed too.
		void this.refreshModels();
	}

	/** Opens Manage Libraries, optionally scrolled to one library's row. */
	openManageLibraries(focusLibraryId: string | null = null): void {
		this.librariesFocusId = focusLibraryId;
		this.librariesOpen = true;
	}

	/** The user's Check for Updates: always asks GitHub, and reports failures. */
	async checkForAppUpdate(): Promise<AppUpdateStatus> {
		const ticket = this.appUpdateSeq.begin();
		const status = await api.getAppUpdateStatus('now');
		if (this.appUpdateSeq.isLatest(ticket)) this.appUpdate = status;
		return status;
	}

	private acknowledgingAppUpdate = false;

	/** Clears the Settings badge once General has been seen; its update card stays. */
	async acknowledgeAppUpdate(): Promise<void> {
		const version = this.appUpdate?.latest_version;
		if (!this.hasPendingAppUpdate || !version || this.acknowledgingAppUpdate) return;
		this.acknowledgingAppUpdate = true;
		const ticket = this.appUpdateSeq.begin();
		try {
			const status = await api.dismissAppUpdate(version);
			if (this.appUpdateSeq.isLatest(ticket)) this.appUpdate = status;
		} catch {
			// The dot simply stays; it must never block the dialog.
		} finally {
			this.acknowledgingAppUpdate = false;
		}
	}

	destroy(): void {
		this.cancelPendingRender();
		if (this.reloadBadgeTimer) {
			clearTimeout(this.reloadBadgeTimer);
			this.reloadBadgeTimer = null;
		}
		this.clearStatusMessageTimer();
		this.unsubscribeSSE?.();
		this.unsubscribeSSE = null;
		this.initialized = false;
	}

	private async handleSSEReconnect(): Promise<void> {
		await this.loadConfig();
		void this.variables.refresh();
		if (!this.needsOnboarding) {
			await this.refreshModels();
		}
	}

	private applyThemeDom(themeName: string): void {
		const t = normalizeTheme(themeName);
		this.theme = t;
		document.documentElement.setAttribute('data-theme', t);
		document.body.removeAttribute('data-theme');
		this.viewport?.setTheme(t);
		writeStored(THEME_STORAGE_KEY, t);
	}

	sectionStyle = $derived<SectionStyle>(this.config.section_style === 'cards' ? 'cards' : 'full-width');

	setTheme(theme: string): Promise<void> {
		this.applyThemeDom(theme);
		applyAccentColors(this.theme, this.accentColors);
		return this.saveAppearance({ theme });
	}

	/** The user's own accent colours for the current theme. */
	accentColors = $derived<AccentColors>(this.config.theme_colors?.[this.theme] ?? {});

	/** Shows a colour without saving it, while its slider is dragged. */
	previewAccentColor(role: AccentRole, hex: string): void {
		applyAccentColors(this.theme, { ...this.accentColors, [role]: hex });
	}

	/** Saves a colour for the current theme; null goes back to the theme's own. */
	setAccentColor(role: AccentRole, hex: string | null): Promise<void> {
		const colors = { ...this.accentColors };
		if (hex) colors[role] = hex;
		else delete colors[role];
		applyAccentColors(this.theme, colors);
		return this.saveAppearance({ theme_colors: { ...this.config.theme_colors, [this.theme]: colors } });
	}

	setSectionStyle(section_style: SectionStyle): Promise<void> {
		return this.saveAppearance({ section_style });
	}

	private saveAppearance(change: Partial<AppearanceConfig>): Promise<void> {
		this.config = { ...this.config, ...change };
		return api.saveAppearance(change);
	}

	setExportFilename(name: string): void {
		this.exportFilename = name;
		this.exportFilenameEdited = true;
	}

	/** Goes back to the suggested name: the one for what is on screen, or `suggested` for another layout's. */
	resetExportFilename(suggested = this.defaultExportFilename): void {
		this.exportFilename = suggested;
		this.exportFilenameEdited = false;
	}

	async loadConfig(): Promise<void> {
		try {
			const resp = await api.getConfig();
			this.takeConfig(resp);
			// Never cleared here: the server forgets the error at the next save, often before the user has read it.
			if (resp.config_error) {
				this.configProblem = { error: resp.config_error, backupPath: resp.corrupt_backup_path ?? '' };
			}
			if (resp.config.theme) {
				this.applyThemeDom(resp.config.theme);
			}
			// Not before the config is known: until then theme-init.js's copy is on the page.
			applyAccentColors(this.theme, this.accentColors);
		} catch (err) {
			this.workerError = errorMessage(err);
		}
	}

	/** Takes in the settings, and what the server says about itself along with them. */
	private takeConfig(resp: ConfigResponse): void {
		this.config = { ...resp.config, libraries: resp.config.libraries ?? [] };
		this.needsOnboarding = resp.needs_onboarding;
		this.hasDesktop = resp.has_desktop;
		this.updatesCheckEnabled = resp.updates_check_enabled;
		this.os = resp.os;
		this.appVersion = resp.version;
		this.workerError = resp.worker_error;
		this.previousCrash = resp.previous_crash ?? null;
	}

	dismissPreviousCrash(): void {
		this.previousCrash = null;
		// If this does not arrive, the notice comes back with the next load.
		api.dismissCrash().catch(() => {});
	}

	clearSetupStream(): void {
		this.setupProgress = null;
		this.setupLogs = [];
	}

	openOnboarding(): void {
		this.settingsOpen = false;
		this.librariesOpen = false;
		this.clearSetupStream();
		this.onboardingOpen = true;
	}

	async skipOnboarding(): Promise<void> {
		this.onboardingOpen = false;
		this.needsOnboarding = false;
		this.clearSetupStream();
		try {
			const resp = await api.saveConfig(this.config.libraries, this.config.python_path, this.config.export_dir, {
				onboarding_skipped: true,
			});
			await this.applySavedConfig(resp);
			void this.refreshAppUpdate();
		} catch (err) {
			this.workerError = errorMessage(err);
		}
	}

	async finishOnboarding(resp: ConfigResponse): Promise<void> {
		this.onboardingOpen = false;
		this.clearSetupStream();
		await this.applySavedConfig(resp);
		void this.refreshAppUpdate();
		if (!this.activeModelId && this.models.length > 0) {
			void this.selectModel(this.models[0].id);
		}
	}

	private closeModelModals(): void {
		this.createPresetModalOpen = false;
		this.updatePresetModalOpen = false;
		this.comparePresetModalOpen = false;
		this.presetDetailsModalOpen = false;
		this.presetDetailsKey = null;
		this.managePresetsModalOpen = false;
		this.updateSourceModalOpen = false;
		this.exportModalOpen = false;
		this.presetActionTarget = null;
	}

	/** Closes the open model, and has the worker forget it. Its unsaved values are there when it opens again. */
	async closeActiveModel(): Promise<void> {
		const modelId = this.activeModelId;
		if (!modelId) return;
		const builtFor = this.buildStartedAt === null ? null : Date.now() - this.buildStartedAt;
		this.leavePlace();
		this.rememberUnsavedValues();
		this.clearActiveModel();
		// The page has let go of the model, and a worker that does not answer holds none.
		const closed = api.closeModel(modelId).then(
			() => true,
			() => true,
		);
		if (builtFor === null) {
			await closed;
			return;
		}
		// The worker answers nothing until a build is over, which one that hangs never is. Stopping it frees the
		// model too. When another one has opened meanwhile, its own Cancel does that.
		const patience = Math.max(0, CLOSE_PATIENCE_MS - builtFor);
		const outOfPatience = new Promise<boolean>((resolve) => setTimeout(() => resolve(false), patience));
		if ((await Promise.race([closed, outOfPatience])) || this.activeModelId) return;
		await api.cancelRender().catch(() => undefined);
	}

	clearActiveModel(): void {
		this.dynamic.reset();
		this.abandonBuild();
		this.clearHistory();
		this.activeModelId = null;
		this.needsSettling = false;
		this.modelLoading = false;
		this.components = {};
		this.selectedComponentPresets = {};
		this.paramLinks = {};
		this.liveLinkErrors = {};
		this.nullableGroupMemory.clear();
		this.selectedPresetKey = BASE_PRESET_KEY;
		this.setLastExport('');
		this.nameExport('');
		this.lastRendered = null;
		this.clearStatusMessageTimer();
		this.status = { kind: 'idle' };
		this.clearModel(null);
	}

	/** Leaves the open model without values or geometry, for when it closes or cannot be read. */
	private clearModel(model: ModelInfo | null, failure?: Failure): void {
		this.closeModelModals();
		this.activeModel = model;
		this.fields = [];
		this.defaults = {};
		this.paramLinks = {};
		this.liveLinkErrors = {};
		this.params = {};
		this.setLayouts([]);
		this.presets = [];
		this.preferredKey = '';
		this.observedHasPreview = false;
		this.buildFailed = false;
		this.clearGeometry();
		this.setModelLoadFailure(failure);
	}

	/** Takes in a model's layouts. The assembled parts take the place of a layout that is not there any more. */
	private setLayouts(layouts: LayoutInfo[]): void {
		this.layouts = layouts;
		if (!this.isLayout(this.activeLayout)) this.activeLayout = '';
	}

	private isLayout(key: string): boolean {
		return key === '' || this.layouts.some((layout) => layout.key === key);
	}

	private setLastExport(path: string, isDir = false): void {
		this.lastExportPath = path;
		this.lastExportIsDir = isDir;
	}

	private setModelLoadFailure(failure?: Failure): void {
		this.modelLoadError = failure?.error ?? '';
		this.modelLoadTraceback = failure?.traceback ?? '';
		this.modelLoadSummary = failure?.summary ?? '';
		this.modelLoadOutput = failure?.output ?? '';
	}

	/** Takes the model out of the 3D view, and forgets a build that waits for the view to be there. */
	private clearGeometry(): void {
		this.hasMesh = false;
		this.referenceParts = [];
		this.renderParts = [];
		this.pendingRender = null;
		this.meshes.clear();
		this.viewport?.clear();
	}

	/** Names the next export after the model, in place of what the user typed for the one before. */
	private nameExport(filename: string): void {
		this.defaultExportFilename = filename;
		this.resetExportFilename();
	}

	async applySavedConfig(resp: ConfigResponse): Promise<void> {
		const before = this.config.libraries;
		this.takeConfig(resp);

		const { libraries } = this.config;
		const pathOf = (id: string) => libraries.find((library) => library.id === id)?.path;
		for (const { id, path } of before) {
			if (pathOf(id) !== path) this.forgetLibrary(id);
		}
		await this.refreshModels();

		// Drop statuses of libraries that are gone, then re-read the rest: an added,
		// moved or re-pointed library changes what the Explorer shows for it.
		this.libraryStatuses = statusesById(
			Object.values(this.libraryStatuses).filter(({ id }) => pathOf(id) !== undefined),
		);
		void this.refreshLibraryStatus();

		if (this.activeModelId && !this.models.some((m) => m.id === this.activeModelId)) {
			this.clearActiveModel();
		}
	}

	/** Drops what is open or unsaved of a library that was removed or is in another folder now. */
	private forgetLibrary(libraryId: string): void {
		for (const modelId of this.paramMemory.keys()) {
			if (modelId.startsWith(`${libraryId}/`)) this.paramMemory.delete(modelId);
		}
		if (this.activeModel?.library_id === libraryId) this.clearActiveModel();
	}

	async refreshModels(): Promise<void> {
		if (!this.hasLibraries) {
			this.clearModelList();
			this.modelsError = '';
			this.refreshSourceControl();
			return;
		}
		this.modelsLoading = true;
		this.modelsError = '';
		try {
			const resp = await api.listModels();
			if (resp.libraries) {
				this.config = { ...this.config, libraries: resp.libraries };
			}
			this.libraryErrors = resp.library_errors ?? {};
			this.emptyFolders = resp.empty_folders ?? [];
			this.helpers = resp.helpers ?? [];
			this.librariesWithReadme = new Set(resp.libraries_with_readme ?? []);
			if (!resp.ok) {
				this.models = [];
				this.modelsError = resp.error || 'Failed to list models';
			} else {
				this.models = resp.models ?? [];
				if (this.activeModel) {
					const refreshed = this.models.find((m) => m.id === this.activeModel?.id);
					if (refreshed) {
						this.activeModel = {
							...this.activeModel,
							tags: refreshed.tags,
							library_tags: refreshed.library_tags,
							user_tags: refreshed.user_tags,
							presets: refreshed.presets,
							has_readme: refreshed.has_readme,
							preferred_preset: refreshed.preferred_preset,
						};
					}
				}
			}
		} catch (err) {
			this.clearModelList();
			this.modelsError = errorMessage(err);
		} finally {
			this.modelsLoading = false;
			this.refreshSourceControl();
		}
	}

	/** Every change on disk or to the libraries lists the models again, and so may change what git says. */
	private refreshSourceControl(): void {
		if (this.hasDesktop) sourceControl.refreshSoon();
	}

	private clearModelList(): void {
		this.models = [];
		this.emptyFolders = [];
		this.helpers = [];
		this.libraryErrors = {};
	}

	async selectModel(modelId: string, initialPresetKey?: string): Promise<void> {
		if (initialPresetKey && this.isCurrentModel(modelId) && this.activeModelLoaded && !this.modelLoadError) {
			this.selectPreset(initialPresetKey);
			return;
		}
		if (modelId !== this.activeModelId) this.leavePlace();
		await this.loadModel(modelId, initialPresetKey);
	}

	private async loadModel(modelId: string, initialPresetKey?: string): Promise<void> {
		const isDifferentModel = this.activeModelId !== modelId;
		if (isDifferentModel) {
			this.rememberUnsavedValues();
			this.dynamic.reset();
			this.closeModelModals();
			this.clearHistory();
			this.nullableGroupMemory.clear();
			this.referenceParts = [];
			this.observedHasPreview = false;
			this.setLayouts([]);
			this.renderParts = [];
			this.lastRendered = null;
			this.readmeModelId = null;
			this.needsSettling = true;
			// The last build, and what it printed, was of the model before.
			if (this.status.kind !== 'message') this.status = { kind: 'idle' };
		}
		this.activeModelId = modelId;
		this.modelLoading = true;
		this.buildFailed = false;
		this.setModelLoadFailure();
		this.setLastExport('');
		this.nameExport('');
		this.pendingRender = null;
		this.abandonBuild();

		try {
			const resp = await api.getModel(modelId);
			if (!this.isCurrentModel(modelId)) return;
			if (!resp.ok || !resp.model) {
				this.clearModel(null, failureIn(resp, 'Failed to load model schema'));
				return;
			}
			if (resp.model.parse_error) {
				this.clearModel(resp.model, failureIn(resp, resp.model.parse_error));
				return;
			}

			this.takeModel(resp.model, resp);
			const unsaved = this.paramMemory.get(modelId);
			if (initialPresetKey && this.hasPreset(initialPresetKey)) {
				this.applyPreset(this.presetByKey(initialPresetKey));
			} else if (unsaved) {
				this.applyUnsavedValues(unsaved);
			} else {
				this.applyPreset(this.openingPreset());
			}
			this.nameExport(resp.model.local_id.split('/').pop() || modelId);
			this.lastRendered = null;
			this.modelLoading = false;

			await this.triggerRender(isDifferentModel, true);
		} catch (err) {
			if (!this.isCurrentModel(modelId)) return;
			this.clearModel(null, failureOf(err));
		} finally {
			if (this.isCurrentModel(modelId)) this.modelLoading = false;
		}
	}

	/** Takes in a model as the server read it from its file. */
	private takeModel(model: ModelInfo, detail: ModelDetailResponse): void {
		this.activeModel = model;
		this.fields = detail.fields ?? [];
		this.defaults = deepClone(detail.defaults ?? {});
		this.setLayouts(detail.layouts ?? []);
		this.components = detail.components ?? {};
		this.presets = detail.presets ?? [];
		this.applyPreferredKey(detail.preferred_key ?? '');
	}

	/** Keeps the active model's values, if they were changed, for when it opens again. */
	private rememberUnsavedValues(): void {
		if (!this.activeModelId || !this.activeModelLoaded || this.modelLoadError) return;
		if (this.paramsModified) this.paramMemory.set(this.activeModelId, deepClone(this.paramSnapshot()));
		else this.paramMemory.delete(this.activeModelId);
	}

	private applyUnsavedValues(unsaved: ParamSnapshot): void {
		const key = unsaved.selectedPresetKey;
		const preset = this.hasPreset(key) ? this.presetByKey(key) : this.openingPreset();
		this.selectedPresetKey = preset?.key ?? BASE_PRESET_KEY;
		this.selectedComponentPresets = {
			...extractComponentPresetSelections(preset, this.fields, this.components),
			...unsaved.selectedComponentPresets,
		};
		const restoredLinks: Record<string, string> = {};
		for (const [path, varName] of Object.entries(unsaved.links ?? {})) {
			if (findFieldByPath(this.fields, path)) restoredLinks[path] = varName;
		}
		this.paramLinks = restoredLinks;
		let nextParams = normalizeParamsWithFields(
			mergeWithDefaults(this.defaults, unsaved.params, this.fields),
			this.fields,
		);
		if (this.variables.loaded && Object.keys(this.paramLinks).length > 0) {
			const applied = applyVariableValuesToParams(
				nextParams,
				this.paramLinks,
				this.variables.byName,
				this.fields,
			);
			nextParams = applied.params;
			this.liveLinkErrors = applied.errors;
		} else {
			this.liveLinkErrors = {};
		}
		this.params = nextParams;
	}

	/** The preset the active model opens on: its preferred one, else Base (null), else a spec's first. */
	private openingPreset(): Preset | null {
		return this.presetByKey(openingPresetKey(this.presets, this.preferredKey, !this.activeModelIsSpec));
	}

	/** Where to land when the selected preset is gone: Base (null), or for a spec, which has none, its opening preset. */
	private presetAfterLoss(): Preset | null {
		return this.activeModelIsSpec ? this.openingPreset() : null;
	}

	/** Names the selected preset and leaves the values alone. One deleted since makes way for another. */
	private selectPresetKey(key: string): void {
		this.selectedPresetKey = this.hasPreset(key) ? key : (this.presetAfterLoss()?.key ?? BASE_PRESET_KEY);
	}

	selectPreset(presetKey: string): void {
		this.recordUndo();
		this.exportFilenameEdited = false;
		this.nullableGroupMemory.clear();
		this.applyPreset(this.presetByKey(presetKey) ?? this.presetAfterLoss());
		if (this.activeModelId) {
			this.paramMemory.delete(this.activeModelId);
		}
		void this.triggerRender(false);
	}

	/** Selects the preset after (1) or before (-1) the selected one in the picker, wrapping at the ends as it does. */
	stepPreset(step: 1 | -1): void {
		const count = this.presets.length;
		if (count < 2 || this.modelLoading || this.activeModelBroken) return;
		const current = this.presets.findIndex((p) => p.key === this.selectedPresetKey);
		const next = current < 0 && step < 0 ? count - 1 : (current + step + count) % count;
		this.selectPreset(this.presets[next]!.key);
	}

	selectComponentPreset(groupPath: string, presetKey: string): void {
		const normalizedKey = presetKey.trim() || BASE_PRESET_KEY;
		const groupField = collectComponentFields(this.fields).find((f) => f.path === groupPath);
		if (!groupField) return;
		const resolved = componentPresetValues(groupField, normalizedKey, this.components);
		this.recordUndo();
		this.paramLinks = removeLinksUnderPrefix(this.paramLinks, groupPath);
		this.liveLinkErrors = removeLinksUnderPrefix(this.liveLinkErrors, groupPath);
		this.selectedComponentPresets = withComponentPick(
			this.selectedComponentPresets,
			groupField,
			normalizedKey,
			this.components,
		);
		this.params = setParamByPath(this.params, groupPath, resolved);
		void this.triggerRender(false);
	}

	resetComponentGroupToPreset(groupPath: string): void {
		const activeKey = this.selectedComponentPresets[groupPath] || BASE_PRESET_KEY;
		this.selectComponentPreset(groupPath, activeKey);
	}

	toggleNullableGroup(groupPath: string, field: ParamField, enabled: boolean): void {
		this.recordUndo();
		const current = getParamByPath(this.params, groupPath);
		if (!enabled) {
			if (isPlainObject(current)) {
				const prefix = `${groupPath}.`;
				const groupLinks: Record<string, string> = {};
				for (const [path, varName] of Object.entries(this.paramLinks)) {
					if (path.startsWith(prefix)) groupLinks[path] = varName;
				}
				this.nullableGroupMemory.set(groupPath, { values: deepClone(current), links: groupLinks });
			}
			this.paramLinks = removeLinksUnderPrefix(this.paramLinks, groupPath);
			this.liveLinkErrors = removeLinksUnderPrefix(this.liveLinkErrors, groupPath);
			this.params = setParamByPath(this.params, groupPath, null);
		} else {
			const remembered = this.nullableGroupMemory.get(groupPath);
			let nextVal: ParamsRecord;
			let restoredLinks: Record<string, string> | null = null;
			if (remembered) {
				nextVal = deepClone(remembered.values);
				if (Object.keys(remembered.links).length > 0) {
					restoredLinks = {};
					for (const [path, varName] of Object.entries(remembered.links)) {
						if (!this.variables.loaded || this.variables.byName.has(varName)) {
							restoredLinks[path] = varName;
						}
					}
				}
			} else if (field.component_id) {
				const startingKey = field.component_preset || BASE_PRESET_KEY;
				const compKey = this.selectedComponentPresets[groupPath] || startingKey;
				// On the preset it starts from, a component also has the model's group(params=...).
				nextVal =
					compKey === startingKey && !isSpecField(field)
						? getGroupDefaultsForField(field)
						: componentPresetValues(field, compKey, this.components);
			} else {
				nextVal = getGroupDefaultsForField(field);
			}
			let nextParams = setParamByPath(this.params, groupPath, nextVal);
			if (restoredLinks && Object.keys(restoredLinks).length > 0) {
				this.paramLinks = { ...this.paramLinks, ...restoredLinks };
				if (this.variables.loaded || this.variables.byName.size > 0) {
					const applied = applyVariableValuesToParams(
						nextParams,
						this.paramLinks,
						this.variables.byName,
						this.fields,
					);
					nextParams = applied.params;
					this.liveLinkErrors = applied.errors;
				}
			}
			this.params = nextParams;
		}
		void this.triggerRender(false);
	}

	resetParams(): void {
		if (this.activeModelId) {
			this.paramMemory.delete(this.activeModelId);
		}
		this.selectPreset(this.selectedPresetKey);
	}

	private paramSnapshot(): ParamSnapshot {
		return {
			params: this.params,
			selectedPresetKey: this.selectedPresetKey,
			selectedComponentPresets: this.selectedComponentPresets,
			links: { ...this.paramLinks },
		};
	}

	/** Records the state a user change is about to replace; `key` joins quick changes to one parameter. */
	private recordUndo(key = ''): void {
		this.history.record(this.paramSnapshot(), key);
		this.syncHistoryFlags();
	}

	private syncHistoryFlags(): void {
		this.canUndo = this.history.canUndo;
		this.canRedo = this.history.canRedo;
	}

	private clearHistory(): void {
		this.history.clear();
		this.syncHistoryFlags();
	}

	/** Older steps would restore values for parameters that no longer exist. */
	private clearHistoryIfFieldsChange({ fields = [] }: ModelDetailResponse): void {
		if (JSON.stringify(this.fields) !== JSON.stringify(fields)) this.clearHistory();
	}

	/** Puts back the parameters before the last change. Returns false when there was nothing to undo. */
	undoParams(): boolean {
		return this.restoreSnapshot(this.history.undo(this.paramSnapshot()));
	}

	redoParams(): boolean {
		return this.restoreSnapshot(this.history.redo(this.paramSnapshot()));
	}

	private restoreSnapshot(snapshot: ParamSnapshot | null): boolean {
		this.syncHistoryFlags();
		if (!snapshot) return false;
		this.selectPresetKey(snapshot.selectedPresetKey);
		this.selectedComponentPresets = snapshot.selectedComponentPresets;
		this.paramLinks = { ...(snapshot.links ?? {}) };
		if (Object.keys(this.paramLinks).length === 0) {
			this.params = snapshot.params;
			this.liveLinkErrors = {};
		} else if (this.variables.loaded || this.variables.byName.size > 0) {
			const applied = applyVariableValuesToParams(
				snapshot.params,
				this.paramLinks,
				this.variables.byName,
				this.fields,
			);
			this.params = applied.params;
			this.liveLinkErrors = applied.errors;
		} else {
			this.params = snapshot.params;
			this.liveLinkErrors = {};
		}
		void this.triggerRender(false);
		return true;
	}

	/** Whether the values or the layout are no longer those of the build `buildKey`, as while a slider is dragged. */
	isOutdated(buildKey: string | undefined): boolean {
		return Boolean(buildKey) && buildKey !== this.currentKey;
	}

	private makeRenderKey(modelId: string, params: ParamsRecord, layout = this.activeLayout): string {
		return `${modelId}:${layout}:${JSON.stringify(params)}`;
	}

	/** Shows the parts as an export layout has them, or assembled (''). The values stay as they are. */
	selectLayout(layoutKey: string): void {
		if (!this.isLayout(layoutKey)) return;
		this.activeLayout = layoutKey;
		this.resetExportFilename();
		void this.triggerRender(false);
	}

	/**
	 * The parts and the file name of an export layout with the current values, shown or not. The 3D view and the
	 * status stay as they are, also when the layout fails, which throws.
	 */
	async resolveLayoutExportInfo(layoutKey: string, signal?: AbortSignal): Promise<LayoutExportInfo> {
		const modelId = this.activeModelId;
		while (modelId && this.isCurrentModel(modelId)) {
			signal?.throwIfAborted();
			// The worker drops a build when it is asked for another, so the one for the 3D view goes first.
			if (this.rendering) {
				await this.currentBuild;
				continue;
			}
			const params = deepClone(this.params);
			const key = this.makeRenderKey(modelId, params, layoutKey);
			const cache = this.layoutExportInfo;
			const known = cache.get(key);
			if (known) return known;

			const build = await api.renderModel(modelId, params, { preview: false, layout: layoutKey }, signal);
			// Superseded, or of the model or values before a change.
			if (build.superseded || cache !== this.layoutExportInfo) continue;
			if (!build.ok) {
				const { error, traceback, summary, stage, output } = failureIn(build, 'Export layout failed');
				throw new ApiRequestError(error, 200, undefined, traceback, summary, stage, output);
			}
			return this.keepLayoutExportInfo(key, build);
		}
		throw new Error('The model is no longer open');
	}

	private keepLayoutExportInfo(key: string, build: RenderResponse): LayoutExportInfo {
		const info = { parts: build.parts ?? [], exportFilename: build.export_filename ?? '' };
		this.layoutExportInfo.set(key, info);
		return info;
	}

	updateParam(path: string, value: unknown, mode: ParamUpdateMode = 'debounced'): void {
		this.recordUndo(path);
		if (Object.prototype.hasOwnProperty.call(this.paramLinks, path)) {
			const nextLinks = { ...this.paramLinks };
			delete nextLinks[path];
			this.paramLinks = nextLinks;
		}
		if (Object.prototype.hasOwnProperty.call(this.liveLinkErrors, path)) {
			const nextErrors = { ...this.liveLinkErrors };
			delete nextErrors[path];
			this.liveLinkErrors = nextErrors;
		}
		this.params = setParamByPath(this.params, path, value);
		this.cancelScheduledRender();
		if (mode === 'immediate') {
			void this.triggerRender(false);
		} else if (mode === 'debounced') {
			this.debounceTimer = setTimeout(() => {
				this.debounceTimer = null;
				void this.triggerRender(false);
			}, RENDER_DEBOUNCE_MS);
		}
	}

	/** Resets one field back to the given value and optional variable link in a single undo step. */
	resetField(path: string, value: unknown, link?: string): void {
		this.recordUndo();
		const nextLinks = { ...this.paramLinks };
		if (link) {
			nextLinks[path] = link;
		} else {
			delete nextLinks[path];
		}
		this.paramLinks = nextLinks;
		const nextParams = value !== undefined ? setParamByPath(this.params, path, deepClone(value)) : this.params;
		if (link && (this.variables.loaded || this.variables.byName.size > 0)) {
			const applied = applyVariableValuesToParams(
				nextParams,
				this.paramLinks,
				this.variables.byName,
				this.fields,
			);
			this.params = applied.params;
			this.liveLinkErrors = applied.errors;
		} else {
			this.params = nextParams;
			this.refreshLiveLinkErrors();
		}
		this.cancelScheduledRender();
		void this.triggerRender(false);
	}

	/**
	 * Links a numeric field to a global user variable. Returns an error message on failure,
	 * or null when linked.
	 */
	linkVariable(path: string, varName: string): string | null {
		const variable = this.variables.byName.get(varName);
		if (!variable) return `Unknown variable "${varName}"`;
		const field = findFieldByPath(this.fields, path);
		if (field) {
			const compatErr = isVariableCompatibleWithField(variable, field);
			if (compatErr) return compatErr;
		}
		this.recordUndo();
		this.paramLinks = { ...this.paramLinks, [path]: varName };
		if (Object.prototype.hasOwnProperty.call(this.liveLinkErrors, path)) {
			const nextErrors = { ...this.liveLinkErrors };
			delete nextErrors[path];
			this.liveLinkErrors = nextErrors;
		}
		const resolvedVal = field?.type === 'int' ? Math.trunc(variable.value) : variable.value;
		this.params = setParamByPath(this.params, path, resolvedVal);
		this.cancelScheduledRender();
		void this.triggerRender(false);
		return null;
	}

	/** Removes a variable link from `path`, keeping its current numeric value in place. */
	unlinkVariable(path: string): void {
		if (!Object.prototype.hasOwnProperty.call(this.paramLinks, path)) return;
		this.recordUndo();
		const nextLinks = { ...this.paramLinks };
		delete nextLinks[path];
		this.paramLinks = nextLinks;
		if (Object.prototype.hasOwnProperty.call(this.liveLinkErrors, path)) {
			const nextErrors = { ...this.liveLinkErrors };
			delete nextErrors[path];
			this.liveLinkErrors = nextErrors;
		}
	}

	/** Creates a new global variable and immediately links `path` to it. */
	async createAndLinkVariable(
		path: string,
		name: string,
		value: number,
		unit?: string,
		description?: string,
	): Promise<void> {
		await this.variables.create({
			name,
			value,
			...(unit ? { unit } : {}),
			...(description ? { description } : {}),
		});
		const err = this.linkVariable(path, name);
		if (err) throw new Error(err);
	}

	/** Saved usages of `varName` combined with any unsaved links on the open model. */
	liveVariableUsages(varName: string): Array<VariableUsage & { unsaved?: boolean }> {
		const saved: Array<VariableUsage & { unsaved?: boolean }> = [
			...(this.variables.byName.get(varName)?.used_by ?? []),
		];
		if (!this.activeModel || !this.activeModelLoaded) return saved;
		for (const [path, linked] of Object.entries(this.paramLinks)) {
			if (linked !== varName) continue;
			const alreadySaved = saved.some(
				(u) =>
					u.model_id === this.activeModel!.id
					&& u.preset_key === this.selectedPresetKey
					&& u.field_path === path,
			);
			if (!alreadySaved) {
				saved.push({
					model_id: this.activeModel.id,
					model_name: this.activeModel.name,
					preset_key: this.selectedPresetKey,
					preset_label: this.selectedPreset?.label ?? 'Base',
					field_path: path,
					scope: 'unsaved',
					unsaved: true,
				});
			}
		}
		return saved;
	}

	/** Opens the model and preset referenced by a variable usage row. */
	async openVariableUsage(usage: VariableUsage): Promise<void> {
		this.explorer.reveal(usage.model_id);
		await this.selectModel(usage.model_id, usage.preset_key);
	}

	private refreshLiveLinkErrors(): void {
		if (!this.variables.loaded || Object.keys(this.paramLinks).length === 0) {
			this.liveLinkErrors = {};
			return;
		}
		const { errors } = applyVariableValuesToParams(
			this.params,
			this.paramLinks,
			this.variables.byName,
			this.fields,
		);
		this.liveLinkErrors = errors;
	}

	private async handleVariablesChangedSSE(): Promise<void> {
		await this.variables.refresh();
		await this.handleVariablesUpdated();
	}

	private async handleVariablesUpdated(): Promise<void> {
		const modelId = this.activeModelId;
		if (!modelId || !this.activeModelLoaded || this.modelLoadError) return;
		const wasModified = this.paramsModified;
		const prevDefaults = deepClone(this.presetDefaults);
		const prevPresetLinks = { ...this.presetLinks };
		const prevComponents = this.components;
		const prevParams = deepClone(this.params);
		const prevLinks = { ...this.paramLinks };
		await this.refreshPresetsPreservingEdits(modelId);
		if (!this.isCurrentModel(modelId)) return;

		const editedDuringRefresh = !paramsEqual(this.params, prevParams) || !paramsEqual(this.paramLinks, prevLinks);
		if (!wasModified && !editedDuringRefresh && this.selectedPreset) {
			this.paramLinks = extractPresetLinks(this.selectedPreset, this.fields);
			const nextParams = presetValues(this.selectedPreset, this.defaults);
			const applied = applyVariableValuesToParams(
				nextParams,
				this.paramLinks,
				this.variables.byName,
				this.fields,
			);
			this.liveLinkErrors = applied.errors;
			if (!paramsEqual(this.params, applied.params)) {
				this.params = applied.params;
				void this.triggerRender(false);
			}
			return;
		}

		let prevEffectiveBaseline = prevDefaults;
		let nextEffectiveBaseline = this.presetDefaults;
		let effectivePrevPresetLinks = prevPresetLinks;
		for (const field of collectComponentFields(this.fields)) {
			const liveVal = getParamByPath(this.params, field.path);
			if (!isPlainObject(liveVal)) continue;
			const pickedKey = this.selectedComponentPresets[field.path] || field.component_preset || BASE_PRESET_KEY;
			const savedKey = this.presetComponentPresets[field.path] || field.component_preset || BASE_PRESET_KEY;
			const differsFromSaved = pickedKey !== savedKey;
			const wasOffInPreset = !isPlainObject(getParamByPath(prevEffectiveBaseline, field.path));
			if (!differsFromSaved && !wasOffInPreset) continue;
			prevEffectiveBaseline = setParamByPath(
				prevEffectiveBaseline,
				field.path,
				componentPresetValues(field, pickedKey, prevComponents),
			);
			nextEffectiveBaseline = setParamByPath(
				nextEffectiveBaseline,
				field.path,
				componentPresetValues(field, pickedKey, this.components),
			);
			if (differsFromSaved) {
				effectivePrevPresetLinks = removeLinksUnderPrefix(effectivePrevPresetLinks, field.path);
			}
		}

		const synced = syncUneditedLeaves(
			this.params,
			prevEffectiveBaseline,
			nextEffectiveBaseline,
			this.paramLinks,
			effectivePrevPresetLinks,
		);
		const applied = applyVariableValuesToParams(synced, this.paramLinks, this.variables.byName, this.fields);
		this.liveLinkErrors = applied.errors;
		if (!paramsEqual(this.params, applied.params)) {
			this.params = applied.params;
			void this.triggerRender(false);
		}
	}

	private async handleVariableRenamed(oldName: string, newName: string): Promise<void> {
		this.history.renameLink(oldName, newName);
		let liveChanged = false;
		const nextLinks: Record<string, string> = {};
		for (const [path, linked] of Object.entries(this.paramLinks)) {
			if (linked === oldName) {
				nextLinks[path] = newName;
				liveChanged = true;
			} else {
				nextLinks[path] = linked;
			}
		}
		if (liveChanged) this.paramLinks = nextLinks;

		for (const [groupPath, remembered] of this.nullableGroupMemory) {
			if (Object.values(remembered.links).includes(oldName)) {
				const updated = Object.fromEntries(
					Object.entries(remembered.links).map(([p, v]) => [p, v === oldName ? newName : v]),
				);
				this.nullableGroupMemory.set(groupPath, { ...remembered, links: updated });
			}
		}

		for (const [id, snap] of this.paramMemory) {
			if (Object.values(snap.links ?? {}).includes(oldName)) {
				const updated = Object.fromEntries(
					Object.entries(snap.links).map(([p, v]) => [p, v === oldName ? newName : v]),
				);
				this.paramMemory.set(id, { ...snap, links: updated });
			}
		}

		if (this.activeModelId && this.activeModelLoaded && !this.modelLoadError) {
			await this.refreshPresetsPreservingEdits(this.activeModelId);
		}
	}

	private async handleVariableDeleted(name: string): Promise<void> {
		this.history.removeLink(name);
		let liveChanged = false;
		const nextLinks: Record<string, string> = {};
		for (const [path, linked] of Object.entries(this.paramLinks)) {
			if (linked === name) {
				liveChanged = true;
				continue;
			}
			nextLinks[path] = linked;
		}
		if (liveChanged) {
			this.paramLinks = nextLinks;
			this.refreshLiveLinkErrors();
		}

		for (const [groupPath, remembered] of this.nullableGroupMemory) {
			if (Object.values(remembered.links).includes(name)) {
				const updated = Object.fromEntries(Object.entries(remembered.links).filter(([, v]) => v !== name));
				this.nullableGroupMemory.set(groupPath, { ...remembered, links: updated });
			}
		}

		for (const [id, snap] of this.paramMemory) {
			if (Object.values(snap.links ?? {}).includes(name)) {
				const updated = Object.fromEntries(Object.entries(snap.links).filter(([, v]) => v !== name));
				this.paramMemory.set(id, { ...snap, links: updated });
			}
		}

		if (this.activeModelId && this.activeModelLoaded && !this.modelLoadError) {
			await this.refreshPresetsPreservingEdits(this.activeModelId);
		}
	}

	/** Refreshes the open model's presets from server without clobbering live parameter edits or links. */
	private async refreshPresetsPreservingEdits(modelId: string): Promise<void> {
		try {
			const resp = await api.getPresets(modelId);
			if (!resp.ok || !this.isCurrentModel(modelId)) return;
			this.syncModelPresetSummaries(modelId, resp.presets);
			if (resp.preferred_key !== undefined) {
				this.applyPreferredKey(resp.preferred_key, modelId);
			}
			this.presets = resp.presets;
			if (resp.components) {
				this.components = resp.components;
			}
		} catch {
			// ignore transient errors
		}
	}

	commitPreviewIfStale(): void {
		const modelId = this.activeModelId;
		if (!modelId || this.rendering || this.debounceTimer) return;
		// What it previewed also stopped any reference geometry that was still to come.
		if (!this.returnToBuilt(this.currentKey, this.wantsPreview)) void this.triggerRender(false);
	}

	private cancelScheduledRender(): void {
		if (this.debounceTimer) clearTimeout(this.debounceTimer);
		this.debounceTimer = null;
	}

	private cancelPendingRender(): void {
		this.cancelScheduledRender();
		this.renderAbort?.abort();
		this.renderAbort = null;
		this.inFlightRenderWithPreview = null;
	}

	/** Cancels the build on its way without another in its place. */
	private abandonBuild(): void {
		this.cancelPendingRender();
		this.latestRenderSeq++;
		this.endBuild();
	}

	/** Returns what the build is called. */
	private beginBuild(key: string): string {
		const id = newBuildId();
		this.building = { id, key };
		this.printed = '';
		this.buildStartedAt = Date.now();
		this.buildingReference = false;
		return id;
	}

	private endBuild(): void {
		this.building = null;
		this.printed = '';
		this.buildStartedAt = null;
		this.buildingReference = false;
	}

	/** Keeps liveOutput up to date for the build under way, until the returned function is called. */
	followOutput(): (() => void) | undefined {
		const { building, buildStartedAt } = this;
		if (!building || buildStartedAt === null) return undefined;
		return followBuildOutput(building.id, buildStartedAt, (output) => {
			// It only ever grows, so an answer with less is from before what is known.
			if (this.building === building && output.length > this.printed.length) this.printed = output;
		});
	}

	/** Takes reference geometry of values before those of the parts off the screen, for when nothing replaces it. */
	private dropOutdatedReference(): void {
		const { shown } = this.meshes;
		if (!this.referenceOutdated || !shown || !this.activeModelId) return;
		const outdated = new Set(this.referencePartIds);
		const parts = shown.parts?.filter((part) => !outdated.has(part.id));
		this.showShapes(this.activeModelId, { ...shown, parts }, [], 'keep');
		this.referenceOutdated = false;
	}

	async cancelActiveBuild(): Promise<void> {
		const { building, currentKey, liveOutput } = this;
		if (!building) return;
		this.dropOutdatedReference();
		this.abandonBuild();
		this.clearStatusMessageTimer();
		this.status = { kind: 'cancelled', buildKey: currentKey, output: liveOutput };
		const cancelled = this.status;
		// The build is stopped also when this fails, as it does when no worker starts in place of the old one.
		const { output = '' } = await api.cancelRender(building.id).catch(failureOf);
		// Only that status gets the rest of the output, and not one of a newer build or another model.
		if (building.key === currentKey && output.length > liveOutput.length) cancelled.output = output;
	}

	/** Builds the model anew, from its files and with nothing that was kept from before. */
	rebuild(): Promise<void> {
		return this.triggerRender(false, true, true);
	}

	/** `force` asks the worker again for values that are on screen, and `fromScratch` has it build those anew too. */
	async triggerRender(resetCamera: boolean, force = false, fromScratch = false): Promise<void> {
		const modelId = this.activeModelId;
		if (!modelId) return;

		if (!this.activeModelRenderable) {
			this.abandonBuild();
			this.buildFailed = false;
			this.lastRendered = null;
			this.clearGeometry();
			this.status = { kind: 'idle' };
			return;
		}

		const params = deepClone(this.params);
		const key = this.makeRenderKey(modelId, params);
		const layout = this.activeLayout;
		const withPreview = this.wantsPreview;
		if (force) this.layoutExportInfo = new Map();
		if (!force && !resetCamera && this.returnToBuilt(key, withPreview)) {
			this.abandonBuild();
			return;
		}

		// Always abort any superseded in-flight request and immediately send the latest
		// params so the worker bumps _render_seq and skips tessellating stale builds.
		this.cancelPendingRender();

		const seq = ++this.latestRenderSeq;
		const abort = new AbortController();
		this.renderAbort = abort;
		this.inFlightRenderWithPreview = withPreview;
		const buildId = this.beginBuild(key);
		// Newer params (e.g., slider drag) or another layout make a result stale even before their own build starts.
		const isStale = () => seq !== this.latestRenderSeq || this.currentKey !== key;

		const { signal } = abort;
		const request = { modelId, params, layout, key, withPreview, fromScratch, buildId, signal, isStale };
		const build = async () => {
			try {
				await this.buildAndShow(request, resetCamera);
			} catch (err) {
				if (!signal.aborted && !isStale()) this.showBuildFailure(failureOf(err), key);
			} finally {
				if (seq === this.latestRenderSeq) {
					this.renderAbort = null;
					this.inFlightRenderWithPreview = null;
					this.endBuild();
				}
			}
		};
		this.currentBuild = build();
		await this.currentBuild;
	}

	/** Shows the parts, and then the reference geometry when that is slow enough to come after them. */
	private async buildAndShow(request: BuildRequest, resetCamera: boolean): Promise<void> {
		// A second request for the reference geometry would take what the first one kept.
		const parts = await this.requestBuild(request, request.withPreview && !request.fromScratch);
		if (!parts) return;
		if (!parts.build.ok || !parts.build.reference_pending) {
			this.showAnswer(request, parts, resetCamera);
			return;
		}
		const timings = this.showAnswer({ ...request, withPreview: false }, parts, resetCamera);
		this.printed = parts.build.output ?? '';
		this.buildingReference = true;

		const whole = await this.requestBuild(request, false);
		if (!whole) {
			// Another window had the worker drop this build for one of its own.
			if (!request.isStale()) this.dropOutdatedReference();
			return;
		}
		this.showAnswer(request, whole, false, timings);
	}

	/** What the camera does for a build. The first one of a model that is complete frames it all. */
	private cameraFor(build: RenderResponse, resetCamera: boolean): CameraChange {
		const settles = this.needsSettling && !build.reference_pending;
		if (settles) this.needsSettling = false;
		if (resetCamera) return 'reset';
		return settles ? 'settle' : 'keep';
	}

	/** Asks for a build, without the meshes on screen. Null when something newer has taken its place. */
	private async requestBuild(request: BuildRequest, deferReference: boolean): Promise<BuildAnswer | null> {
		const { modelId, params, layout, withPreview: preview, fromScratch, buildId, signal, isStale } = request;
		const start = performance.now();
		const options = { preview, layout, deferReference, fromScratch, buildId, knownMeshes: this.meshes.keys };
		const build = await api.renderModel(modelId, params, options, signal);
		if (build.superseded || isStale()) return null;
		const receivedAt = performance.now();
		const shapes = build.shapes && this.meshes.complete(build.shapes);
		const decodeMs = performance.now() - receivedAt;
		return { build: { ...build, shapes }, roundTripMs: receivedAt - start, decodeMs };
	}

	/** Shows an answer, or that it failed. `earlier` is what the answer before it in the same build took. */
	private showAnswer(
		{ modelId, key, withPreview }: BuildRequest,
		{ build, roundTripMs, decodeMs }: BuildAnswer,
		resetCamera: boolean,
		earlier?: BuildTimings,
	): BuildTimings | undefined {
		if (!build.ok) {
			this.showBuildFailure(failureIn(build, 'Model build failed'), key);
			return undefined;
		}
		const drawn = this.showBuild(modelId, build, this.cameraFor(build, resetCamera), key);
		const timings = timingsOf(build, roundTripMs, drawn, decodeMs);
		const total = earlier ? addTimings(earlier, timings) : timings;
		this.status = {
			kind: 'ok',
			buildKey: key,
			bbox: build.bbox ?? null,
			timings: total,
			cached: build.cached && !earlier,
			output: build.output,
			previewWarning: build.preview_warning,
			previewTraceback: build.preview_traceback,
		};
		this.lastRendered = { key, withPreview, status: this.status };
		return total;
	}

	/** Reference geometry is where the parts go, which is where they are only when assembled. */
	private get wantsPreview(): boolean {
		return this.showReference && !this.activeLayout;
	}

	/**
	 * Whether these values are on screen already, with the reference geometry if that is wanted. If so, the status is
	 * of them again, and no longer of a build that was cancelled since.
	 */
	private returnToBuilt(key: string, withPreview: boolean): boolean {
		const built = this.lastRendered;
		if (key !== built?.key || (this.activeModelHasPreview && withPreview !== built.withPreview)) return false;
		if (this.status.kind === 'cancelled' || this.statusBeforeMessage?.kind === 'cancelled') {
			this.clearStatusMessageTimer();
			this.status = built.status;
		}
		return true;
	}

	private showBuild(
		modelId: string,
		build: RenderResponse,
		camera: CameraChange,
		buildKey: string,
	): DrawResult | null {
		if (build.export_filename) {
			this.defaultExportFilename = build.export_filename;
			if (!this.exportFilenameEdited) this.exportFilename = build.export_filename;
		}
		this.renderParts = this.keepLayoutExportInfo(buildKey, build).parts;
		this.buildFailed = false;

		const referenceIds = build.reference_part_ids ?? [];
		if (build.has_preview || referenceIds.length > 0) this.observedHasPreview = true;
		if (!build.shapes) {
			this.referenceParts = [];
			return null;
		}
		this.referenceOutdated = false;
		if (!build.reference_pending || camera === 'reset') {
			return this.showShapes(modelId, build.shapes, referenceIds, camera);
		}
		const { shapes, referenceIds: shownIds } = withShownReferences(
			build.shapes,
			this.meshes.shown,
			this.referencePartIds,
		);
		this.referenceOutdated = shownIds.length > 0;
		return this.showShapes(modelId, shapes, shownIds, camera);
	}

	/** Puts parts and reference geometry in the 3D view, now or once there is one. */
	private showShapes(
		modelId: string,
		shapes: RenderedShapes,
		referenceIds: string[],
		camera: CameraChange,
	): DrawResult | null {
		this.referenceParts = extractReferenceParts(shapes, referenceIds);
		this.meshes.show(shapes);
		// A build that was never drawn leaves its camera to the one in its place.
		this.pendingRender = { modelId, shapes, camera: this.pendingRender?.camera ?? camera };
		return this.renderPending();
	}

	private showBuildFailure(failure: Failure, buildKey: string): void {
		this.lastRendered = null;
		this.buildFailed = true;
		this.clearGeometry();
		this.status = { kind: 'error', ...failure, buildKey };
	}

	/** Records a model's preferred preset, in the Explorer's copy of it and, if it is open, its workspace. */
	private applyPreferredKey(key: string, modelId = this.activeModelId): void {
		if (modelId === this.activeModelId) this.preferredKey = key;
		this.models = this.models.map((m) =>
			m.id === modelId && (m.preferred_preset ?? '') !== key ? { ...m, preferred_preset: key } : m,
		);
	}

	/** The key of the preset a model opens with, or BASE_PRESET_KEY for its base preset. */
	preferredPresetOf(model: ModelInfo): string {
		return model.preferred_preset || BASE_PRESET_KEY;
	}

	private syncModelPresetSummaries(modelId: string, presets: Preset[]): void {
		const isSpec = this.models.find((m) => m.id === modelId)?.role === 'spec';
		const basePreset = presets.find((p) => p.key === BASE_PRESET_KEY);
		const named = presets.filter((p) => p.key !== BASE_PRESET_KEY);
		const hasBaseMeta = Boolean(basePreset && hasCustomBaseMeta(basePreset));
		const listsBase = !isSpec && basePreset && (named.length > 0 || hasBaseMeta || basePreset.user_layer);
		const listed = listsBase ? [basePreset, ...named] : named;
		this.patchModel(modelId, { presets: listed.map(presetSummary) });
	}

	/** Changes a model in the Explorer's list and, if it is the active one, there too. */
	private patchModel(modelId: string, patch: Partial<ModelInfo>): void {
		this.models = this.models.map((m) => (m.id === modelId ? { ...m, ...patch } : m));
		if (this.activeModel?.id === modelId) this.activeModel = { ...this.activeModel, ...patch };
	}

	/** The current values, component preset picks, and variable links as a preset save sends them. */
	private presetValuesPayload(): PresetValuesPayload {
		const links = Object.keys(this.paramLinks).length > 0 ? { ...this.paramLinks } : undefined;
		return {
			params: this.params,
			component_presets: this.selectedComponentPresets,
			...(links ? { links } : {}),
		};
	}

	/** Takes in a save's answer: every preset as it now stands, with the saved one selected. */
	private applySavedPresets(modelId: string, resp: SavePresetResponse, select = true): void {
		if (resp.presets) {
			this.syncModelPresetSummaries(modelId, resp.presets);
		}
		if (resp.preset_save_scope) {
			this.config = { ...this.config, preset_save_scope: resp.preset_save_scope };
		}
		this.paramMemory.delete(modelId);
		void this.variables.refresh();
		if (!this.isCurrentModel(modelId)) return;
		if (resp.components) {
			this.components = resp.components;
		}
		if (resp.presets) {
			this.presets = resp.presets;
		}
		if (select && resp.selected_key) {
			this.selectedPresetKey = resp.selected_key;
			this.selectedComponentPresets = extractComponentPresetSelections(
				this.selectedPreset,
				this.fields,
				this.components,
			);
			this.paramLinks = extractPresetLinks(this.selectedPreset, this.fields);
			this.refreshLiveLinkErrors();
		}
	}

	/** Saves the current values as a new preset and selects it; returns its key. */
	async createPreset(label: string, description: string, scope: PresetScope, tags: string[]): Promise<string> {
		const modelId = this.activeModelId;
		if (!modelId || !this.activeModelLoaded) return '';
		const resp = await api.createPreset(modelId, {
			label,
			description,
			scope,
			tags,
			...this.presetValuesPayload(),
		});
		throwIfRefused(resp, 'Failed to create preset');
		this.applySavedPresets(modelId, resp);
		return resp.selected_key ?? '';
	}

	/**
	 * Why an update to this preset cannot go to the library, or '' when it can. The base preset's
	 * values are the model's code, which Update Source File changes, not a preset save.
	 */
	libraryUpdateBlocked(preset: Preset | null = this.selectedPreset): string {
		if (!preset || preset.source === 'user') return 'This is a user preset.';
		if (preset.key === BASE_PRESET_KEY) return "Base values come from the model's code, not the library's presets.";
		if (this.activeLibraryReadOnly) return READ_ONLY_LIBRARY_HINT;
		return '';
	}

	/** Where the selected preset's update can go: any preset takes the user's customizations. */
	presetUpdateScopes(preset: Preset | null = this.selectedPreset): PresetScope[] {
		if (!preset) return [];
		return this.libraryUpdateBlocked(preset) ? ['user'] : ['library', 'user'];
	}

	/** Saves the current values into an existing preset of the open model. */
	async updatePreset(key: string, scope: PresetScope): Promise<void> {
		const modelId = this.activeModelId;
		if (!modelId || !this.activeModelLoaded) return;
		const resp = await api.updatePreset(modelId, key, { scope, ...this.presetValuesPayload() });
		throwIfRefused(resp, 'Failed to update preset');
		this.applySavedPresets(modelId, resp);
	}

	/**
	 * Save (Ctrl+S): updates the selected preset. One that is already the user's own, or carries
	 * their changes in a library they cannot edit, is updated at once; otherwise the Update
	 * dialog asks where the update goes.
	 */
	async saveSelectedPreset(): Promise<void> {
		if (!this.activeModelReady || this.savingPreset) return;
		const modelId = this.activeModelId!;
		const preset = this.selectedPreset;
		if (!preset || !this.paramsModified) return;
		const scopes = this.presetUpdateScopes(preset);
		if (scopes.length > 1 || !(preset.source === 'user' || preset.user_layer)) {
			this.updatePresetModalOpen = true;
			return;
		}
		this.savingPreset = true;
		try {
			await this.updatePreset(preset.key, 'user');
			if (this.isCurrentModel(modelId)) {
				this.status = { kind: 'message', message: `Updated user preset "${preset.label}"` };
			}
		} catch (err) {
			if (this.isCurrentModel(modelId)) {
				this.status = { kind: 'error', action: 'Update failed', error: errorMessage(err) };
			}
		} finally {
			this.savingPreset = false;
		}
	}

	/** Where a preset's verification is kept: with the user's changes to it, when it has some. */
	presetVerificationScope(preset: Pick<Preset, 'source' | 'user_layer'>): string {
		return preset.user_layer ? 'user' : preset.source;
	}

	/**
	 * Whether a preset can move into the library: one of the user's own, of a model in a library
	 * they can edit. The base preset and the user's changes to a library preset never are.
	 */
	canMoveToLibrary(model: Pick<ModelInfo, 'library_id'>, preset: Pick<PresetSummary, 'source'>): boolean {
		return preset.source === 'user' && !this.readOnlyLibraryIds.has(model.library_id);
	}

	/** Moves a preset of the user's own into the open model's library presets, keeping its key. */
	async movePresetToLibrary(key: string): Promise<void> {
		const modelId = this.activeModelId;
		if (!modelId) return;
		const resp = await api.movePresetToLibrary(modelId, key);
		throwIfRefused(resp, 'Failed to move preset');
		this.applySavedPresets(modelId, resp, false);
	}

	/** Drops the user's changes to a library or base preset of the open model. */
	async revertPreset(key: string): Promise<void> {
		const modelId = this.activeModelId;
		if (!modelId) return;
		const resp = await api.revertPreset(modelId, key);
		throwIfRefused(resp, 'Failed to revert preset');
		this.applySavedPresets(modelId, resp, false);
		if (this.isCurrentModel(modelId) && this.selectedPresetKey === key) {
			this.applyPreset(this.selectedPreset);
			void this.triggerRender(false);
		}
	}

	async updatePresetVerification(
		key: string,
		scope: string,
		status: VerificationStatus,
		note: string,
	): Promise<void> {
		const modelId = this.activeModelId;
		if (!modelId) return;

		const resp = await api.setPresetVerification(modelId, key, {
			scope,
			status,
			note: note.trim(),
		});
		throwIfRefused(resp, 'Failed to update preset verification');
		if (resp.presets) {
			this.syncModelPresetSummaries(modelId, resp.presets);
			if (this.isCurrentModel(modelId)) {
				this.presets = resp.presets;
			}
		}
	}

	async deletePreset(key: string, scope: string): Promise<void> {
		const modelId = this.activeModelId;
		if (!modelId) return;

		const resp = await api.deletePreset(modelId, key, scope);
		throwIfRefused(resp, 'Failed to delete preset');
		void this.variables.refresh();
		if (resp.presets) {
			this.syncModelPresetSummaries(modelId, resp.presets);
		}
		this.applyPreferredKey(resp.preferred_key ?? '', modelId);
		if (!this.isCurrentModel(modelId)) {
			if (this.paramMemory.get(modelId)?.selectedPresetKey === key) {
				this.paramMemory.delete(modelId);
			}
			return;
		}
		if (resp.presets) {
			this.presets = resp.presets;
		}
		if (this.selectedPresetKey === key) {
			this.applyPreset(this.presetByKey(key) ?? this.presetAfterLoss());
			this.paramMemory.delete(modelId);
			void this.triggerRender(false);
		}
	}

	async renamePreset(
		oldKey: string,
		scope: string,
		label: string,
		description: string,
		tags?: string[],
	): Promise<string> {
		const modelId = this.activeModelId;
		if (!modelId) return oldKey;

		const resp = await api.renamePreset(modelId, oldKey, {
			scope,
			label,
			description,
			...(tags !== undefined ? { tags } : {}),
		});
		throwIfRefused(resp, 'Failed to rename preset');
		const newKey = resp.key || oldKey;
		if (resp.presets) {
			this.syncModelPresetSummaries(modelId, resp.presets);
		}
		if (resp.preferred_key !== undefined) {
			this.applyPreferredKey(resp.preferred_key, modelId);
		}
		if (!this.isCurrentModel(modelId)) {
			const mem = this.paramMemory.get(modelId);
			if (mem?.selectedPresetKey === oldKey) {
				this.paramMemory.set(modelId, { ...mem, selectedPresetKey: newKey });
			}
			return newKey;
		}
		if (resp.presets) {
			this.presets = resp.presets;
		}
		if (this.selectedPresetKey === oldKey) {
			this.selectedPresetKey = newKey;
		}
		return newKey;
	}

	/** Pins the preset a model opens with ('' for its base preset); the open model by default. */
	async setPreferredPreset(key: string, modelId = this.activeModelId): Promise<void> {
		if (!modelId) return;

		const resp = await api.setPreferredPreset(modelId, key);
		throwIfRefused(resp, 'Failed to set preferred preset');
		this.applyPreferredKey(resp.preferred_key ?? '', modelId);
	}

	/**
	 * The model tags the user can edit, and those they cannot: a read-only
	 * library's own tags are locked, and the user's go in their own file.
	 */
	editableModelTags(model: ModelInfo): { tags: string[]; locked: string[] } {
		const library = model.library_tags ?? [];
		const user = model.user_tags ?? [];
		return this.readOnlyLibraryIds.has(model.library_id)
			? { tags: normalizeTags(user), locked: library }
			: { tags: normalizeTags([...library, ...user]), locked: [] };
	}

	/**
	 * Saves the tags `editableModelTags` offered. In a writable library they all
	 * go in its presets file, taking over any the user kept as their own.
	 */
	async saveModelTags(modelId: string, tags: string[]): Promise<void> {
		const model = this.models.find((m) => m.id === modelId) ?? this.activeModel;
		if (!model || model.id !== modelId) return;
		if (this.readOnlyLibraryIds.has(model.library_id)) {
			await this.setModelTags(modelId, tags, 'user');
			return;
		}
		await this.setModelTags(modelId, tags, 'library');
		if ((model.user_tags?.length ?? 0) > 0) {
			await this.setModelTags(modelId, [], 'user');
		}
	}

	/** Replaces the open model's preset's tags, keeping its name and description. */
	async setPresetTags(preset: Preset, tags: string[]): Promise<void> {
		// An unnamed base preset stays unnamed rather than saving its default name.
		const label = preset.key === BASE_PRESET_KEY && !isCustomBaseLabel(preset.label) ? '' : preset.label;
		await this.renamePreset(preset.key, preset.source, label, preset.description, tags);
	}

	async setModelTags(modelId: string, tags: string[], scope?: 'library' | 'user'): Promise<void> {
		const resp = await api.setModelTags(modelId, tags, scope);
		throwIfRefused(resp, 'Failed to update model tags');
		this.patchModel(modelId, {
			tags: resp.tags ?? [],
			library_tags: resp.library_tags ?? [],
			user_tags: resp.user_tags ?? [],
		});
	}

	openUpdateSourceModal(): void {
		this.closeModelModals();
		this.updateSourceModalOpen = true;
	}

	async previewUpdateDefaults(): Promise<UpdateDefaultsResponse> {
		const modelId = this.activeModelId;
		if (!modelId) {
			throw new Error('No active model');
		}
		return api.updateModelDefaults(modelId, { ...this.presetValuesPayload(), dry_run: true });
	}

	async applyUpdateDefaults(expectedSha256: string): Promise<UpdateDefaultsResponse> {
		const modelId = this.activeModelId;
		if (!modelId) {
			throw new Error('No active model');
		}
		const resp = await api.updateModelDefaults(modelId, {
			...this.presetValuesPayload(),
			dry_run: false,
			expected_sha256: expectedSha256,
		});
		throwIfRefused(resp, 'Failed to update model defaults');
		// Refresh schema/defaults immediately so UI matches updated Python file
		const detail = await api.getModel(modelId);
		if (!this.isCurrentModel(modelId) || !detail.ok || !detail.model) return resp;
		this.clearHistoryIfFieldsChange(detail);
		this.takeModel(detail.model, detail);

		if ((resp.updated ?? 0) > 0) {
			this.applyPreset(null);
			this.lastRendered = null;
			this.paramMemory.delete(modelId);
			void this.triggerRender(false, true);
		}
		return resp;
	}

	/** Whether `modelId` is still open and no newer build has started since `renderSeq`. */
	/** An export, which is always built from scratch, had other geometry than the 3D view for the same values. */
	private redrawOutdatedView(modelId: string): void {
		if (!this.isCurrentModel(modelId)) return;
		this.outdatedViewOf = modelId;
		void this.triggerRender(false, true);
	}

	dismissOutdatedView(): void {
		this.outdatedViewOf = null;
	}

	private exportStillCurrent(modelId: string, renderSeq: number): boolean {
		return this.isCurrentModel(modelId) && this.latestRenderSeq === renderSeq;
	}

	async exportActiveModel(format: ExportFormat, options: ExportOptions = {}): Promise<ExportResult> {
		const modelId = this.activeModelId;
		if (!modelId) {
			return { ok: false, error: 'No active model selected' };
		}
		const renderSeq = this.latestRenderSeq;
		let outdated = false;
		this.exporting = true;
		try {
			const resp = await api.exportModel(modelId, this.params, format, this.hasDesktop, {
				...options,
				quality: options.quality ?? this.defaultExportQuality,
				filename: options.filename ?? (this.exportFilename.trim() || undefined),
			});
			if (!resp.ok) return this.showExportFailure(failureIn(resp, 'Export failed'), modelId, renderSeq);
			if (resp.cancelled) return resp;
			if (!this.isCurrentModel(modelId)) return resp;
			outdated = resp.view_outdated ?? false;
			if (resp.output_dir) {
				this.setLastExport(resp.output_dir, true);
				if (this.exportStillCurrent(modelId, renderSeq)) {
					const count = resp.files?.length ?? 0;
					const folder = pathBasename(resp.output_dir) || resp.output_dir;
					this.flashStatusMessage(`Exported ${count} ${count === 1 ? 'file' : 'files'} to ${folder}`);
				}
				return resp;
			}
			this.setLastExport((this.hasDesktop && resp.path) || '');
			if (this.exportStillCurrent(modelId, renderSeq)) {
				const name = pathBasename(resp.path ?? '') || `${modelId}.${format}`;
				const kb = Math.ceil((resp.size ?? 0) / 1024);
				this.flashStatusMessage(`Exported ${name} (${kb} KB)`);
			}
			return resp;
		} catch (err) {
			return this.showExportFailure(failureOf(err), modelId, renderSeq);
		} finally {
			this.exporting = false;
			if (outdated) this.redrawOutdatedView(modelId);
		}
	}

	/**
	 * Writes one temporary file to the slicer cache and opens it in the slicer. On its own it takes the format and
	 * quality the model was last exported with, and the layout and name an export would start from.
	 */
	async exportToSlicer(overrides: DirectSlicerExportOptions = {}): Promise<DirectSlicerExportResult> {
		const modelId = this.activeModelId;
		if (!this.hasDesktop || !modelId) {
			return { ok: false, error: 'Direct slicer export is only available in the desktop app.' };
		}
		const renderSeq = this.latestRenderSeq;
		const prefs = loadModelExportPrefs(modelId, this.defaultExportQuality);
		const {
			format = prefs.format,
			quality = prefs.quality,
			linear_deflection: linearDeflection = prefs.linearDeflection,
			angular_deflection: angularDeflection = prefs.angularDeflection,
			...options
		} = overrides;
		const layout = options.layout ?? this.defaultExportLayout;
		// Left out, the name is the one the model gives this layout. The one in hand is for what is on screen.
		const typedName = this.exportFilenameEdited && layout === this.activeLayout ? this.exportFilename.trim() : '';
		let outdated = false;
		this.exporting = true;
		try {
			const resp = await api.exportModel(modelId, this.params, format, true, {
				...options,
				...qualityOptions({ format, quality, linearDeflection, angularDeflection }),
				layout: layout || undefined,
				filename: options.filename ?? (typedName || undefined),
				direct: true,
			});
			if (!resp.ok || !resp.path) {
				return this.showExportFailure(failureIn(resp, 'Export failed'), modelId, renderSeq);
			}
			const { path, size } = resp;
			if (this.isCurrentModel(modelId)) this.setLastExport(path);
			outdated = resp.view_outdated ?? false;
			const slicerError = await this.openInSlicer(path, "Exported, but couldn't open slicer", modelId, renderSeq);
			return slicerError
				? { ok: true, path, size, openedInSlicer: false, slicerError }
				: { ok: true, path, size, openedInSlicer: true };
		} catch (err) {
			return this.showExportFailure(failureOf(err), modelId, renderSeq);
		} finally {
			this.exporting = false;
			if (outdated) this.redrawOutdatedView(modelId);
		}
	}

	/**
	 * Opens an exported file in the slicer. The status bar says so, or why not, as `failedAction`. Returns what went
	 * wrong, '' when nothing did.
	 */
	private async openInSlicer(
		path: string,
		failedAction: string,
		modelId: string,
		renderSeq: number,
	): Promise<string> {
		try {
			throwIfRefused(await api.openInSlicer(path), 'Failed to open in slicer');
			if (this.exportStillCurrent(modelId, renderSeq)) {
				this.flashStatusMessage(`Opened ${pathBasename(path)} in slicer`);
			}
			return '';
		} catch (err) {
			let error = errorMessage(err);
			if (!this.config.slicer_command?.trim()) {
				error += "\nSet Slicer Command in Settings → General to your slicer's program.";
			}
			if (this.exportStillCurrent(modelId, renderSeq)) {
				this.status = { kind: 'error', action: failedAction, error };
			}
			return error;
		}
	}

	private showExportFailure(failure: Failure, modelId: string, renderSeq: number): ExportResult {
		if (this.isCurrentModel(modelId)) this.setLastExport('');
		if (this.exportStillCurrent(modelId, renderSeq)) {
			this.status = { kind: 'error', action: 'Export failed', ...failure };
		}
		return { ok: false, ...failure };
	}

	/** Creates files in a library, or a whole library, and lists the models there are then. */
	private async scaffold(request: ScaffoldRequest, fallback: string): Promise<ScaffoldResponse> {
		const resp = await api.scaffoldModel(request);
		throwIfRefused(resp, fallback);
		if (resp.config) await this.applySavedConfig(resp.config);
		else await this.refreshModels();
		return resp;
	}

	async scaffoldDemo(targetDir?: string, { selectModel = true } = {}): Promise<ScaffoldResponse> {
		const resp = await this.scaffold({ mode: 'demo', target_dir: targetDir }, 'Failed to scaffold demo library');
		if (selectModel) {
			if (resp.model_id) {
				await this.selectModel(resp.model_id);
			} else if (!this.activeModelId && this.models.length > 0) {
				await this.selectModel(this.models[0].id);
			}
		}
		return resp;
	}

	async scaffoldNewModel(payload: Omit<ScaffoldRequest, 'mode'>): Promise<void> {
		const resp = await this.scaffold({ mode: 'new', ...payload }, 'Failed to create new model');
		if (resp.model_id) await this.selectModel(resp.model_id);
	}

	async createFolder(libraryId: string, parent: string, name: string): Promise<void> {
		const resp = await api.createFolder(libraryId, parent, name);
		throwIfRefused(resp, 'Failed to create the folder');
		await this.refreshModels();
		this.explorer.revealFolder(libraryId, resp.path);
	}

	/** Deletes an empty folder at once. For any other, asks first, showing what is in it. */
	async askToDeleteFolder(libraryId: string, path: string): Promise<void> {
		try {
			const contents = await api.getFolderContents(libraryId, path);
			throwIfRefused(contents, 'Failed to read the folder');
			if (contents.empty) await this.deleteFolder(libraryId, path, contents.fingerprint);
			else this.folderDeletion = { libraryId, path, contents };
		} catch (err) {
			this.status = { kind: 'error', action: "Couldn't delete the folder", error: errorMessage(err) };
			// It may have gone, or filled up, since it was listed.
			await this.refreshModels();
		}
	}

	/** Reads the folder the delete dialog asks about again, after it changed. */
	async rereadFolderDeletion(): Promise<void> {
		const asked = this.folderDeletion;
		if (!asked) return;
		const contents = await api.getFolderContents(asked.libraryId, asked.path);
		throwIfRefused(contents, 'Failed to read the folder');
		if (this.folderDeletion === asked) this.folderDeletion = { ...asked, contents };
	}

	async deleteFolder(libraryId: string, path: string, fingerprint: string): Promise<void> {
		const inside = this.models.filter((m) => m.library_id === libraryId && m.rel_path.startsWith(`${path}/`));
		await this.deleteFiles(
			inside.map((m) => m.id),
			() => api.deleteFolder(libraryId, path, fingerprint),
			'Failed to delete the folder',
		);
	}

	/** Asks before deleting a model or helper, showing which files go. */
	async askToDeleteItem(libraryId: string, kind: api.DeletableKind, target: string): Promise<void> {
		try {
			const contents = await api.getItemContents(libraryId, kind, target);
			throwIfRefused(contents, `Failed to read the ${kind}`);
			this.itemDeletion = { libraryId, kind, target, contents };
		} catch (err) {
			this.status = { kind: 'error', action: `Couldn't delete the ${kind}`, error: errorMessage(err) };
			// It may have gone since it was listed.
			await this.refreshModels();
		}
	}

	/** Reads the model or helper the delete dialog asks about again, after its files changed. */
	async rereadItemDeletion(): Promise<void> {
		const asked = this.itemDeletion;
		if (!asked) return;
		const contents = await api.getItemContents(asked.libraryId, asked.kind, asked.target);
		throwIfRefused(contents, `Failed to read the ${asked.kind}`);
		if (this.itemDeletion === asked) this.itemDeletion = { ...asked, contents };
	}

	async deleteItem(libraryId: string, kind: api.DeletableKind, target: string, fingerprint: string): Promise<void> {
		await this.deleteFiles(
			kind === 'model' ? [target] : [],
			() => api.deleteItem(libraryId, kind, target, fingerprint),
			`Failed to delete the ${kind}`,
		);
	}

	/** Has files deleted, among them those of `modelIds`, and forgets these models. */
	private async deleteFiles(modelIds: string[], request: () => Promise<Result>, fallback: string): Promise<void> {
		const open = modelIds.find((id) => id === this.activeModelId);
		// Closed first, so that nothing reloads or saves a model whose file is going.
		if (open) {
			this.rememberUnsavedValues();
			this.clearActiveModel();
		}
		try {
			throwIfRefused(await request(), fallback);
		} catch (err) {
			if (open && !this.activeModelId) void this.selectModel(open);
			throw err;
		}
		for (const id of modelIds) this.paramMemory.delete(id);
		await this.refreshModels();
	}

	/** Copies a model (with its folder or sidecar presets) or helper, then reveals and selects the copy. */
	async copyItem(libraryId: string, payload: CopyItemRequest): Promise<CopyItemResponse> {
		const result = await api.copyItem(libraryId, payload);
		throwIfRefused(result, `Failed to copy the ${payload.kind}`);
		await this.refreshModels();
		if (result.new_model_id) {
			this.explorer.reveal(result.new_model_id);
			await this.selectModel(result.new_model_id);
		} else {
			this.explorer.revealHelper(libraryId, result.new_path);
		}
		return result;
	}

	/** Changes the name a model is shown by. Its file keeps its own, which only `applyRefactor` changes. */
	async renameModel(modelId: string, name: string): Promise<void> {
		throwIfRefused(await api.renameModel(modelId, { name }), 'Failed to rename model');
		await this.refreshModels();
		if (this.isCurrentModel(modelId)) void this.reloadActiveModel(modelId);
	}

	/** Opens the dialog that moves an item, with `destination` picked when it was dropped there. */
	openMoveModal(item: MovableItem, destination?: MoveDestination): void {
		this.moveTarget = {
			...item,
			initialTargetLibraryId: destination?.libraryId,
			initialTargetFolder: destination?.relPath,
		};
	}

	/**
	 * Handles dropping an Explorer item onto `destination`. Moves immediately when no imports are
	 * affected and there are no warnings or blockers; otherwise opens the Move dialog so the user
	 * can review the import changes, warnings, or conflicts first.
	 */
	async dropExplorerItem(item: MovableItem, destination: MoveDestination, rowKey?: string): Promise<void> {
		if (this.refactoring) return;
		const change: RefactorRequest = {
			...refactorSubject(item),
			target_library_id: destination.libraryId,
			target_folder: destination.relPath,
		};
		this.refactorLabel = 'Moving…';
		this.movingKey = rowKey ?? refactorRowKey(item.libraryId, change);
		let openModal = false;
		try {
			const preview = await api.previewRefactor(item.libraryId, change);
			const needsConfirmation =
				!preview.ok
				|| !preview.can_apply
				|| !preview.imports_checked
				|| preview.rewrites.length > 0
				|| preview.read_only_importers.length > 0
				|| preview.unrewritable.length > 0;
			if (needsConfirmation) {
				openModal = true;
				return;
			}
			if (!preview.changed) return;
			await this.applyRefactor(item.libraryId, { ...change, fingerprint: preview.fingerprint });
		} catch {
			openModal = true;
		} finally {
			this.movingKey = null;
			this.refactorLabel = null;
			if (openModal) this.openMoveModal(item, destination);
		}
	}

	/** Renames or moves a model, helper or folder as previewed. An open model that moves stays open as it is. */
	async applyRefactor(libraryId: string, payload: ApplyRefactorRequest): Promise<void> {
		const ownsLabel = this.refactorLabel === null;
		const ownsKey = this.movingKey === null;
		if (ownsLabel) {
			const isRename =
				Boolean(payload.new_name)
				&& payload.target_folder === undefined
				&& payload.target_library_id === undefined;
			this.refactorLabel = isRename ? 'Renaming…' : 'Moving…';
		}
		if (ownsKey) this.movingKey = refactorRowKey(libraryId, payload);
		let needsActiveReload = false;
		try {
			const result = await api.applyRefactor(libraryId, payload);
			throwIfRefused(result, 'Failed to rename or move it');
			const openId = this.activeModelId;
			this.followModels(new Map(result.moved_models.map((m) => [m.old_id, m.new_id])));
			await this.refreshModels();

			const activeMoved = Boolean(this.activeModelId && this.activeModelId !== openId);
			needsActiveReload = activeMoved || (result.rewritten_files?.length ?? 0) > 0;
			if (activeMoved && this.activeModelId) this.explorer.reveal(this.activeModelId);
			const newLibraryId = payload.target_library_id ?? libraryId;
			if (result.new_model_id) this.explorer.reveal(result.new_model_id);
			else if (payload.kind === 'folder') this.explorer.revealFolder(newLibraryId, result.new_path);
			else this.explorer.revealHelper(newLibraryId, result.new_path);
		} finally {
			if (ownsKey) this.movingKey = null;
			if (ownsLabel) this.refactorLabel = null;
		}
		// Reload the open model only when it moved or imports changed; moving an unrelated model needs no rebuild.
		const modelId = this.activeModelId;
		if (!modelId || !needsActiveReload) return;
		if (this.activeModel && !this.modelLoading) void this.reloadActiveModel(modelId);
		else void this.loadModel(modelId);
	}

	/** Takes what is open, remembered or unsaved of models along to their new IDs. */
	private followModels(newIds: ReadonlyMap<string, string>): void {
		const follow = (id: string) => newIds.get(id) ?? id;
		this.navigation.renameModels(follow);
		for (const [oldId, newId] of newIds) {
			if (oldId !== newId) renameModelExportPrefs(oldId, newId);
		}
		if (this.readmeModelId) this.readmeModelId = follow(this.readmeModelId);
		const unsaved = [...this.paramMemory];
		this.paramMemory.clear();
		for (const [id, values] of unsaved) this.paramMemory.set(follow(id), values);
		this.referenceOpacityOverrides = Object.fromEntries(
			Object.entries(this.referenceOpacityOverrides).map(([id, opacity]) => [follow(id), opacity]),
		);
		if (this.activeModelId) this.activeModelId = follow(this.activeModelId);
		if (this.activeModel) this.activeModel = { ...this.activeModel, id: follow(this.activeModel.id) };
	}

	/** Waits for something asked of the desktop. Why it could not be done goes in the status bar, as `action`. */
	private async reportFailure(action: string, request: Promise<Result>, fallback: string): Promise<void> {
		try {
			throwIfRefused(await request, fallback);
		} catch (err) {
			this.status = { kind: 'error', action, error: errorMessage(err) };
		}
	}

	async openModelInEditor(path = this.activeModel?.path): Promise<void> {
		if (!this.hasDesktop || !path) return;
		await this.reportFailure("Couldn't open the editor", api.openInEditor(path), 'Failed to open model in editor');
	}

	async revealPath(path = this.activeModel?.path): Promise<void> {
		if (!this.hasDesktop || !path) return;
		await this.reportFailure("Couldn't reveal the file", api.revealFile(path), 'Failed to reveal file');
	}

	async openActiveModelInEditor(): Promise<void> {
		return this.openModelInEditor();
	}

	async revealActiveModel(): Promise<void> {
		return this.revealPath();
	}

	async revealLastExport(): Promise<void> {
		if (!this.hasDesktop || !this.lastExportPath) return;
		await this.reportFailure(
			"Couldn't reveal the exported file",
			api.revealFile(this.lastExportPath),
			'Failed to reveal exported file',
		);
	}

	/** Returns what went wrong, '' when nothing did. */
	async openLastExportInSlicer(): Promise<string> {
		const modelId = this.activeModelId;
		if (!this.hasDesktop || !modelId || !this.lastExportPath || this.lastExportIsDir) return '';
		return this.openInSlicer(this.lastExportPath, "Couldn't open the slicer", modelId, this.latestRenderSeq);
	}

	private clearStatusMessageTimer(): void {
		if (this.statusMessageTimer) {
			clearTimeout(this.statusMessageTimer);
			this.statusMessageTimer = null;
		}
		this.statusBeforeMessage = null;
	}

	/** Shows a brief status message, then restores the previous build status (dimensions and timing). */
	private flashStatusMessage(message: string): void {
		const previous = this.status.kind === 'message' ? this.statusBeforeMessage : this.status;
		if (this.statusMessageTimer) clearTimeout(this.statusMessageTimer);
		this.statusBeforeMessage = previous;
		this.status = { kind: 'message', message };
		// Read back through $state so the identity check compares the same proxy reference.
		const shown = this.status;
		const modelId = this.activeModelId;
		const renderSeq = this.latestRenderSeq;
		this.statusMessageTimer = setTimeout(() => {
			this.statusMessageTimer = null;
			const restore = this.statusBeforeMessage;
			this.statusBeforeMessage = null;
			if (this.status === shown && this.activeModelId === modelId && this.latestRenderSeq === renderSeq) {
				this.status = restore ?? { kind: 'idle' };
			}
		}, 4000);
	}

	private flashReloadBadge(): void {
		this.reloadedVisible = true;
		if (this.reloadBadgeTimer) clearTimeout(this.reloadBadgeTimer);
		this.reloadBadgeTimer = setTimeout(() => {
			this.reloadedVisible = false;
			this.reloadBadgeTimer = null;
		}, 2000);
	}

	/** Takes in a changed file, '' for any. Changes that come meanwhile are taken in together, once it is done. */
	handleFileChanged(changedPath = ''): Promise<void> {
		this.flashReloadBadge();
		if (this.fileReloadInFlight) {
			const queued = this.queuedFileChangedPath;
			this.queuedFileChangedPath = queued === null || queued === changedPath ? changedPath : '';
			return this.fileReloadInFlight;
		}
		this.fileReloadInFlight = this.reloadChangedFiles(changedPath);
		return this.fileReloadInFlight;
	}

	private async reloadChangedFiles(changedPath: string): Promise<void> {
		try {
			for (let path: string | null = changedPath; path !== null; path = this.takeQueuedFileChange()) {
				await this.refreshModels();
				if (
					this.activeModelId
					&& !this.refactoring
					&& shouldReloadActiveModel(path, this.activeModel, this.models)
				) {
					await this.reloadActiveModel(this.activeModelId);
				}
			}
		} finally {
			this.fileReloadInFlight = null;
		}
	}

	private takeQueuedFileChange(): string | null {
		const path = this.queuedFileChangedPath;
		this.queuedFileChangedPath = null;
		return path;
	}

	/** Reads the active model from its file again, and builds it with what the user had changed. */
	private async reloadActiveModel(modelId: string): Promise<void> {
		try {
			const resp = await api.getModel(modelId);
			if (!this.isCurrentModel(modelId)) return;
			if (!resp.ok || !resp.model) {
				this.buildFailed = true;
				this.status = { kind: 'error', ...failureIn(resp, 'Failed to reload model schema') };
				return;
			}
			if (resp.model.parse_error) {
				this.activeModel = resp.model;
				this.buildFailed = true;
				this.status = { kind: 'error', ...failureIn(resp, resp.model.parse_error) };
				return;
			}

			// Carry over only what the user changed, so edited source defaults take effect.
			// `params` may still belong to the previous model if this one is loading.
			const ownsParams = this.activeModel?.id === modelId;
			const edits = ownsParams ? changedParams(this.params, this.presetDefaults) : {};
			const componentEdits = ownsParams
				? Object.entries(this.selectedComponentPresets).filter(
						([path, key]) => this.presetComponentPresets[path] !== key,
					)
				: [];
			const linkEdits = ownsParams ? { ...this.paramLinks } : {};
			const hadLinkEdits = ownsParams && !paramsEqual(this.paramLinks, this.presetLinks);

			this.clearHistoryIfFieldsChange(resp);
			this.takeModel(resp.model, resp);
			this.selectPresetKey(this.selectedPresetKey);
			this.selectedComponentPresets = {
				...extractComponentPresetSelections(this.selectedPreset, this.fields, this.components),
				...Object.fromEntries(componentEdits),
			};
			if (hadLinkEdits) {
				const keptLinks: Record<string, string> = {};
				for (const [path, varName] of Object.entries(linkEdits)) {
					if (findFieldByPath(this.fields, path)) keptLinks[path] = varName;
				}
				this.paramLinks = keptLinks;
			} else {
				this.paramLinks = extractPresetLinks(this.selectedPreset, this.fields);
			}
			let nextParams = normalizeParamsWithFields(
				mergeWithDefaults(presetValues(this.selectedPreset, this.defaults), edits, this.fields),
				this.fields,
			);
			if (Object.keys(this.paramLinks).length > 0 && (this.variables.loaded || this.variables.byName.size > 0)) {
				const applied = applyVariableValuesToParams(
					nextParams,
					this.paramLinks,
					this.variables.byName,
					this.fields,
				);
				nextParams = applied.params;
				this.liveLinkErrors = applied.errors;
			} else {
				this.liveLinkErrors = {};
			}
			this.params = nextParams;
			this.setModelLoadFailure();
			this.lastRendered = null;
			this.observedHasPreview = false;

			await this.triggerRender(false, true);
		} catch (err) {
			if (this.isCurrentModel(modelId)) {
				this.buildFailed = true;
				this.status = { kind: 'error', ...failureOf(err) };
			}
		}
	}

	private async handlePresetsChanged(path: string): Promise<void> {
		await this.reloadPresets();
		// The code of a model may read the presets of a library too. The worker knows whether this one's may have.
		const inLibrary = this.config.libraries.some((lib) => isInFolder(path, lib.path));
		if ((!path || inLibrary) && this.lastRendered && !this.rendering) void this.triggerRender(false, true);
		// The change may be to any model's presets, all of which the Explorer lists.
		await this.refreshModels();
	}

	private async reloadPresets(): Promise<void> {
		const modelId = this.activeModelId;
		if (!modelId) return;
		const wasModified = this.paramsModified;
		try {
			const resp = await api.getPresets(modelId);
			if (!resp.ok) return;
			this.syncModelPresetSummaries(modelId, resp.presets);
			if (resp.preferred_key !== undefined) {
				this.applyPreferredKey(resp.preferred_key, modelId);
			}
			if (!this.isCurrentModel(modelId)) return;
			this.presets = resp.presets;
			if (resp.components) {
				this.components = resp.components;
			}
			if (wasModified) return;
			// Without unsaved edits, the preset's new values apply immediately.
			if (!this.hasPreset(this.selectedPresetKey)) {
				this.applyPreset(this.presetAfterLoss());
				void this.triggerRender(false);
				return;
			}
			this.selectedComponentPresets = extractComponentPresetSelections(
				this.selectedPreset,
				this.fields,
				this.components,
			);
			const nextLinks = extractPresetLinks(this.selectedPreset, this.fields);
			const linksChanged = !paramsEqual(this.paramLinks, nextLinks);
			this.paramLinks = nextLinks;
			this.refreshLiveLinkErrors();
			const values = presetValues(this.selectedPreset, this.defaults);
			if (!paramsEqual(this.params, values) || linksChanged) {
				this.params = values;
				void this.triggerRender(false);
			}
		} catch {
			// ignore transient errors
		}
	}
}

function syncUneditedLeaves(
	current: ParamsRecord,
	prevDefaults: ParamsRecord,
	nextDefaults: ParamsRecord,
	paramLinks: Record<string, string>,
	prevPresetLinks: Record<string, string>,
	prefix = '',
): ParamsRecord {
	let out: ParamsRecord | null = null;
	for (const [key, curVal] of Object.entries(current)) {
		const path = prefix ? `${prefix}.${key}` : key;
		const prevVal = Object.prototype.hasOwnProperty.call(prevDefaults, key) ? prevDefaults[key] : undefined;
		const nextVal = Object.prototype.hasOwnProperty.call(nextDefaults, key) ? nextDefaults[key] : undefined;
		if (isPlainObject(curVal) && isPlainObject(prevVal) && isPlainObject(nextVal)) {
			const updatedChild = syncUneditedLeaves(curVal, prevVal, nextVal, paramLinks, prevPresetLinks, path);
			if (updatedChild !== curVal) {
				out ??= { ...current };
				out[key] = updatedChild;
			}
			continue;
		}
		if (Object.prototype.hasOwnProperty.call(paramLinks, path)) continue;
		if ((paramLinks[path] ?? undefined) !== (prevPresetLinks[path] ?? undefined)) continue;
		if (nextVal !== undefined && paramsEqual(curVal, prevVal) && !paramsEqual(curVal, nextVal)) {
			out ??= { ...current };
			out[key] = deepClone(nextVal);
		}
	}
	return out ?? current;
}

export const studio = new StudioState();
