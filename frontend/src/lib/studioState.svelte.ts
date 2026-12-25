import type { AccentColors, AccentRole } from './accentColors';
import { applyAccentColors } from './accentColorsDom';
import { modelOnScreen, type ModelOnScreen } from './agentRequests';
import { updatableSkillTargetIds } from './agentSkills';
import * as api from './api';
import { ApiRequestError } from './api';
import type { CadViewportController } from './cadViewer';
import {
	ancestorKeysForModel,
	buildModelTree,
	collectFolderKeys,
	collectPresetModelNodes,
	filterModelsByQueryAndRole,
	isModelRenderable,
	modelRole,
	treeContainsModel,
	type ExplorerRole,
	type TreeModelNode,
	type TreeNode,
} from './modelTree';
import {
	collectKnownTags,
	computeExplorerTags,
	normalizeTags,
	tagSlug,
	type ExplorerTagSummary,
	type KnownTag,
	type TagSortMode,
} from './tags';
import {
	clampReferenceOpacity,
	DEFAULT_REFERENCE_EDGE_OPACITY,
	DEFAULT_SHOW_REFERENCE_EDGES,
	isReferenceDisplayCustomized,
	modelReferenceOpacities,
	referenceOpacityRange,
	uniformOpacities,
} from './referenceDisplay';
import { modelFailure } from './modelFailure';
import { NavigationHistory, type Place } from './navigation.svelte';
import { ParamHistory, type ParamSnapshot } from './paramHistory';
import { pathBasename } from './paths';
import { BASE_PRESET_KEY, hasCustomBaseMeta, isCustomBaseLabel, openingPresetKey } from './presetSelection';
import { addReadOnlyChange, movablePaths, moveTarget, removeReadOnlyNotice } from './readOnlyNotices';
import { buildSpecPresets, hasDynamicFields, type DynamicState } from './dynamic';
import { RequestSequence } from './requestSequence';
import { DEFAULT_THEME, normalizeTheme } from './themes';
import { errorMessage } from './errors';
import type { PaneId } from './layout';
import { readStored, writeStored } from './storage';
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
	mergeWithDefaults,
	normalizeParamsWithFields,
	paramsEqual,
	presetValues,
	setParamByPath,
	significantComponentPresets,
	withComponentPick,
} from './params';
import type {
	AppearanceConfig,
	SectionStyle,
	AppUpdateStatus,
	UpdateCheck,
	InstallLibraryRequest,
	InstallLibraryResponse,
	LibraryChangeResponse,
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
	Result,
	ParamField,
	ParamsRecord,
	ParamUpdateMode,
	Preset,
	PresetSummary,
	ReadOnlyLibraryChange,
	TransferFilesResponse,
	ScaffoldRequest,
	RenameModelRequest,
	RenderResponse,
	SavePresetResponse,
	ScaffoldResponse,
	SetupProgressEvent,
	StatusState,
	UpdateDefaultsResponse,
	VerificationStatus,
} from './types';

const THEME_STORAGE_KEY = 'slidercad-theme';
const COLLAPSED_TREE_STORAGE_KEY = 'slidercad-tree-collapsed';
const EXPLORER_TAG_SORT_STORAGE_KEY = 'slidercad-explorer-tag-sort';
const RENDER_DEBOUNCE_MS = 180;
const MAX_SETUP_LOG_LINES = 300;

/** Why a read-only library takes no library presets, where a save offers Library. */
export const READ_ONLY_LIBRARY_HINT = 'This library is read-only, so its presets cannot be changed.';

function loadTagSort(): TagSortMode {
	return readStored(EXPLORER_TAG_SORT_STORAGE_KEY) === 'count' ? 'count' : 'alpha';
}

function loadCollapsedFolders(): Record<string, boolean> {
	let saved: unknown;
	try {
		saved = JSON.parse(readStored(COLLAPSED_TREE_STORAGE_KEY) ?? '{}');
	} catch {
		return {};
	}
	// Before v0.7 it was a list of the collapsed keys.
	if (Array.isArray(saved)) return Object.fromEntries(saved.map((key) => [key, true]));
	return Object.fromEntries(Object.entries(saved ?? {}).filter(([, collapsed]) => typeof collapsed === 'boolean'));
}

