import type { AccentColors } from './accentColors';

/** What an answer says about whether the server did as asked. */
export interface Result {
	ok: boolean;
	error?: string;
}

/** The same where the user's model code ran, which can fail in ways of its own. */
export interface ModelResult extends Result {
	traceback?: string;
	/** One plain sentence for a recognised geometry failure; the error and traceback stay below it. */
	summary?: string;
}

export interface Library {
	id: string;
	name: string;
	path: string;
	/**
	 * SliderCAD will not write into the folder: no new models, renames, source default updates
	 * or library presets. Presets saved to the user's settings still work.
	 */
	read_only?: boolean;
}

export type ExportQuality = 'draft' | 'standard' | 'fine' | 'custom';

/** How panes draw their sections: the Explorer's libraries and the parameter groups. */
export type SectionStyle = 'full-width' | 'cards';

/** How the app looks, saved with the other settings. */
export interface AppearanceConfig {
	theme: string;
	section_style?: SectionStyle;
	/** The user's own accent colours, by theme id. */
	theme_colors?: Record<string, AccentColors>;
}

/** A pane layout the user saved. The arrangement is as it was saved, which may be by another version. */
export interface SavedLayout {
	name: string;
	arrangement: unknown;
}

export interface Config extends AppearanceConfig {
	libraries: Library[];
	python_path: string;
	/** Where exports are saved. Never blank: the server fills in the default folder. */
	export_dir: string;
	preset_save_scope?: 'user' | 'library' | string;
	editor_command?: string;
	slicer_command?: string;
	export_quality?: ExportQuality;
	layouts?: SavedLayout[];
}

export interface ConfigResponse {
	config: Config;
	needs_onboarding: boolean;
	has_desktop: boolean;
	/** Whether SliderCAD checks for updates on its own, with the mode's default applied. */
	updates_check_enabled: boolean;
	os: string;
	version: string;
	/** Why config.json could not be read at startup; gone once settings are saved again. */
	config_error?: string;
	/** The copy kept of an unreadable config.json; absent if it could not be made. */
	corrupt_backup_path?: string;
	worker_error: string;
	/** Set when the launch before this one ended unexpectedly, until dismissed. */
	previous_crash?: PreviousCrash;
}

export interface PreviousCrash {
	time: string;
}

/** The text a user shares with a bug report. */
export interface DiagnosticsReport {
	ok: boolean;
	id: string;
	filename: string;
	text: string;
}

export interface DiagnosticsSaveResponse {
	ok: boolean;
	cancelled: boolean;
	path: string;
}

export interface DetectedProject {
	path: string;
	name: string;
	model_count: number;
	has_agents_md?: boolean;
	/** Where its library.json says the library is published; such folders start read-only. */
	source?: string;
}

export interface ProjectDirInfo {
	path: string;
	exists: boolean;
	is_dir: boolean;
	is_empty: boolean;
	has_models: boolean;
	model_count: number;
	has_agents_md?: boolean;
	/** Where its library.json says the library is published; such folders start read-only. */
	source?: string;
}

export interface SetupDefaultsResponse {
	default_download_dir: string;
	default_my_models_dir: string;
	studio_venv_dir: string;
	detected_projects: DetectedProject[];
	os: string;
}

export interface SetupInspectDirResponse extends Result {
	info: ProjectDirInfo;
}

export interface PythonCandidate {
	path: string;
	source: string;
	source_detail?: string;
	version: string;
	version_ok: boolean;
	has_build123d: boolean;
	build123d_version?: string;
	build123d_version_ok?: boolean;
	/** False when build123d is newer than SliderCAD has been tested with. */
	build123d_tested?: boolean;
	has_ocp_tessellate: boolean;
	error?: string;
}

export interface SetupProbeResponse {
	candidates: PythonCandidate[];
	recommended?: PythonCandidate | null;
	has_uv: boolean;
	managed_python_version: string;
	studio_venv_dir: string;
	requirements_files: string[];
	/** The newest build123d minor SliderCAD has been tested with, such as `0.14`. */
	build123d_tested_up_to: string;
}

export interface SetupDownloadResponse extends Result {
	cancelled?: boolean;
	project_info?: ProjectDirInfo;
}

export interface SetupInstallEnvResponse extends Result {
	cancelled?: boolean;
	python_path?: string;
}

