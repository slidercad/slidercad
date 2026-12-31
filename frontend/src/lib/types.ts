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
} from './apiTypes.gen';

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

/** POST /api/models/{id}/render: the worker's answer, passed on as it came. */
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
			buildTimeMs: number;
			tessellateTimeMs: number;
			cached?: boolean;
			previewWarning?: string;
			previewTraceback?: string;
	  }
	| { kind: 'message'; message: string }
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