function normalizeSlash(p: string): string {
	return p.replace(/\\/g, '/');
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

/** What went wrong, as the status bar shows it. */
interface Failure {
	error: string;
	traceback?: string;
	summary?: string;
}

/** The failure in an answer, with `fallback` for one that does not say what it was. */
function failureIn({ error, traceback, summary }: ModelResult, fallback: string): Failure {
	return { error: error || fallback, traceback, summary };
}

function failureOf(err: unknown): Failure {
	const error = errorMessage(err);
	return err instanceof ApiRequestError ? { error, traceback: err.traceback, summary: err.summary } : { error };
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
	/** What the Ask AI Agent dialog is about: a new model in a library, or a change to one there. Null when closed. */
	agentPrompt = $state.raw<{ libraryId: string; model?: ModelOnScreen } | null>(null);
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

	private navigation = new NavigationHistory();
	canGoBack = $derived(this.navigation.back.some((place) => this.canVisit(place)));
	canGoForward = $derived(this.navigation.forward.some((place) => this.canVisit(place)));
	libraryErrors = $state<Record<string, string>>({});
	modelsLoading = $state(false);
	modelsError = $state('');
	searchQuery = $state('');
	filterDrawerOpen = $state(false);
	selectedRoles = $state<ExplorerRole[]>([]);
	selectedTagSlugs = $state<string[]>([]);
	filterUntagged = $state(false);
	tagSort = $state<TagSortMode>(loadTagSort());
	collapsedFolders = $state<Record<string, boolean>>(loadCollapsedFolders());
	nodeCollapseOverrides = $state<Record<string, boolean>>({});
	explorerRevealRequest = $state<{ modelId: string; seq: number } | null>(null);

	availableRoles = $derived.by<ExplorerRole[]>(() => {
		const present = new Set<ExplorerRole>();
		for (const model of this.models) {
			present.add(modelRole(model));
		}
		return (['model', 'component', 'spec'] as const).filter((r) => present.has(r));
	});
	hasActiveRoleFilter = $derived(this.selectedRoles.length > 0);
	hasActiveTagFilter = $derived(this.selectedTagSlugs.length > 0 || this.filterUntagged);
	hasActiveFilterDrawer = $derived(this.hasActiveRoleFilter || this.hasActiveTagFilter);
	isFiltering = $derived(this.searchQuery.trim() !== '' || this.hasActiveFilterDrawer);
	knownTags = $derived.by<KnownTag[]>(() => collectKnownTags(this.models));
	explorerScopedModels = $derived.by<ModelInfo[]>(() =>
		filterModelsByQueryAndRole(this.models, this.searchQuery, this.selectedRoles),
	);
	explorerTags = $derived.by<ExplorerTagSummary>(() =>
		computeExplorerTags(this.explorerScopedModels, this.selectedTagSlugs, {
			sort: this.tagSort,
			allModels: this.models,
		}),
	);

	modelTree = $derived.by<TreeNode[]>(() => {
		const libs = this.config.libraries;
		return buildModelTree(libs, this.models, this.libraryErrors, {
			query: this.searchQuery,
			roles: this.selectedRoles,
			tags: this.selectedTagSlugs,
			untagged: this.filterUntagged,
		});
	});

	/** Whether any folder or list of presets in the Explorer is open. */
	hasExpandedTreeNodes = $derived(
		(!this.isFiltering && collectFolderKeys(this.modelTree).some((key) => !this.isFolderCollapsed(key)))
			|| collectPresetModelNodes(this.modelTree).some(
				(node) => !this.isNodeCollapsed(node.key, !node.presetsExpandedByDefault),
			),
	);
	canExpandFolders = $derived(!this.isFiltering && this.modelTree.length > 0 && !this.hasExpandedTreeNodes);

	toggleRoleFilter(role: ExplorerRole): void {
		if (this.selectedRoles.includes(role)) {
			this.selectedRoles = this.selectedRoles.filter((r) => r !== role);
		} else {
			this.selectedRoles = [...this.selectedRoles, role];
		}
	}

	setTagSort(mode: TagSortMode): void {
		this.tagSort = mode;
		writeStored(EXPLORER_TAG_SORT_STORAGE_KEY, mode);
	}

	toggleTagSort(): void {
		this.setTagSort(this.tagSort === 'alpha' ? 'count' : 'alpha');
	}

	toggleTagFilter(rawTag: string): void {
		const slug = tagSlug(rawTag);
		if (!slug) return;
		this.filterUntagged = false;
		if (this.selectedTagSlugs.includes(slug)) {
			this.selectedTagSlugs = this.selectedTagSlugs.filter((s) => s !== slug);
		} else {
			this.selectedTagSlugs = [...this.selectedTagSlugs, slug];
		}
	}

	toggleUntaggedFilter(): void {
		const next = !this.filterUntagged;
		this.filterUntagged = next;
		if (next) {
			this.selectedTagSlugs = [];
		}
	}

	clearFilterDrawer(): void {
		this.selectedRoles = [];
		this.selectedTagSlugs = [];
		this.filterUntagged = false;
	}

	clearExplorerFilters(): void {
		this.searchQuery = '';
		this.clearFilterDrawer();
	}

	isNodeCollapsed(key: string, defaultCollapsed = false): boolean {
		if (key in this.nodeCollapseOverrides) {
			return this.nodeCollapseOverrides[key];
		}
		return defaultCollapsed;
	}

	toggleNodeCollapsed(key: string, defaultCollapsed = false): void {
		const nextCollapsed = !this.isNodeCollapsed(key, defaultCollapsed);
		const next = { ...this.nodeCollapseOverrides };
		if (nextCollapsed === defaultCollapsed) {
			delete next[key];
		} else {
			next[key] = nextCollapsed;
		}
		this.nodeCollapseOverrides = next;
	}

	private saveCollapsedFolders(): void {
		writeStored(COLLAPSED_TREE_STORAGE_KEY, JSON.stringify(this.collapsedFolders));
	}

	isFolderCollapsed(key: string): boolean {
		if (this.isFiltering) {
			return false;
		}
		return Boolean(this.collapsedFolders[key]);
	}

	toggleFolder(key: string): void {
		const next = { ...this.collapsedFolders };
		if (this.isFolderCollapsed(key)) {
			delete next[key];
		} else {
			next[key] = true;
		}
		this.collapsedFolders = next;
		this.saveCollapsedFolders();
	}

	expandAllFolders(): void {
		const next = { ...this.collapsedFolders };
		for (const key of collectFolderKeys(this.modelTree)) {
			delete next[key];
		}
		this.collapsedFolders = next;
		this.saveCollapsedFolders();
	}

	collapseAll(): void {
		if (!this.isFiltering) {
			const nextFolders = { ...this.collapsedFolders };
			for (const key of collectFolderKeys(this.modelTree)) {
				nextFolders[key] = true;
			}
			this.collapsedFolders = nextFolders;
			this.saveCollapsedFolders();
		}

		const presetModels = collectPresetModelNodes(this.modelTree);
		if (presetModels.length > 0) {
			const nextNodes = { ...this.nodeCollapseOverrides };
			for (const node of presetModels) {
				const defaultCollapsed = !node.presetsExpandedByDefault;
				if (defaultCollapsed) {
					delete nextNodes[node.key];
				} else {
					nextNodes[node.key] = true;
				}
			}
			this.nodeCollapseOverrides = nextNodes;
		}
	}

	revealModelInExplorer(modelId: string): void {
		if (this.isFiltering && !treeContainsModel(this.modelTree, modelId)) {
			this.clearExplorerFilters();
		}
		const keys = ancestorKeysForModel(this.modelTree, modelId);
		if (keys.length > 0) {
			const next = { ...this.collapsedFolders };
			let changed = false;
			for (const key of keys) {
				if (next[key]) {
					delete next[key];
					changed = true;
				}
			}
			if (changed) {
				this.collapsedFolders = next;
				this.saveCollapsedFolders();
			}
		}
		this.explorerRevealRequest = {
			modelId,
			seq: (this.explorerRevealRequest?.seq ?? 0) + 1,
		};
	}

	async openComponent(componentId: string): Promise<void> {
		this.revealModelInExplorer(componentId);
		await this.selectModel(componentId);
	}

	// Active model workspace
	activeModelId = $state<string | null>(null);
	activeModel = $state<ModelInfo | null>(null);
	modelLoading = $state(false);
	modelLoadError = $state('');
	modelLoadTraceback = $state('');
	modelLoadSummary = $state('');
	fields = $state<ParamField[]>([]);
	defaults = $state<ParamsRecord>({});
	#params = $state<ParamsRecord>({});

	/** The current values. Setting them applies `bind=`, so a bound field always matches its source. */
	get params(): ParamsRecord {
		return this.#params;
	}

	set params(values: ParamsRecord) {
		this.#params = applyBindings(values, this.fields);
		this.requestDynamic();
	}
	presets = $state<Preset[]>([]);
	#components = $state<Record<string, ComponentPresetBundle>>({});

	/** The spec and component bundles the open model uses. A change re-asks which spec presets fit. */
	get components(): Record<string, ComponentPresetBundle> {
		return this.#components;
	}

	set components(bundles: Record<string, ComponentPresetBundle>) {
		this.#components = bundles;
		this.requestDynamic();
	}

	/** What the model's functions said about the current values, by field path. Empty when it has none. */
	dynamicState = $state<DynamicState>({});
	private dynamicSeq = new RequestSequence();
	private dynamicAbort: AbortController | null = null;
	private dynamicQueued = false;
	private dynamicInFlight = false;
	private dynamicRerun = false;

	/**
	 * Ask the worker to evaluate the model's functions for the values as they now stand. Every
	 * change of values or bundles comes through here, once per synchronous burst; one request is in
	 * flight at a time, and a change meanwhile sends one more when it returns.
	 */
	private requestDynamic(): void {
		if (this.dynamicInFlight) {
			this.dynamicRerun = true;
			return;
		}
		if (this.dynamicQueued) return;
		this.dynamicQueued = true;
		queueMicrotask(() => {
			this.dynamicQueued = false;
			void this.runDynamic();
		});
	}

	/** Forget the model's answers, and any request still on its way. */
	private resetDynamic(): void {
		this.dynamicSeq.begin();
		this.dynamicAbort?.abort();
		this.dynamicAbort = null;
		this.dynamicState = {};
	}

	private async runDynamic(): Promise<void> {
		if (this.dynamicInFlight) {
			this.dynamicRerun = true;
			return;
		}
		this.dynamicInFlight = true;
		try {
			do {
				this.dynamicRerun = false;
				const modelId = this.activeModelId;
				// While a model loads, the fields belong to the previous one; loading sets the values when done.
				if (!modelId || this.modelLoading || !hasDynamicFields(this.fields)) {
					this.resetDynamic();
					continue;
				}
				const ticket = this.dynamicSeq.begin();
				const abort = new AbortController();
				this.dynamicAbort = abort;
				try {
					const resp = await api.evaluateDynamic(
						modelId,
						deepClone(this.params),
						buildSpecPresets(this.fields, this.components),
						abort.signal,
					);
					if (!this.dynamicSeq.isLatest(ticket) || this.activeModelId !== modelId) continue;
					// `error` with ok: the values could not even build the params object; a build will say why.
					if (!resp.ok || resp.error) throw new Error(resp.error || 'The model could not be evaluated');
					this.dynamicState = resp.fields ?? {};
				} catch (err) {
					if (!this.dynamicSeq.isLatest(ticket) || abort.signal.aborted) continue;
					console.warn("Could not evaluate the model's dynamic limits", err);
					this.dynamicState = {};
				}
			} while (this.dynamicRerun);
		} finally {
			this.dynamicInFlight = false;
		}
	}
	selectedComponentPresets = $state<Record<string, string>>({});
	selectedPresetKey = $state(BASE_PRESET_KEY);
	preferredKey = $state('');
	defaultExportFilename = $state('');
	exportFilename = $state('');
	exportFilenameEdited = $state(false);
	exportQuality = $state<ExportQuality>('standard');
	lastExportPath = $state('');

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

	/**
	 * What is on screen, for `slidercad-cli show --current`. While a model loads or cannot be read, only which
	 * one it is: the values still belong to the model before it.
	 */
	openModelReport = $derived.by<OpenModelReport>(() => {
		if (!this.activeModelId) return { model: '' };
		if (!this.activeModelReady || this.activeModelIsScript) return { model: this.activeModelId };
		return {
			model: this.activeModelId,
			preset: this.selectedPresetKey,
			params: $state.snapshot(this.params),
			component_presets: $state.snapshot(this.selectedComponentPresets),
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
		this.params = presetValues(preset, this.defaults);
	}

	/** The open model's defaults can be rewritten in its source file (update-defaults). */
	canUpdateSource = $derived(
		Boolean(this.activeModel?.parametric && !this.activeModelIsSpec && !this.activeLibraryReadOnly),
	);

	presetDefaults = $derived.by<ParamsRecord>(() => presetValues(this.selectedPreset, this.defaults));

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
			|| !paramsEqual(this.effectiveComponentPresets, this.effectivePresetComponentPresets),
	);

	// Render & status
	buildStartedAt = $state<number | null>(null);
	rendering = $derived(this.buildStartedAt !== null);
	exporting = $state(false);
	hasMesh = $state(false);
	/** The opacity the active model gives each reference part on screen, by part ID. */
	private modelReferenceOpacities = $state<Record<string, number>>({});
	referencePartIds = $derived(Object.keys(this.modelReferenceOpacities));
	observedHasPreview = $state(false);
	showReference = $state(true);
	/** Reference opacity picked in the Reference menu, by model. Kept only until the app closes. */
	private referenceOpacityOverrides = $state<Record<string, number>>({});
	private referenceOpacityOverride = $derived(this.referenceOpacityOverrides[this.activeModelId ?? ''] ?? null);
	/** Lowest and highest reference opacity on screen; they differ when the model's parts do. */
	referenceOpacity = $derived(
		this.referenceOpacityOverride === null
			? referenceOpacityRange(this.modelReferenceOpacities)
			: { min: this.referenceOpacityOverride, max: this.referenceOpacityOverride },
	);
	showReferenceEdges = $state(DEFAULT_SHOW_REFERENCE_EDGES);
	referenceEdgeOpacity = $state(DEFAULT_REFERENCE_EDGE_OPACITY);
	referenceDisplayCustomized = $derived(
		isReferenceDisplayCustomized(
			this.referenceOpacityOverride !== null,
			this.showReferenceEdges,
			this.referenceEdgeOpacity,
		),
	);
	activeModelHasPreview = $derived(
		Boolean(this.activeModel?.has_preview) || this.observedHasPreview || this.referencePartIds.length > 0,
	);
	status = $state<StatusState>({ kind: 'idle' });

	/** Which stage of the active model failed, if any: the one answer the viewport and parameters pane share. */
	modelFailure = $derived(
		modelFailure({
			activeModel: this.activeModel,
			modelLoadError: this.modelLoadError,
			modelLoadTraceback: this.modelLoadTraceback,
			modelLoadSummary: this.modelLoadSummary,
			status: this.status,
		}),
	);

	private viewport: CadViewportController | null = null;
	private pendingRender: {
		modelId: string;
		shapes: unknown;
		resetCamera: boolean;
	} | null = null;
	/** Unsaved values by model, for when one opens again. */
	private paramMemory = new Map<string, ParamSnapshot>();
	private nullableGroupMemory = new Map<string, ParamsRecord>();
	/** Undo and redo for the active model's parameters; cleared when another model opens. */
	private history = new ParamHistory();
	canUndo = $state(false);
	canRedo = $state(false);
	private latestRenderSeq = 0;
	private renderAbort: AbortController | null = null;
	/** The values on screen, as makeRenderKey has them, and whether reference geometry was built with them. */
	private lastRendered: { key: string; withPreview: boolean } | null = null;
	private inFlightRenderWithPreview: boolean | null = null;
	private debounceTimer: ReturnType<typeof setTimeout> | null = null;
	private reloadBadgeTimer: ReturnType<typeof setTimeout> | null = null;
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
	private renderPending(): void {
		if (!this.viewport || !this.pendingRender || !this.isCurrentModel(this.pendingRender.modelId)) return;
		const { modelId, shapes, resetCamera } = this.pendingRender;
		this.pendingRender = null;
		this.hasMesh = true;
		this.viewport.renderShapes(modelId, shapes, resetCamera, this.referencePartIds, this.referenceOpacityOverride);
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

	/** Overrides the opacity of all the active model's reference geometry. */
	setReferenceOpacity(opacity: number): void {
		if (!this.activeModelId) return;
		const clamped = clampReferenceOpacity(opacity);
		this.referenceOpacityOverrides[this.activeModelId] = clamped;
		this.viewport?.setReferenceOpacities(uniformOpacities(this.referencePartIds, clamped));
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
		this.viewport?.setReferenceOpacities(this.modelReferenceOpacities);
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
			onPresetsChanged: () => {
				void this.handlePresetsChanged();
			},
			onReadOnlyLibraryChanged: (event) => this.noteReadOnlyChange(event),
			onReadmeChanged: () => this.handleReadmeChanged(),
			onWorkerError: (err) => {
				this.workerError = err;
				if (this.activeModelId) {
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
	async adoptLibrary(id: string, commit: string): Promise<LibraryChangeResponse> {
		const resp = await api.adoptLibrary(id, commit);
		await this.afterLibraryChange(resp);
		return resp;
	}

	/** Updates a library to `commit`. The worker reloads and the model list refreshes through file-changed. */
	async updateLibrary(
		id: string,
		opts: { commit: string; discard_modified?: boolean; force?: boolean },
	): Promise<LibraryChangeResponse> {
		const resp = await api.updateLibrary(id, opts);
		await this.afterLibraryChange(resp);
		return resp;
	}

	/**
	 * Installs a library from GitHub, or adds one already downloaded, and points
	 * the app at it. Throws ApiRequestError when the server refuses.
	 */
	async installLibrary(req: InstallLibraryRequest): Promise<InstallLibraryResponse> {
		const resp = await api.installLibrarySource(req);
		if (!resp.ok) return resp;
		if (resp.config) await this.applySavedConfig(resp.config);
		if (resp.statuses) this.libraryStatuses = statusesById(resp.statuses);
		return resp;
	}

	private async afterLibraryChange(resp: LibraryChangeResponse): Promise<void> {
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

	/** Opens the Ask AI Agent dialog for a change to the open model, as it is on screen. */
	askToEditModel(): void {
		const model = this.activeModel;
		if (!model) return;
		const changed = changedParams(this.params, this.presetDefaults);
		this.agentPrompt = {
			libraryId: model.library_id,
			model: modelOnScreen(model, this.selectedPreset, changed),
		};
	}

	/** Opens a model with its README showing. */
	async viewModelReadme(modelId: string): Promise<void> {
		if (this.activeModelId === modelId) {
			this.showReadme(modelId);
			return;
		}
		this.leavePlace();
		workspaceLayout.show('readme');
		this.revealModelInExplorer(modelId);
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
			this.revealModelInExplorer(modelId);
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
		this.unsubscribeSSE?.();
		this.unsubscribeSSE = null;
		this.initialized = false;
	}

	private async handleSSEReconnect(): Promise<void> {
		await this.loadConfig();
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

	resetExportFilename(): void {
		this.exportFilename = this.defaultExportFilename;
		this.exportFilenameEdited = false;
	}

	setExportQuality(quality: ExportQuality): void {
		this.exportQuality = quality;
		this.config = { ...this.config, export_quality: quality };
	}

	async loadConfig(): Promise<void> {
		try {
			const resp = await api.getConfig();
			this.takeConfig(resp);
			// Never cleared here: the server forgets the error at the next save, often before the user has read it.
			if (resp.config_error) {
				this.configProblem = { error: resp.config_error, backupPath: resp.corrupt_backup_path ?? '' };
			}
			this.exportQuality = resp.config.export_quality ?? 'standard';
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
		this.presetDetailsModalOpen = false;
		this.presetDetailsKey = null;
		this.managePresetsModalOpen = false;
		this.updateSourceModalOpen = false;
		this.exportModalOpen = false;
		this.presetActionTarget = null;
	}

	clearActiveModel(): void {
		this.resetDynamic();
		this.abandonBuild();
		this.clearHistory();
		this.activeModelId = null;
		this.components = {};
		this.selectedComponentPresets = {};
		this.nullableGroupMemory.clear();
		this.selectedPresetKey = BASE_PRESET_KEY;
		this.lastExportPath = '';
		this.nameExport('');
		this.lastRendered = null;
		this.status = { kind: 'idle' };
		this.clearModel(null);
	}

	/** Leaves the open model without values or geometry, for when it closes or cannot be read. */
	private clearModel(model: ModelInfo | null, failure?: Failure): void {
		this.closeModelModals();
		this.activeModel = model;
		this.fields = [];
		this.defaults = {};
		this.params = {};
		this.presets = [];
		this.preferredKey = '';
		this.observedHasPreview = false;
		this.clearGeometry();
		this.setModelLoadFailure(failure);
	}

	private setModelLoadFailure(failure?: Failure): void {
		this.modelLoadError = failure?.error ?? '';
		this.modelLoadTraceback = failure?.traceback ?? '';
		this.modelLoadSummary = failure?.summary ?? '';
	}

	/** Takes the model out of the 3D view, and forgets a build that waits for the view to be there. */
	private clearGeometry(): void {
		this.hasMesh = false;
		this.modelReferenceOpacities = {};
		this.pendingRender = null;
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
		if (resp.config.export_quality) this.exportQuality = resp.config.export_quality;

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
			this.models = [];
			this.libraryErrors = {};
			this.modelsError = '';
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
			this.models = [];
			this.libraryErrors = {};
			this.modelsError = errorMessage(err);
		} finally {
			this.modelsLoading = false;
		}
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
			this.resetDynamic();
			this.closeModelModals();
			this.clearHistory();
			this.nullableGroupMemory.clear();
			this.modelReferenceOpacities = {};
			this.observedHasPreview = false;
			this.lastRendered = null;
			this.readmeModelId = null;
		}
		this.activeModelId = modelId;
		this.modelLoading = true;
		this.setModelLoadFailure();
		this.lastExportPath = '';
		this.nameExport('');
		this.pendingRender = null;
		this.cancelPendingRender();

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
		this.params = normalizeParamsWithFields(
			mergeWithDefaults(this.defaults, unsaved.params, this.fields),
			this.fields,
		);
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
				this.nullableGroupMemory.set(groupPath, deepClone(current));
			}
			this.params = setParamByPath(this.params, groupPath, null);
		} else {
			const remembered = this.nullableGroupMemory.get(groupPath);
			let nextVal: ParamsRecord;
			if (remembered) {
				nextVal = deepClone(remembered);
			} else if (field.component_id) {
				const compKey = this.selectedComponentPresets[groupPath] || BASE_PRESET_KEY;
				nextVal = componentPresetValues(field, compKey, this.components);
			} else {
				nextVal = getGroupDefaultsForField(field);
			}
			this.params = setParamByPath(this.params, groupPath, nextVal);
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
		this.params = snapshot.params;
		void this.triggerRender(false);
		return true;
	}

	private makeRenderKey(modelId: string, params: ParamsRecord): string {
		return `${modelId}:${JSON.stringify(params)}`;
	}

	updateParam(path: string, value: unknown, mode: ParamUpdateMode = 'debounced'): void {
		this.recordUndo(path);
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

	commitPreviewIfStale(): void {
		const modelId = this.activeModelId;
		if (!modelId || this.rendering || this.debounceTimer) return;
		if (this.makeRenderKey(modelId, this.params) !== this.lastRendered?.key) {
			void this.triggerRender(false);
		}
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
		this.buildStartedAt = null;
	}

	async cancelActiveBuild(): Promise<void> {
		this.abandonBuild();
		try {
			await api.cancelRender();
		} catch {
			// ignore cancel errors if worker already stopped
		}
		this.status = { kind: 'message', message: 'Build cancelled' };
	}

	async triggerRender(resetCamera: boolean, force = false): Promise<void> {
		const modelId = this.activeModelId;
		if (!modelId) return;

		if (!this.activeModelRenderable) {
			this.abandonBuild();
			this.hasMesh = false;
			this.pendingRender = null;
			this.lastRendered = null;
			this.viewport?.clear();
			this.status = { kind: 'idle' };
			return;
		}

		const params = deepClone(this.params);
		const key = this.makeRenderKey(modelId, params);
		const withPreview = this.showReference;
		if (!force && !resetCamera && this.isBuilt(key, withPreview)) {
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
		this.buildStartedAt = Date.now();
		// Newer params (e.g., slider drag) make a result stale even before their own build starts.
		const isStale = () =>
			seq !== this.latestRenderSeq
			|| !this.isCurrentModel(modelId)
			|| this.makeRenderKey(modelId, this.params) !== key;

		try {
			const resp = await api.renderModel(modelId, params, abort.signal, withPreview);
			if (resp.superseded || isStale()) return;
			if (resp.ok) {
				this.lastRendered = { key, withPreview };
				this.showBuild(modelId, resp, resetCamera);
			} else {
				this.showBuildFailure(failureIn(resp, 'Model build failed'));
			}
		} catch (err) {
			if (!abort.signal.aborted && !isStale()) this.showBuildFailure(failureOf(err));
		} finally {
			if (seq === this.latestRenderSeq) {
				this.renderAbort = null;
				this.inFlightRenderWithPreview = null;
				this.buildStartedAt = null;
			}
		}
	}

	/** Whether the last build is of these values, and has the reference geometry if that is wanted. */
	private isBuilt(key: string, withPreview: boolean): boolean {
		if (key !== this.lastRendered?.key) return false;
		return !this.activeModelHasPreview || withPreview === this.lastRendered.withPreview;
	}

	private showBuild(modelId: string, build: RenderResponse, resetCamera: boolean): void {
		if (build.export_filename) {
			this.defaultExportFilename = build.export_filename;
			if (!this.exportFilenameEdited) this.exportFilename = build.export_filename;
		}

		const referenceIds = build.reference_part_ids ?? [];
		this.modelReferenceOpacities = modelReferenceOpacities(build.shapes, referenceIds);
		if (build.has_preview || referenceIds.length > 0) this.observedHasPreview = true;

		if (build.shapes) {
			this.pendingRender = { modelId, shapes: build.shapes, resetCamera };
			this.renderPending();
		}

		this.status = {
			kind: 'ok',
			bbox: build.bbox ?? null,
			buildTimeMs: build.build_time_ms ?? 0,
			tessellateTimeMs: build.tessellate_time_ms ?? 0,
			cached: build.cached,
			previewWarning: build.preview_warning,
			previewTraceback: build.preview_traceback,
		};
	}

	private showBuildFailure(failure: Failure): void {
		this.lastRendered = null;
		this.clearGeometry();
		this.status = { kind: 'error', ...failure };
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

	/** The current values and component preset picks, as a preset save sends them. */
	private presetValuesPayload(): api.PresetValuesPayload {
		return { params: this.params, component_presets: this.selectedComponentPresets };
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
		if (!preset || preset.source === 'user') return 'This is your personal preset.';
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

	async exportActiveModel(format: ExportFormat, options: ExportOptions = {}): Promise<ExportResult> {
		const modelId = this.activeModelId;
		if (!modelId) {
			return { ok: false, error: 'No active model selected' };
		}
		this.exporting = true;
		try {
			const resp = await api.exportModel(modelId, this.params, format, this.hasDesktop, {
				...options,
				quality: options.quality ?? this.exportQuality,
				filename: options.filename ?? (this.exportFilename.trim() || undefined),
			});
			if (!resp.ok) return this.showExportFailure(failureIn(resp, 'Export failed'));
			if (resp.cancelled) return resp;
			this.lastExportPath = (this.hasDesktop && resp.path) || '';
			const name = pathBasename(resp.path ?? '') || `${modelId}.${format}`;
			const kb = Math.ceil((resp.size ?? 0) / 1024);
			this.status = { kind: 'message', message: `Exported ${name} (${kb} KB)` };
			return resp;
		} catch (err) {
			return this.showExportFailure(failureOf(err));
		} finally {
			this.exporting = false;
		}
	}

	private showExportFailure(failure: Failure): ExportResult {
		this.lastExportPath = '';
		this.status = { kind: 'error', action: 'Export failed', ...failure };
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

	async renameModel(modelId: string, payload: RenameModelRequest): Promise<void> {
		const resp = await api.renameModel(modelId, payload);
		throwIfRefused(resp, 'Failed to rename model');
		const newId = resp.model_id;
		const wasActive = this.isCurrentModel(modelId);
		if (newId) {
			this.navigation.renameModel(modelId, newId);
			if (this.readmeModelId === modelId) this.readmeModelId = newId;
		}
		await this.refreshModels();
		if (wasActive && newId) await this.loadModel(newId);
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

	async openLastExportInSlicer(): Promise<void> {
		if (!this.hasDesktop || !this.lastExportPath) return;
		await this.reportFailure(
			"Couldn't open the slicer",
			api.openInSlicer(this.lastExportPath),
			'Failed to open in slicer',
		);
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
				if (this.activeModelId && shouldReloadActiveModel(path, this.activeModel, this.models)) {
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
				this.status = { kind: 'error', ...failureIn(resp, 'Failed to reload model schema') };
				return;
			}
			if (resp.model.parse_error) {
				this.activeModel = resp.model;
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

			this.clearHistoryIfFieldsChange(resp);
			this.takeModel(resp.model, resp);
			this.selectPresetKey(this.selectedPresetKey);
			this.selectedComponentPresets = {
				...extractComponentPresetSelections(this.selectedPreset, this.fields, this.components),
				...Object.fromEntries(componentEdits),
			};
			this.params = normalizeParamsWithFields(
				mergeWithDefaults(presetValues(this.selectedPreset, this.defaults), edits, this.fields),
				this.fields,
			);
			this.setModelLoadFailure();
			this.lastRendered = null;
			this.observedHasPreview = false;

			await this.triggerRender(false, true);
		} catch (err) {
			if (this.isCurrentModel(modelId)) this.status = { kind: 'error', ...failureOf(err) };
		}
	}

	private async handlePresetsChanged(): Promise<void> {
		await this.reloadPresets();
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
			const values = presetValues(this.selectedPreset, this.defaults);
			if (!paramsEqual(this.params, values)) {
				this.params = values;
				void this.triggerRender(false);
			}
		} catch {
			// ignore transient errors
		}
	}
}

export const studio = new StudioState();