export interface SetupUpgradePreviewResponse extends Result {
	has_updates?: boolean;
	/** Package changes in uv's own notation: `- name==old`, `+ name==new`. */
	summary_lines?: string[];
}

export interface SetupProgressEvent {
	task: 'download' | 'install' | string;
	stage: string;
	message: string;
	bytes_downloaded?: number;
	total_bytes?: number;
	files_extracted?: number;
	total_files?: number;
}

export interface SetupLogEvent {
	line: string;
}

export interface DialogResponse {
	path: string;
	cancelled: boolean;
}

export type ModelRole = 'model' | 'component' | 'spec';

export interface PresetSummary {
	key: string;
	label: string;
	description?: string;
	source: 'base' | 'library' | 'user' | string;
	tags?: string[];
	/** The user has saved changes to this library or base preset (see `Preset.user_layer`). */
	user_layer?: boolean;
}

/** A hint from discovery that a name in a model file is one letter or word from being recognised. */
interface ModelDiagnostic {
	code: 'entrypoint-misnamed' | 'entrypoint-missing' | 'params-misnamed';
	/** What to do, in a sentence naming the fix. */
	message: string;
	/** The name in the file the hint is about. */
	symbol: string;
}

export interface ModelInfo {
	id: string;
	local_id: string;
	library_id: string;
	library_name: string;
	/** The part this model plays in composition; declared via `__role__`. */
	role?: ModelRole;
	folders: string[];
	folder_labels: string[];
	name: string;
	path: string;
	rel_path: string;
	presets_path?: string;
	/**
	 * Whether the model exposes a parameter schema. `undefined` means the file
	 * has never parsed, so nothing is known yet -- test `=== false` for a plain
	 * script rather than `!parametric`.
	 */
	parametric?: boolean;
	parse_error?: string;
	/** Naming near misses that keep the file from being a parametric model; see `ModelDiagnostic`. */
	diagnostics?: ModelDiagnostic[];
	description: string;
	has_preview?: boolean;
	dir: string;
	/** The model has its own folder (`<name>/<name>.py`) holding a README.md. */
	has_readme?: boolean;
	tags?: string[];
	library_tags?: string[];
	user_tags?: string[];
	presets?: PresetSummary[];
	/** The key of the preset the model opens with; absent for its base preset. */
	preferred_preset?: string;
}

/** The model on screen, as the page reports it for `slidercad-cli show --current`. An empty `model` is none. */
export interface OpenModelReport {
	model: string;
	/** Left out, like the values, while the model loads or when it cannot be read. */
	preset?: string;
	params?: ParamsRecord;
	component_presets?: Record<string, string>;
}

export interface ModelsResponse extends Result {
	libraries: Library[];
	models: ModelInfo[];
	library_errors?: Record<string, string>;
	/** IDs of the libraries with a README.md at their root. */
	libraries_with_readme?: string[];
	/** The folders holding nothing, which no model's path shows. */
	empty_folders?: EmptyFolder[];
}

/** A folder of a library with nothing in it but generated or OS files. */
export interface EmptyFolder {
	library_id: string;
	/** From the library's root, with forward slashes. */
	path: string;
	/** What the Explorer calls each segment of `path`. */
	labels: string[];
}

export interface CreateFolderResponse extends Result {
	/** The new folder, from the library's root with forward slashes. */
	path: string;
}

/** What deleting a folder would take with it. */
export interface FolderContents extends Result {
	path: string;
	/** Nothing but generated or OS files is in it, so it is deleted outright. */
	empty: boolean;
	models: { id: string; name: string }[];
	/** The files that are not models, counted, with the first few named. */
	other_files: { count: number; names: string[] };
	/** It holds a .git. */
	repository: boolean;
	/** Python files elsewhere that import from it. */
	imported_by: { library_id: string; library_name: string; path: string }[];
	/** False when not every file could be read, so `imported_by` may be short. */
	imports_checked: boolean;
	/** The user has presets of their own for a model in it; they are kept. */
	user_presets: boolean;
	/** False in server mode, which deletes empty folders only. */
	trash_available: boolean;
	/** Sent back to delete it: a folder that changed since is not deleted. */
	fingerprint: string;
}

export interface ReadmeResponse {
	/** Rendered and made safe by the server; see internal/readme. */
	html: string;
	/** The headings under `## Parameters`, each naming the parameter it explains. */
	parameters: ReadmeHeading[];
}

