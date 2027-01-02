/**
 * The types the page shares. Those of SliderCAD's API are generated from the Go structs
 * (tools/apitypes) and re-exported here; what follows them is the page's own, and the answers Go
 * passes on from the Python worker unread.
 */
import type {
	CancelledResponse,
	Config,
	DynamicKey,
	ExportRequest,
	ExportResponse,
	OkResponse,
	ParamCallout,
	VariableRequest,
	VariableImpact,
	Variable,
} from './apiTypes.gen';
import type { BuildTimings } from './buildTimings';

export type * from './apiTypes.gen';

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
	/** `layout` when an export layout failed on parts that built. */
	stage?: string;
	/** What the model printed. */
	output?: string;
}

/** The answer to work the user can stop. Stopped, it is a `CancelledResponse` with none of the rest. */
export type Stoppable<T> = Partial<T> & OkResponse & Partial<CancelledResponse>;

/** The settings that decide how the app looks. */
export type AppearanceConfig = Pick<Config, 'theme' | 'section_style' | 'theme_colors'>;

export type ParamsRecord = Record<string, unknown>;

export type ParamUpdateMode = 'debounced' | 'immediate' | 'preview';

/** What a model's functions say about one field: the worker's answer to `/dynamic`. */
export interface DynamicFieldState {
	min?: number;
	max?: number;
	when?: boolean;
	/** Spec presets that do not fit, by key, with the model's reason ('' when it gave none). */
	compatible?: Record<string, string>;
	/** The preset key an Auto spec stands for right now. */
	preset?: string;
	/** The note to show right now; absent when the model has none for these values. */
	callout?: ParamCallout;
	/** Why a function could not be evaluated, by keyword. */
	errors?: Partial<Record<DynamicKey, string>>;
}

/** POST /api/models/{id}/dynamic: the worker's answer, passed on as it came. */
export interface DynamicResponse extends Result {
	fields?: Record<string, DynamicFieldState>;
}

interface BBox {
	dx: number;
	dy: number;
	dz: number;
}

/** An array as the worker sends it. */
export interface EncodedBuffer {
	dtype: 'float32' | 'int32' | 'uint32';
	codec: 'b64';
	buffer: string;
}

/** A mesh's vertices, triangles, edges and so on. */
export type MeshBuffers = Record<string, unknown>;

/** A part of a render, as three-cad-viewer takes it, with the key of its mesh. */
export interface RenderedPart {
	id: string;
	name: string;
	/** Stands for the geometry itself: two parts with the same key have the same mesh. */
	mesh?: string;
	/** Left out when the page has the mesh. */
	shape?: MeshBuffers;
	/** Where the mesh goes: its position, and its rotation as a quaternion. */
	loc?: number[][];
	color?: string;
	alpha?: number;
	state?: number[];
}

export interface RenderedShapes {
	id: string;
	name?: string;
	parts?: RenderedPart[];
}

/** What drawing a render took, and how many parts were left as they were. */
export interface DrawResult {
	ms: number;
	kept: number;
	drawn: number;
}

/** What the camera does when a build is drawn: `settle` frames it all again unless the user has moved it. */
export type CameraChange = 'keep' | 'reset' | 'settle';

/** POST /api/models/{id}/render: the worker's answer, passed on as it came. */
export interface RenderResponse extends ModelResult {
	superseded?: boolean;
	cached?: boolean;
	build_time_ms?: number;
	tessellate_time_ms?: number;
	/** How long the request waited for the worker, and how long it took there in all. */
	waited_ms?: number;
	worker_ms?: number;
	/** What the build time is made up of. Absent from a cached answer, as is `reuse`. */
	stages?: { parts_ms: number; reference_ms: number; layout_ms: number };
	reuse?: { components_reused: number; components_built: number; meshes_reused: number; meshes_built: number };
	bbox?: BBox | null;
	shapes?: RenderedShapes;
	has_preview?: boolean;
	/** The reference geometry is slow to build and still to come: ask again without `defer_reference`. */
	reference_pending?: boolean;
	reference_part_ids?: string[];
	preview_warning?: string;
	preview_traceback?: string;
	export_filename?: string;
	/** The names of the separate parts, in the model's order. */
	parts?: string[];
}

/** The formats the page offers to export. */
export type ExportFormat = 'step' | 'stl' | '3mf';

/** How an export is made, beyond its values and format. */
export type ExportOptions = Omit<ExportRequest, 'params' | 'format'>;

/** An export as the page hears of it: to a file in the desktop app, or as the browser's download. */
export type ExportResult = Partial<ExportResponse> & ModelResult & { code?: string };

export type StatusState =
	| { kind: 'idle' }
	| {
			kind: 'ok';
			/** Which values were built. */
			buildKey?: string;
			bbox: BBox | null;
			timings: BuildTimings;
			cached?: boolean;
			/** What the model printed. */
			output?: string;
			previewWarning?: string;
			previewTraceback?: string;
	  }
	| { kind: 'message'; message: string }
	/** The user stopped the build of the values `buildKey`. `output` is what the model had printed. */
	| { kind: 'cancelled'; buildKey: string; output: string }
	/**
	 * `action` names a failed side action (export, open in editor, ...); a build or reload failure leaves it
	 * unset. `buildKey` says which values a failed build was of; a failure to read the model again has none.
	 * `stage` is `layout` when it was the export layout that failed.
	 */
	| {
			kind: 'error';
			error: string;
			traceback?: string;
			summary?: string;
			stage?: string;
			/** The server's word for what went wrong, when it came with one. */
			code?: string;
			/** What the model printed before it failed. */
			output?: string;
			action?: string;
			buildKey?: string;
	  };

/**
 * How far an update status request may go. `auto` is the check made when the
 * app starts: GitHub is asked only when automatic checks are on and the cached
 * answer has expired. `now` is the user's Check for Updates and always asks.
 * Without one the answer comes from the cache alone.
 */
export type UpdateCheck = 'auto' | 'now';

/** daisyUI badge colours. `base` adds none, so the badge takes its surface's colours. */
export type BadgeTone =
	'base' | 'neutral' | 'primary' | 'secondary' | 'accent' | 'info' | 'success' | 'warning' | 'error';
/** daisyUI badge styles. `soft` is SliderCAD's default; `solid` is daisyUI's filled badge. */
export type BadgeVariant = 'soft' | 'solid' | 'outline' | 'ghost' | 'dash';
/** `xs` is daisyUI's badge-xs. `compact` is the tighter badge set inline with a control's own text. */
export type BadgeSize = 'xs' | 'compact';

/** A single edit, including the destination library for a promotion. */
export type VariableEdit = Pick<VariableRequest, 'scope' | 'library_id'> & { name: string } & (
		| ({ action: 'create' | 'update' } & Variable)
		| { action: 'rename'; new_name: string }
		| { action: 'delete' }
		| { action: 'promote' }
	);

export type CreateAndLinkVariable = (path: string, edit: VariableEdit, plan?: string) => Promise<VariableImpact | null>;