export interface ReadmeHeading {
	text: string;
	/** Its element's ID in `html`. */
	id: string;
}

type ParamFieldType = 'bool' | 'int' | 'float' | 'str' | 'enum' | 'group' | 'list';

export type DynamicKey = 'min' | 'max' | 'when' | 'compatible' | 'preset';

export interface DynamicFieldState {
	min?: number;
	max?: number;
	when?: boolean;
	/** Spec presets that do not fit, by key, with the model's reason ('' when it gave none). */
	compatible?: Record<string, string>;
	/** The preset key an Auto spec stands for right now. */
	preset?: string;
	/** Why a function could not be evaluated, by keyword. */
	errors?: Partial<Record<DynamicKey, string>>;
}

export interface DynamicResponse extends Result {
	fields?: Record<string, DynamicFieldState>;
}

export interface ParamField {
	name: string;
	path: string;
	label: string;
	type: ParamFieldType;
	/** Absent on a spec's fields, which have no default: its values live in its presets. */
	default?: unknown;
	group_defaults?: ParamsRecord;
	component_id?: string;
	component_name?: string;
	component_role?: ModelRole;
	component_preset?: string;
	pinned_params?: ParamsRecord;
	/** `group(bind=...)`: each child field this group copies from a path of the level that declares it. */
	bind?: Record<string, string>;
	hidden?: boolean;
	description: string;
	unit?: string;
	nullable?: boolean;
	when?: Record<string, unknown>;
	/** Keywords the model computes from the other values; the static key is then absent. */
	dynamic?: DynamicKey[];
	choices?: string[];
	min?: number;
	max?: number;
	step?: number;
	children?: ParamField[];
	item?: ParamField;
}

export type ParamsRecord = Record<string, unknown>;

export type ParamUpdateMode = 'debounced' | 'immediate' | 'preview';

export type VerificationStatus = 'unverified' | 'unusable' | 'usable' | 'verified';

export interface PresetVerification {
	status: VerificationStatus;
	note?: string;
}

export interface Preset {
	key: string;
	label: string;
	description: string;
	source: 'base' | 'library' | 'user' | string;
	tags?: string[];
	verification?: PresetVerification | null;
	component_presets?: Record<string, string>;
	params: ParamsRecord;
	/**
	 * The user's customizations to this library or base preset, laid over it.
	 * The preset keeps its source; `resolved_params` already includes the changes.
	 */
	user_layer?: { component_presets?: Record<string, string>; params?: ParamsRecord };
	/** Why this preset cannot be applied as saved (e.g. it names a spec preset that no longer exists). */
	error?: string;
	/**
	 * Every value the preset gives, worked out by the server's preset engine (Python's
	 * `slidercad.presets`, the only code that layers presets). Absent only when it would be empty.
	 */
	resolved_params?: ParamsRecord;
}

export interface ComponentPresetBundle {
	defaults: ParamsRecord;
	fields?: ParamField[];
	presets: Preset[];
	presets_error?: string;
}

export interface ModelDetailResponse extends ModelResult {
	model?: ModelInfo;
	fields?: ParamField[];
	defaults?: ParamsRecord;
	presets?: Preset[];
	components?: Record<string, ComponentPresetBundle>;
	preferred_key?: string;
}

interface BBox {
	dx: number;
	dy: number;
	dz: number;
}

export interface RenderResponse extends ModelResult {
	superseded?: boolean;
	cached?: boolean;
	build_time_ms?: number;
	tessellate_time_ms?: number;
	bbox?: BBox | null;
	shapes?: unknown;
	has_preview?: boolean;
	reference_part_ids?: string[];
	preview_warning?: string;
	preview_traceback?: string;
	export_filename?: string;
}

export interface ExportOptions {
	quality?: ExportQuality;
	/** For the `custom` quality only. */
	linear_deflection?: number;
	angular_deflection?: number;
	filename?: string;
}

export interface ExportResult extends ModelResult {
	cancelled?: boolean;
	path?: string;
	size?: number;
	code?: string;
}

export interface ScaffoldRequest {
	mode: 'demo' | 'new';
	target_dir?: string;
	library_id?: string;
	/** The library folder to put a new model in, e.g. `parts/clips`; its root when left out. */
	folder?: string;
	name?: string;
	role?: ModelRole;
}

export interface ScaffoldResponse extends Result {
	target_dir?: string;
	library_id?: string;
	model_id?: string;
	config?: ConfigResponse;
}

export interface PresetsResponse extends Result {
	presets: Preset[];
	components?: Record<string, ComponentPresetBundle>;
	preferred_key?: string;
}

export interface SavePresetResponse extends Result {
	selected_key?: string;
	presets?: Preset[];
	components?: Record<string, ComponentPresetBundle>;
	preset_save_scope?: string;
}

export interface DeletePresetResponse extends Result {
	presets?: Preset[];
	preferred_key?: string;
}

export interface RenamePresetResponse extends Result {
	key?: string;
	presets?: Preset[];
	preferred_key?: string;
}

export interface SetPreferredPresetResponse extends Result {
	preferred_key?: string;
}

export interface SetPresetVerificationResponse extends Result {
	presets?: Preset[];
}

export interface SetModelTagsResponse extends Result {
	tags?: string[];
	library_tags?: string[];
	user_tags?: string[];
}

interface DefaultChange {
	path: string;
	line: number;
	old_literal: string;
	new_literal: string;
}

export interface UnsupportedDefaultChange {
	path: string;
	reason: string;
	reason_code?: string;
	owner_class?: string;
	source_file?: string;
	source_rel_path?: string;
	in_library?: boolean;
}

export interface UpdateDefaultsResponse extends Result {
	rel_path?: string;
	sha256?: string;
	updated?: number;
	changes: DefaultChange[];
	unsupported: UnsupportedDefaultChange[];
}

export interface RenameModelRequest {
	name?: string;
	file_stem?: string;
}

export interface RenameModelResponse extends Result {
	model_id?: string;
}

export type ExportFormat = 'step' | 'stl' | '3mf';

export type StatusState =
	| { kind: 'idle' }
	| {
			kind: 'ok';
			bbox: BBox | null;
			buildTimeMs: number;
			tessellateTimeMs: number;
			cached?: boolean;
			previewWarning?: string;
			previewTraceback?: string;
	  }
	| { kind: 'message'; message: string }
	/** `action` names a failed side action (export, open in editor, ...); a build failure leaves it unset. */
	| { kind: 'error'; error: string; traceback?: string; summary?: string; action?: string };

export type SkillTargetStatus =
	'not_installed' | 'up_to_date' | 'update_available' | 'modified' | 'symlink' | 'missing';

export interface SkillTarget {
	id: string;
	label: string;
	path: string;
	detected: boolean;
	/** True when this agent also loads skills from the shared folder. */
	reads_shared: boolean;
	custom?: boolean;
	status: SkillTargetStatus;
	/** When SliderCAD wrote the copy here, in RFC 3339. */
	installed_at?: string;
	/** For a symlinked agent folder, the tracked custom folder it resolves to. */
	linked_to?: string;
	/** The folder holding the skill, shortened to ~ under the home directory. */
	display_path: string;
}

export interface SkillsStatusResponse {
	targets: SkillTarget[];
	has_updates: boolean;
	embedded_hash: string;
	dismissed_hash?: string;
}

/** A single installed copy. Installs are all-or-nothing, so there is no per-target error. */
interface SkillInstallResult {
	path: string;
}

export interface SkillInstallResponse extends Result {
	results: SkillInstallResult[];
	status: SkillsStatusResponse;
}

export interface SkillInstallCustomResponse extends Result {
	cancelled: boolean;
	action?: 'installed' | 'tracked' | 'modified';
	result?: SkillInstallResult;
	status?: SkillsStatusResponse;
}

/** Stopping to track a custom skill folder, or dismissing the update notice. */
export interface SkillChangeResponse extends Result {
	status: SkillsStatusResponse;
}

/** A library.json `requires` entry no configured library satisfies. */
export interface LibraryMissingRequirement {
	alias: string;
	id: string;
	source: string;
	/** A folder in SliderCAD's workspace that already holds it. */
	existing_path?: string;
}

/** GET /api/libraries/status: one configured library's upstream and update state. */
export interface LibraryStatus {
	id: string;
	/** "github.com/<owner>/<repo>", from the origin or else library.json. */
	source?: string;
	is_git_repo: boolean;
	/** A git checkout's origin remote, credentials removed. */
	git_remote?: string;
	/** A git checkout's branch, or short commit when detached. */
	git_branch?: string;
	/** Tracked, and a plain folder SliderCAD may replace. */
	updatable: boolean;
	/** Read-only with a GitHub source, but not tracked yet. */
	adoptable: boolean;
	/** The full commit SHA the folder was installed or updated at. */
	origin?: { commit: string };
	latest_commit?: string;
	update_available: boolean;
	/** The files differ from what SliderCAD installed. */
	locally_modified: boolean;
	missing_requires: LibraryMissingRequirement[];
	compare_url?: string;
}

export interface LibrariesStatusResponse {
	libraries: LibraryStatus[];
	/** A failed GitHub check; cached answers are still reported. */
	check_error?: string;
}

/** POST /api/libraries/{id}/adopt and /update. */
export interface LibraryChangeResponse extends Result {
	cancelled?: boolean;
	/** Where the replaced folder was kept, when it was. */
	backup_path?: string;
}

/** GET /api/libraries/resolve-source: the commit an install from GitHub would download. */
export interface ResolvedLibrarySource {
	/** "github.com/<owner>/<repo>". */
	source: string;
	/** The latest commit of the default branch: what the user is asked to approve. */
	commit: string;
	commit_date?: string;
}

/**
 * POST /api/libraries/install-source. Either `source` + `commit` (download that
 * exact commit), or `existing_path` with the `source` or `id` its library.json
 * must declare (add a folder already in SliderCAD's workspace).
 */
export interface InstallLibraryRequest {
	source?: string;
	id?: string;
	commit?: string;
	name?: string;
	existing_path?: string;
}

export interface InstallLibraryResponse extends Result {
	/** The library as configured, with the ID the server gave it. */
	library?: Library;
	config?: ConfigResponse;
	statuses?: LibraryStatus[];
}

/** One file in a `readonly-library-changed` event. */
export interface ReadOnlyChangedFile {
	/** Relative to the library root, with forward slashes. */
	path: string;
	change: 'added' | 'modified';
}

/**
 * The `readonly-library-changed` SSE event: files appeared or changed inside a
 * read-only library, which SliderCAD replaces when it updates it.
 */
export interface ReadOnlyLibraryChange {
	library_id: string;
	library_name: string;
	/** Up to the first 50 changed files. */
	files: ReadOnlyChangedFile[];
	/** Every changed file, which may be more than `files` lists. */
	total: number;
}

/** POST /api/libraries/{id}/transfer-files */
export interface TransferFilesRequest {
	/** Model files, relative to the library in the URL. */
	paths: string[];
	to_library_id: string;
	/** Move rather than copy: remove the originals once the copies are complete. */
	delete_source?: boolean;
}

export interface TransferFilesResponse extends Result {
	/** Every file written, presets files included, relative to the destination library. */
	files: string[];
}

/** How a terminal reaches the `slidercad-cli` launcher (`GET /api/cli`). */
export interface CliStatus {
	command: string;
	/** The launcher beside the app; empty when this build has none. */
	path: string;
	/** A terminal finds this launcher by name (on macOS: the /usr/local/bin link exists). */
	on_path: boolean;
	/** macOS only: the Install Command action can make that link. */
	can_install: boolean;
}

/**
 * How far an update status request may go. `auto` is the check made when the
 * app starts: GitHub is asked only when automatic checks are on and the cached
 * answer has expired. `now` is the user's Check for Updates and always asks.
 * Without one the answer comes from the cache alone.
 */
export type UpdateCheck = 'auto' | 'now';

/** GET /api/updates/status: the running build against the latest SliderCAD release. */
export interface AppUpdateStatus {
	/** Without a leading "v"; empty until a release is known. */
	latest_version: string;
	update_available: boolean;
	release_url?: string;
	checked_at?: string;
	/** A development build, which never reports an update. */
	is_dev: boolean;
	/** The user has already seen the notice for `latest_version`. */
	dismissed: boolean;
}

/** daisyUI badge colours. `base` adds none, so the badge takes its surface's colours. */
export type BadgeTone =
	'base' | 'neutral' | 'primary' | 'secondary' | 'accent' | 'info' | 'success' | 'warning' | 'error';
/** daisyUI badge styles. `soft` is SliderCAD's default; `solid` is daisyUI's filled badge. */
export type BadgeVariant = 'soft' | 'solid' | 'outline' | 'ghost' | 'dash';
/** `xs` is daisyUI's badge-xs. `compact` is the tighter badge set inline with a control's own text. */
export type BadgeSize = 'xs' | 'compact';
