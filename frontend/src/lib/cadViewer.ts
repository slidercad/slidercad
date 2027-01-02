import 'three-cad-viewer/css';
import { Display, Viewer } from 'three-cad-viewer';
import type {
	ActiveTab,
	ChangeNotification,
	QuaternionTuple,
	RenderOptions,
	Shapes,
	StudioBackground,
	StudioTextureMapping,
	StudioToneMapping,
	Theme,
	Vector3Tuple,
	ViewerOptions,
	VisibilityState,
	ZebraColorScheme,
	ZebraMappingMode,
	ZebraOptions,
} from 'three-cad-viewer';
import {
	clampReferenceOpacity,
	DEFAULT_REFERENCE_EDGE_OPACITY,
	DEFAULT_SHOW_REFERENCE_EDGES,
} from './referenceDisplay';
import { partSignatures, planPartUpdate } from './partUpdates';
import { followPointer } from './pointerDrag';
import { readStored, writeStored } from './storage';
import { LIGHT_THEMES } from './themes';
import type { CameraChange, DrawResult, RenderedPart, RenderedShapes } from './types';
import { updateParts } from './viewerParts';
import { parsePickedComponentPath, type PickedTarget } from './viewportSelection';

const VIEWER_PREFS_STORAGE_KEY = 'slidercad-viewer-prefs';

export interface ViewerDisplayPrefs {
	axes: boolean;
	axes0: boolean;
	grid: [boolean, boolean, boolean];
	centerGrid: boolean;
	ortho: boolean;
	transparent: boolean;
	blackEdges: boolean;
	ambientIntensity: number;
	directIntensity: number;
	metalness: number;
	roughness: number;
	edgeColor: number;
	defaultOpacity: number;
	zebraCount: number;
	zebraOpacity: number;
	zebraDirection: number;
	zebraColorScheme: ZebraColorScheme;
	zebraMappingMode: ZebraMappingMode;
	studioEnvIntensity: number;
	studioBackground: StudioBackground;
	studioToneMapping: StudioToneMapping;
	studioExposure: number;
	studioTextureMapping: StudioTextureMapping;
	studioEnvRotation: number;
	studioShadowIntensity: number;
	studioShadowSoftness: number;
	studioAOIntensity: number;
	showReference: boolean;
	showReferenceEdges: boolean;
	referenceEdgeOpacity: number;
	toolsPanelOpen: boolean;
	infoPanelOpen: boolean;
}

/** `shapes` with its reference parts as the user wants to see them. */
function applyReferenceDisplayToShapes(
	shapes: RenderedShapes,
	referencePartIds: string[],
	opacityOverrides: Record<string, number>,
	showReference: boolean,
	showReferenceEdges: boolean,
): RenderedShapes {
	const references = new Set(referencePartIds);
	const state: VisibilityState = showReference ? [1, showReferenceEdges ? 1 : 0] : [0, 0];
	const display = (part: RenderedPart): RenderedPart => {
		if (!references.has(part.id)) return { ...part };
		// Without an override, the part keeps the opacity its model gave it.
		const alpha = opacityOverrides[part.id] ?? part.alpha;
		return { ...part, state, ...(alpha === undefined ? {} : { alpha }) };
	};
	// The viewer keeps these objects and changes them, so it gets its own.
	return { ...shapes, parts: shapes.parts?.map(display) };
}

const DEFAULT_DISPLAY_PREFS: ViewerDisplayPrefs = {
	axes: true,
	axes0: true,
	grid: [true, false, false],
	centerGrid: true,
	ortho: true,
	transparent: false,
	blackEdges: false,
	ambientIntensity: 1.0,
	directIntensity: 1.1,
	metalness: 0.3,
	roughness: 0.65,
	edgeColor: 0x555555,
	defaultOpacity: 0.5,
	zebraCount: 9,
	zebraOpacity: 1.0,
	zebraDirection: 0,
	zebraColorScheme: 'blackwhite',
	zebraMappingMode: 'reflection',
	studioEnvIntensity: 0.5,
	studioBackground: 'environment',
	studioToneMapping: 'neutral',
	studioExposure: 1.0,
	studioTextureMapping: 'triplanar',
	studioEnvRotation: 0,
	studioShadowIntensity: 0,
	studioShadowSoftness: 0.3,
	studioAOIntensity: 0,
	showReference: true,
	showReferenceEdges: DEFAULT_SHOW_REFERENCE_EDGES,
	referenceEdgeOpacity: DEFAULT_REFERENCE_EDGE_OPACITY,
	toolsPanelOpen: false,
	infoPanelOpen: false,
};

const VALID_ZEBRA_SCHEMES = new Set<ZebraColorScheme>(['blackwhite', 'colorful', 'grayscale']);
const VALID_ZEBRA_MODES = new Set<ZebraMappingMode>(['reflection', 'normal']);
const VALID_STUDIO_BG = new Set<StudioBackground>([
	'grey',
	'darkgrey',
	'white',
	'gradient',
	'gradient-dark',
	'environment',
	'transparent',
]);
const VALID_TONE_MAPPING = new Set<StudioToneMapping>(['neutral', 'ACES', 'none']);
const VALID_TEX_MAPPING = new Set<StudioTextureMapping>(['triplanar', 'parametric']);

function loadDisplayPrefs(): ViewerDisplayPrefs {
	const prefs: ViewerDisplayPrefs = {
		...DEFAULT_DISPLAY_PREFS,
		grid: [...DEFAULT_DISPLAY_PREFS.grid],
	};
	try {
		const raw = readStored(VIEWER_PREFS_STORAGE_KEY);
		if (!raw) return prefs;
		const parsed: unknown = JSON.parse(raw);
		if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed)) return prefs;
		const obj = parsed as Record<string, unknown>;

		if (typeof obj.axes === 'boolean') prefs.axes = obj.axes;
		if (typeof obj.axes0 === 'boolean') prefs.axes0 = obj.axes0;
		if (Array.isArray(obj.grid) && obj.grid.length === 3 && obj.grid.every((v) => typeof v === 'boolean')) {
			prefs.grid = [obj.grid[0], obj.grid[1], obj.grid[2]];
		}
		if (typeof obj.centerGrid === 'boolean') prefs.centerGrid = obj.centerGrid;
		if (typeof obj.ortho === 'boolean') prefs.ortho = obj.ortho;
		if (typeof obj.transparent === 'boolean') prefs.transparent = obj.transparent;
		if (typeof obj.blackEdges === 'boolean') prefs.blackEdges = obj.blackEdges;

		const numKeys = [
			'ambientIntensity',
			'directIntensity',
			'metalness',
			'roughness',
			'edgeColor',
			'defaultOpacity',
			'zebraCount',
			'zebraOpacity',
			'zebraDirection',
			'studioEnvIntensity',
			'studioExposure',
			'studioEnvRotation',
			'studioShadowIntensity',
			'studioShadowSoftness',
			'studioAOIntensity',
		] as const;
		for (const k of numKeys) {
			if (typeof obj[k] === 'number' && Number.isFinite(obj[k])) {
				prefs[k] = obj[k];
			}
		}

		if (
			typeof obj.zebraColorScheme === 'string'
			&& VALID_ZEBRA_SCHEMES.has(obj.zebraColorScheme as ZebraColorScheme)
		) {
			prefs.zebraColorScheme = obj.zebraColorScheme as ZebraColorScheme;
		}
		if (
			typeof obj.zebraMappingMode === 'string'
			&& VALID_ZEBRA_MODES.has(obj.zebraMappingMode as ZebraMappingMode)
		) {
			prefs.zebraMappingMode = obj.zebraMappingMode as ZebraMappingMode;
		}
		if (typeof obj.studioBackground === 'string' && VALID_STUDIO_BG.has(obj.studioBackground as StudioBackground)) {
			prefs.studioBackground = obj.studioBackground as StudioBackground;
		}
		if (
			typeof obj.studioToneMapping === 'string'
			&& VALID_TONE_MAPPING.has(obj.studioToneMapping as StudioToneMapping)
		) {
			prefs.studioToneMapping = obj.studioToneMapping as StudioToneMapping;
		}
		if (
			typeof obj.studioTextureMapping === 'string'
			&& VALID_TEX_MAPPING.has(obj.studioTextureMapping as StudioTextureMapping)
		) {
			prefs.studioTextureMapping = obj.studioTextureMapping as StudioTextureMapping;
		}
		if (typeof obj.showReference === 'boolean') {
			prefs.showReference = obj.showReference;
		}
		if (typeof obj.showReferenceEdges === 'boolean') {
			prefs.showReferenceEdges = obj.showReferenceEdges;
		}
		if (typeof obj.referenceEdgeOpacity === 'number' && Number.isFinite(obj.referenceEdgeOpacity)) {
			prefs.referenceEdgeOpacity = clampReferenceOpacity(obj.referenceEdgeOpacity);
		}
		if (typeof obj.toolsPanelOpen === 'boolean') prefs.toolsPanelOpen = obj.toolsPanelOpen;
		if (typeof obj.infoPanelOpen === 'boolean') prefs.infoPanelOpen = obj.infoPanelOpen;
	} catch {
		// ignore storage errors
	}
	return prefs;
}

const NOTIFICATION_TO_PREF_KEY: Record<string, keyof ViewerDisplayPrefs> = {
	axes: 'axes',
	axes0: 'axes0',
	grid: 'grid',
	center_grid: 'centerGrid',
	ortho: 'ortho',
	transparent: 'transparent',
	black_edges: 'blackEdges',
	ambient_intensity: 'ambientIntensity',
	direct_intensity: 'directIntensity',
	metalness: 'metalness',
	roughness: 'roughness',
	default_edgecolor: 'edgeColor',
	default_opacity: 'defaultOpacity',
	zebra_count: 'zebraCount',
	zebra_opacity: 'zebraOpacity',
	zebra_direction: 'zebraDirection',
	zebra_color_scheme: 'zebraColorScheme',
	zebra_mapping_mode: 'zebraMappingMode',
	studio_env_intensity: 'studioEnvIntensity',
	studio_background: 'studioBackground',
	studio_tone_mapping: 'studioToneMapping',
	studio_exposure: 'studioExposure',
	studio_texture_mapping: 'studioTextureMapping',
	studio_env_rotation: 'studioEnvRotation',
	studio_shadow_intensity: 'studioShadowIntensity',
	studio_shadow_softness: 'studioShadowSoftness',
	studio_ao_intensity: 'studioAOIntensity',
};

function toVec3(val: unknown): Vector3Tuple | null {
	if (Array.isArray(val) && val.length === 3 && val.every((n) => typeof n === 'number' && Number.isFinite(n))) {
		return [val[0], val[1], val[2]];
	}
	return null;
}

function toQuat(val: unknown): QuaternionTuple | null {
	if (Array.isArray(val) && val.length === 4 && val.every((n) => typeof n === 'number' && Number.isFinite(n))) {
		return [val[0], val[1], val[2], val[3]];
	}
	return null;
}

export interface CadViewportCallbacks {
	onContextLost?: () => void;
	onContextRestored?: () => void;
	onUserChange?: (change: ChangeNotification) => void;
	onSelectionChange?: (picked: PickedTarget | null) => void;
}

interface PickableComponentLike {
	readonly backendId: string;
	readonly topo: string;
	readonly fromSolid: boolean;
	readonly info?: { readonly id: number; readonly path: string; readonly topo: string };
}

interface PickingControllerLike {
	pickUnderCursor?: () => { id: number; info: { id: number; path: string; topo: string } } | null;
}

interface HighlightLike {
	setSelected(id: number, flag: boolean): void;
}

const CLICK_DRAG_THRESHOLD_PX = 4;
const CAMERA_MOVE_EPSILON = 1e-6;

export class CadViewportController {
	private container: HTMLElement;
	private display: Display | null = null;
	private viewer: Viewer | null = null;
	private hasRendered = false;
	private lastModelId: string | null = null;
	/** The parts on screen by ID, with what they look like. */
	private shownParts = new Map<string, string>();
	/** Where the last build that framed everything left the camera. */
	private framedCamera = '';
	private theme: Theme = 'dark';
	private treeWidth = 280;
	private detachTreeResize: (() => void) | null = null;
	private infoHeaderEl: Element | null = null;
	private resizeObserver: ResizeObserver | null = null;
	private rafId: number | null = null;
	private prefs: ViewerDisplayPrefs = loadDisplayPrefs();
	private prefsSaveTimer: ReturnType<typeof setTimeout> | null = null;
	private suppressPrefsNotify = false;
	private contextLost = false;
	/** The WebGL context came back empty, so parts that did not change have to be drawn again too. */
	private contextIsNew = false;
	private canvasEl: Element | null = null;
	private callbacks?: CadViewportCallbacks;
	private directSelectedId: number | null = null;
	private directSelectedTarget: PickedTarget | null = null;
	private pointerDownInfo: { x: number; y: number; camPos: Vector3Tuple | null } | null = null;
	private keyDownAttached = false;

	constructor(container: HTMLElement, initialDaisyTheme = 'dark', callbacks?: CadViewportCallbacks) {
		this.container = container;
		this.callbacks = callbacks;
		this.theme = LIGHT_THEMES.has(initialDaisyTheme || 'dark') ? 'light' : 'dark';
		this.container.setAttribute('data-theme', this.theme);
		this.initResizeObserver();
	}

	private onContextLost = (evt: Event): void => {
		evt.preventDefault();
		this.contextLost = true;
		this.callbacks?.onContextLost?.();
	};

	private onContextRestored = (): void => {
		this.contextLost = false;
		this.contextIsNew = true;
		this.callbacks?.onContextRestored?.();
	};

	private isStudioActive(): boolean {
		return Boolean(this.viewer?.studioActive);
	}

	private getHighlight(): HighlightLike | null {
		if (!this.viewer || !this.hasRendered) return null;
		try {
			return this.viewer.rendered?.nestedGroup?.highlight ?? null;
		} catch {
			return null;
		}
	}

	private getCameraPosition(): Vector3Tuple | null {
		if (!this.viewer || !this.hasRendered) return null;
		try {
			return toVec3(this.viewer.getCameraLocationSettings().position);
		} catch {
			return null;
		}
	}

	private resolvePickedUnderCursor(): { componentId: number; path: string; topo: string; fromSolid: boolean } | null {
		if (!this.viewer || !this.hasRendered) return null;
		const hovered = this.viewer.lastObject as unknown as PickableComponentLike | null;
		if (hovered?.info) {
			return {
				componentId: hovered.info.id,
				path: hovered.info.path || hovered.backendId,
				topo: hovered.topo,
				fromSolid: hovered.fromSolid,
			};
		}
		const pc = this.viewer.pickingController as unknown as PickingControllerLike | undefined;
		const hit = pc?.pickUnderCursor?.();
		if (hit?.info) {
			return {
				componentId: hit.id,
				path: hit.info.path,
				topo: hit.info.topo,
				fromSolid: false,
			};
		}
		return null;
	}

	private resetDirectSelectionHighlight(): void {
		if (this.directSelectedId !== null) {
			this.getHighlight()?.setSelected(this.directSelectedId, false);
			this.directSelectedId = null;
		}
		this.directSelectedTarget = null;
		this.pointerDownInfo = null;
	}

	private clearToolSelectionHighlight(): boolean {
		const selectObj = this.viewer?.cadTools?.selectObject;
		if (!selectObj || selectObj.selectedShapes.length === 0) return false;
		for (const shape of selectObj.selectedShapes) shape.clearHighlights();
		selectObj.selectedShapes = [];
		return true;
	}

	private onCanvasPointerDown = (evt: Event): void => {
		const e = evt as PointerEvent;
		this.pointerDownInfo = null;
		if (!this.viewer || !this.hasRendered || this.isStudioActive()) return;
		if (this.viewer.state?.get('activeTool')) return;
		if (e.button !== 0 || e.ctrlKey || e.metaKey || e.altKey || e.shiftKey) return;
		this.pointerDownInfo = { x: e.clientX, y: e.clientY, camPos: this.getCameraPosition() };
	};

	private onCanvasPointerUp = (evt: Event): void => {
		const e = evt as PointerEvent;
		const down = this.pointerDownInfo;
		this.pointerDownInfo = null;
		if (!down || !this.viewer || !this.hasRendered || this.isStudioActive()) return;
		if (this.viewer.state?.get('activeTool')) return;
		if (e.button !== 0 || e.ctrlKey || e.metaKey || e.altKey || e.shiftKey) return;
		if (Math.hypot(e.clientX - down.x, e.clientY - down.y) > CLICK_DRAG_THRESHOLD_PX) return;

		const upCam = this.getCameraPosition();
		if (down.camPos && upCam) {
			const moved = Math.hypot(upCam[0] - down.camPos[0], upCam[1] - down.camPos[1], upCam[2] - down.camPos[2]);
			if (moved >= CAMERA_MOVE_EPSILON) return;
		}

		const picked = this.resolvePickedUnderCursor();
		if (!picked) {
			if (this.directSelectedId !== null) this.clearViewportSelection();
			return;
		}

		const target = parsePickedComponentPath(picked.path, picked.topo, picked.fromSolid);
		if (!target) return;

		if (this.directSelectedId === picked.componentId) {
			this.clearViewportSelection();
			return;
		}

		const highlight = this.getHighlight();
		if (this.directSelectedId !== null) {
			highlight?.setSelected(this.directSelectedId, false);
		}
		highlight?.setSelected(picked.componentId, true);
		this.directSelectedId = picked.componentId;
		this.directSelectedTarget = target;
		this.viewer.update(true, false);
		this.callbacks?.onSelectionChange?.(target);
	};

	private onCanvasDblClick = (): void => {
		if (this.directSelectedId !== null) {
			this.clearViewportSelection();
		}
	};

	private onWindowKeyDown = (e: KeyboardEvent): void => {
		if (e.key !== 'Escape') return;
		const hasToolSelection = (this.viewer?.cadTools?.selectObject?.selectedShapes.length ?? 0) > 0;
		if (this.directSelectedId === null && !hasToolSelection) return;
		if (document.querySelector('dialog[open]')) return;
		const active = document.activeElement;
		if (
			active instanceof HTMLInputElement
			|| active instanceof HTMLTextAreaElement
			|| active instanceof HTMLSelectElement
			|| (active instanceof HTMLElement && active.isContentEditable)
		) {
			return;
		}
		this.clearViewportSelection();
	};

	private syncSelectToolSelection(): void {
		const selectObj = this.viewer?.cadTools?.selectObject;
		if (!selectObj) return;
		const shapes = selectObj.selectedShapes;
		let latestIdx = -1;
		let latestTarget: PickedTarget | null = null;
		for (let i = shapes.length - 1; i >= 0; i--) {
			const shape = shapes[i] as unknown as PickableComponentLike;
			const target = parsePickedComponentPath(shape.info?.path ?? shape.backendId, shape.topo, shape.fromSolid);
			if (target) {
				latestIdx = i;
				latestTarget = target;
				break;
			}
		}
		if (latestTarget && shapes.length > 1) {
			const kept = shapes[latestIdx];
			for (let i = 0; i < shapes.length; i++) {
				if (i !== latestIdx) shapes[i].clearHighlights();
			}
			selectObj.selectedShapes = [kept];
			this.viewer?.update(true, false);
		}
		this.callbacks?.onSelectionChange?.(latestTarget);
	}

	/** Clears any active direct or Select-tool highlight and notifies `onSelectionChange(null)`. */
	clearViewportSelection(): void {
		const hadDirect = this.directSelectedId !== null || this.directSelectedTarget !== null;
		this.resetDirectSelectionHighlight();
		const hadTool = this.clearToolSelectionHighlight();
		if (hadDirect || hadTool) {
			this.viewer?.update(true, false);
			this.callbacks?.onSelectionChange?.(null);
		}
	}

	private attachCanvasListeners(): void {
		if (!this.viewer || typeof this.viewer.getCanvas !== 'function') return;
		const canvas = this.viewer.getCanvas();
		if (!canvas) return;
		this.detachCanvasListeners();
		this.canvasEl = canvas;
		canvas.addEventListener('webglcontextlost', this.onContextLost);
		canvas.addEventListener('webglcontextrestored', this.onContextRestored);
		canvas.addEventListener('pointerdown', this.onCanvasPointerDown);
		canvas.addEventListener('pointerup', this.onCanvasPointerUp);
		canvas.addEventListener('dblclick', this.onCanvasDblClick);
	}

	private detachCanvasListeners(): void {
		if (!this.canvasEl) return;
		this.canvasEl.removeEventListener('webglcontextlost', this.onContextLost);
		this.canvasEl.removeEventListener('webglcontextrestored', this.onContextRestored);
		this.canvasEl.removeEventListener('pointerdown', this.onCanvasPointerDown);
		this.canvasEl.removeEventListener('pointerup', this.onCanvasPointerUp);
		this.canvasEl.removeEventListener('dblclick', this.onCanvasDblClick);
		this.canvasEl = null;
	}

	private scheduleSavePrefs(): void {
		if (this.prefsSaveTimer) clearTimeout(this.prefsSaveTimer);
		this.prefsSaveTimer = setTimeout(() => {
			this.prefsSaveTimer = null;
			this.flushSavePrefs();
		}, 150);
	}

	private flushSavePrefs(): void {
		writeStored(VIEWER_PREFS_STORAGE_KEY, JSON.stringify(this.prefs));
	}

	private handleViewerNotify(change: ChangeNotification): void {
		if (this.suppressPrefsNotify) return;
		let changed = false;
		for (const [notifyKey, entry] of Object.entries(change)) {
			if (!entry || entry.new === undefined) continue;
			// Never persist external HDRI environments or 4K map flags
			if (notifyKey === 'studio_environment' || notifyKey === 'studio_4k_env_maps') continue;
			const prefKey = NOTIFICATION_TO_PREF_KEY[notifyKey];
			if (!prefKey) continue;
			if (prefKey === 'grid') {
				const g = entry.new;
				if (Array.isArray(g) && g.length === 3 && g.every((v) => typeof v === 'boolean')) {
					this.prefs.grid = [g[0], g[1], g[2]];
					changed = true;
				}
			} else {
				(this.prefs as unknown as Record<string, unknown>)[prefKey] = entry.new;
				changed = true;
			}
		}
		if (changed) {
			this.scheduleSavePrefs();
		}
		if ('activeTool' in change) {
			if (this.directSelectedId !== null || this.directSelectedTarget !== null) {
				this.resetDirectSelectionHighlight();
				this.viewer?.update(true, false);
			}
			this.callbacks?.onSelectionChange?.(null);
		}
		if ('selected' in change && this.viewer?.cadTools?.selectObject?.contextEnabled) {
			this.syncSelectToolSelection();
		}
		this.callbacks?.onUserChange?.(change);
	}

	private blockExternalEnvironments(): void {
		if (!this.viewer) return;
		const envMgr = (
			this.viewer as unknown as {
				envManager?: {
					_presetUrls?: Record<string, string>;
					_resolveUrl?: (name: string) => string | null;
					_load?: (name: string, renderer: unknown) => Promise<unknown>;
					_loadRoomEnvironment?: (name: string, renderer: unknown) => Promise<unknown>;
					_currentTexture?: unknown;
					setUse4kEnvMaps?: (use4k: boolean) => Promise<unknown>;
					isPreset?: (name: string) => boolean;
				};
			}
		).envManager;

		if (envMgr) {
			envMgr._presetUrls = {};
			envMgr._resolveUrl = () => null;
			envMgr._load = async (_name: string, renderer: unknown) => {
				if (typeof envMgr._loadRoomEnvironment === 'function') {
					return envMgr._loadRoomEnvironment('studio', renderer);
				}
				return null;
			};
			envMgr.setUse4kEnvMaps = async () => envMgr._currentTexture ?? null;
			envMgr.isPreset = () => false;
		}

		const envSelect = this.container.querySelector('.tcv_studio_environment');
		if (envSelect) {
			for (const opt of Array.from(envSelect.querySelectorAll('option'))) {
				if (opt.value !== 'studio') {
					opt.remove();
				}
			}
			for (const group of Array.from(envSelect.querySelectorAll('optgroup'))) {
				if (group.querySelectorAll('option').length === 0) {
					group.remove();
				}
			}
		}

		const row4k = this.container.querySelector('.tcv_studio_4k_row') as HTMLElement | null;
		if (row4k) {
			row4k.style.display = 'none';
		}
	}

	private getDimensions(): { cadWidth: number; height: number; treeWidth: number } {
		const rect = this.container.getBoundingClientRect();
		const width = Math.max(240, Math.floor(rect.width));
		const height = Math.max(200, Math.floor(rect.height));
		const toolbarEl = (this.display as unknown as { cadTool?: { container?: HTMLElement } })?.cadTool?.container;
		const toolbarH = toolbarEl && toolbarEl.offsetHeight > 0 ? toolbarEl.offsetHeight : 36;
		const cadWidth = Math.max(200, width - 2);
		const cadHeight = Math.max(160, height - toolbarH - 6);
		return {
			cadWidth,
			height: cadHeight,
			treeWidth: Math.min(this.treeWidth, Math.max(200, Math.floor(cadWidth * 0.6))),
		};
	}

	private attachTreeResizeHandle(): void {
		const treeEl = this.container.querySelector('.tcv_cad_tree') as HTMLElement | null;
		if (!treeEl || treeEl.querySelector('.tcv_tree_resize_handle')) return;

		const handle = document.createElement('div');
		handle.className = 'tcv_tree_resize_handle';
		handle.setAttribute('role', 'separator');
		handle.setAttribute('aria-orientation', 'vertical');
		handle.setAttribute('aria-label', 'Resize tools panel');
		treeEl.appendChild(handle);

		let cancelDrag: (() => void) | undefined;

		const onPointerDown = (e: PointerEvent) => {
			e.preventDefault();
			e.stopPropagation();
			cancelDrag?.();

			const startX = e.clientX;
			const startWidth = this.viewer?.treeWidth ?? this.treeWidth;
			handle.classList.add('dragging');

			cancelDrag = followPointer(
				e,
				(ev) => {
					const { cadWidth } = this.getDimensions();
					const maxWidth = Math.max(220, Math.floor(cadWidth * 0.6));
					this.treeWidth = Math.max(200, Math.min(maxWidth, Math.round(startWidth + (ev.clientX - startX))));
					this.syncSize();
				},
				() => handle.classList.remove('dragging'),
			);
		};

		handle.addEventListener('pointerdown', onPointerDown);
		this.detachTreeResize = () => {
			cancelDrag?.();
			handle.removeEventListener('pointerdown', onPointerDown);
			handle.remove();
		};
	}

	/** Saves which panels are open whenever the user opens or closes one. */
	private trackPanelToggles(display: Display): void {
		const originalShowToolsPanel = display.showToolsPanel;
		display.showToolsPanel = (open) => {
			originalShowToolsPanel(open);
			this.savePanelPref('toolsPanelOpen', open);
		};
		const originalShowInfo = display.showInfo;
		display.showInfo = (open) => {
			originalShowInfo(open);
			this.savePanelPref('infoPanelOpen', open);
		};
	}

	private savePanelPref(key: 'toolsPanelOpen' | 'infoPanelOpen', open: boolean): void {
		if (this.suppressPrefsNotify || this.prefs[key] === open) return;
		this.prefs[key] = open;
		this.scheduleSavePrefs();
	}

	/** Puts both panels back as the user left them: every viewer.render() opens Tools and closes Info. */
	private applyPanelStates(): void {
		if (!this.viewer) return;
		const wasSuppressed = this.suppressPrefsNotify;
		this.suppressPrefsNotify = true;
		try {
			this.viewer.showToolsPanel(this.prefs.toolsPanelOpen);
			this.viewer.showInfoPanel(this.prefs.infoPanelOpen);
		} finally {
			this.suppressPrefsNotify = wasSuppressed;
		}
	}

	/** three-cad-viewer toggles Info only from its arrow; this covers the rest of the header. */
	private onInfoHeaderClick = (evt: Event): void => {
		if (evt.target instanceof Element && evt.target.closest('.tcv_toggle_info')) return;
		this.display?.toggleInfo();
	};

	private attachInfoHeaderListener(): void {
		this.infoHeaderEl = this.container.querySelector('.tcv_toggle_info_wrapper');
		this.infoHeaderEl?.addEventListener('click', this.onInfoHeaderClick);
	}

	private detachInfoHeaderListener(): void {
		this.infoHeaderEl?.removeEventListener('click', this.onInfoHeaderClick);
		this.infoHeaderEl = null;
	}

	private syncSize(): void {
		if (!this.viewer || !this.display) return;
		const { cadWidth, height, treeWidth } = this.getDimensions();
		if (!this.hasRendered) {
			// resizeCadView needs a drawn model, but the toolbar is on screen without one.
			this.display.setSizes({ cadWidth, height, treeWidth, glass: true, tools: true });
			this.display.updateToolbarCollapse(cadWidth);
			return;
		}
		if (this.viewer.cadWidth === cadWidth && this.viewer.height === height && this.viewer.treeWidth === treeWidth) {
			return;
		}
		const wasSuppressed = this.suppressPrefsNotify;
		this.suppressPrefsNotify = true;
		try {
			this.viewer.resizeCadView(cadWidth, treeWidth, height, true);
		} catch (err) {
			console.warn('resizeCadView warning:', err);
		} finally {
			this.suppressPrefsNotify = wasSuppressed;
		}
		if (
			this.display.tools_shown !== this.prefs.toolsPanelOpen
			|| this.display.info_shown !== this.prefs.infoPanelOpen
		) {
			this.applyPanelStates();
		}
	}

	private ensureInitialized(): void {
		if (this.viewer) return;
		const { cadWidth, height, treeWidth } = this.getDimensions();

		const displayOptions = {
			cadWidth,
			height,
			treeWidth,
			theme: this.theme,
			glass: true,
			tools: true,
			pinning: false,
			measureTools: true,
			selectTool: true,
			explodeTool: true,
			zebraTool: true,
			studioTool: true,
			zscaleTool: false,
			externalMeasurementBackend: false,
		};

		this.display = new Display(this.container, displayOptions);
		// three-cad-viewer's Display.setTheme() writes data-theme="light"|"dark" to
		// document.body (including on every viewer.render()), which shadows the active
		// daisyUI theme on <html>. Keep #cad-viewer-root on light|dark and clear the
		// body override so <html> remains the single source of truth for the app theme.
		const originalSetTheme = this.display.setTheme.bind(this.display);
		this.display.setTheme = (theme) => {
			try {
				return originalSetTheme(theme);
			} finally {
				document.body.removeAttribute('data-theme');
			}
		};
		this.trackPanelToggles(this.display);
		this.viewer = new Viewer(this.display, displayOptions, (change) => this.handleViewerNotify(change));
		this.blockExternalEnvironments();
		this.attachCanvasListeners();
		this.attachTreeResizeHandle();
		this.attachInfoHeaderListener();
		if (!this.keyDownAttached) {
			window.addEventListener('keydown', this.onWindowKeyDown);
			this.keyDownAttached = true;
		}
		this.applyPanelStates();
		document.body.removeAttribute('data-theme');
	}

	private initResizeObserver(): void {
		this.resizeObserver = new ResizeObserver(() => {
			if (!this.viewer) return;
			if (this.rafId !== null) cancelAnimationFrame(this.rafId);
			this.rafId = requestAnimationFrame(() => {
				this.rafId = null;
				this.syncSize();
			});
		});
		this.resizeObserver.observe(this.container);
	}

	setTheme(daisyTheme: string): void {
		const mode: Theme = LIGHT_THEMES.has(daisyTheme || 'dark') ? 'light' : 'dark';
		this.theme = mode;
		if (this.viewer && this.hasRendered) {
			try {
				this.viewer.setTheme(mode);
			} catch (err) {
				console.warn('setTheme warning:', err);
			}
		}
		this.container.setAttribute('data-theme', mode);
		document.body.removeAttribute('data-theme');
	}

	getShowReference(): boolean {
		return this.prefs.showReference;
	}

	getShowReferenceEdges(): boolean {
		return this.prefs.showReferenceEdges;
	}

	getReferenceEdgeOpacity(): number {
		return this.prefs.referenceEdgeOpacity;
	}

	private applyReferenceStates(ids: string[]): void {
		if (!this.viewer || !this.hasRendered || ids.length === 0) return;
		try {
			const current = this.viewer.getStates();
			const next: Record<string, VisibilityState> = {};
			const stateVal: VisibilityState = this.prefs.showReference
				? [1, this.prefs.showReferenceEdges ? 1 : 0]
				: [0, 0];
			for (const id of ids) {
				if (id in current) {
					next[id] = stateVal;
				}
			}
			if (Object.keys(next).length > 0) {
				this.viewer.setStates(next);
			}
		} catch (err) {
			console.warn('applyReferenceStates warning:', err);
		}
	}

	private applyReferenceEdgeOpacity(ids: string[]): void {
		if (!this.viewer || !this.hasRendered || ids.length === 0) return;
		try {
			const viewerAny = this.viewer as unknown as {
				rendered?: {
					nestedGroup?: {
						groups?: Record<
							string,
							{
								edgeMaterial?: {
									opacity: number;
									transparent: boolean;
									depthWrite: boolean;
									needsUpdate: boolean;
								} | null;
							}
						>;
					};
				};
				update?: (updateMarker?: boolean) => void;
				updateMarker?: boolean;
			};
			const groups = viewerAny.rendered?.nestedGroup?.groups;
			if (!groups) return;
			const edgeAlpha = this.prefs.referenceEdgeOpacity;
			let updated = false;
			for (const id of ids) {
				const mat = groups[id]?.edgeMaterial;
				if (mat) {
					mat.transparent = true;
					mat.opacity = edgeAlpha;
					mat.depthWrite = edgeAlpha >= 1.0;
					mat.needsUpdate = true;
					updated = true;
				}
			}
			if (updated) {
				viewerAny.update?.(viewerAny.updateMarker);
			}
		} catch (err) {
			console.warn('applyReferenceEdgeOpacity warning:', err);
		}
	}

	setReferenceVisibility(ids: string[], visible: boolean): void {
		this.prefs.showReference = visible;
		this.scheduleSavePrefs();
		this.applyReferenceStates(ids);
		if (visible && this.prefs.showReferenceEdges) {
			this.applyReferenceEdgeOpacity(ids);
		}
	}

	setReferenceEdges(ids: string[], showEdges: boolean): void {
		this.prefs.showReferenceEdges = showEdges;
		this.scheduleSavePrefs();
		if (this.prefs.showReference) {
			this.applyReferenceStates(ids);
			if (showEdges) {
				this.applyReferenceEdgeOpacity(ids);
			}
		}
	}

	setReferenceEdgeOpacity(ids: string[], opacity: number): void {
		const clamped = clampReferenceOpacity(opacity);
		this.prefs.referenceEdgeOpacity = clamped;
		this.scheduleSavePrefs();
		this.applyReferenceEdgeOpacity(ids);
	}

	/** Changes the opacity of reference parts already on screen, by part ID. */
	setReferenceOpacities(opacities: Record<string, number>): void {
		if (!this.viewer || !this.hasRendered) return;
		try {
			const viewerAny = this.viewer as unknown as {
				rendered?: {
					nestedGroup?: {
						groups?: Record<
							string,
							{
								alpha?: number;
								transparent?: boolean;
								setTransparent?: (flag: boolean) => void;
							}
						>;
					};
				};
				update?: (updateMarker?: boolean) => void;
				updateMarker?: boolean;
			};
			const groups = viewerAny.rendered?.nestedGroup?.groups;
			if (!groups) return;
			const isTransparent = Boolean(this.viewer.state?.get('transparent'));
			let updated = false;
			for (const [id, opacity] of Object.entries(opacities)) {
				const obj = groups[id];
				if (obj && typeof obj.setTransparent === 'function') {
					obj.alpha = opacity;
					obj.setTransparent(isTransparent);
					updated = true;
				}
			}
			if (updated) {
				viewerAny.update?.(viewerAny.updateMarker);
			}
		} catch (err) {
			console.warn('setReferenceOpacities warning:', err);
		}
	}

	/**
	 * Shows a build. Of the same model, only the parts that changed are drawn, unless the view has to fit
	 * itself to them.
	 */
	renderShapes(
		modelId: string,
		shapes: RenderedShapes,
		camera: CameraChange = 'keep',
		referencePartIds: string[] = [],
		referenceOpacityOverrides: Record<string, number> = {},
	): DrawResult {
		const start = performance.now();
		this.ensureInitialized();
		this.resetDirectSelectionHighlight();
		this.clearToolSelectionHighlight();
		const count = shapes.parts?.length ?? 0;
		const next = partSignatures(shapes, referencePartIds);
		const sameModel = this.hasRendered && this.lastModelId === modelId && !this.contextLost;
		const isFramed = this.cameraPlace() === this.framedCamera;
		const resetCamera = camera === 'reset' || (camera === 'settle' && isFramed);
		const sameView = sameModel && !resetCamera;
		const preserveState = sameModel && camera !== 'reset';
		const displayed = applyReferenceDisplayToShapes(
			shapes,
			referencePartIds,
			referenceOpacityOverrides,
			this.prefs.showReference,
			this.prefs.showReferenceEdges,
		);

		let drawn = sameView && !this.contextIsNew ? this.updateShownParts(displayed, next, referencePartIds) : null;
		if (drawn === null) {
			drawn = count;
			this.drawAll(modelId, displayed, preserveState, sameView, referencePartIds);
			this.contextIsNew = false;
			// Setting the camera to where it was rounds its numbers, which is not the user moving it.
			if (!sameView || isFramed) this.framedCamera = this.cameraPlace();
		}
		this.shownParts = next;
		return { ms: performance.now() - start, kept: count - drawn, drawn };
	}

	/** Where the camera is, to tell whether the user moved it. */
	private cameraPlace(): string {
		if (!this.viewer || !this.hasRendered) return '';
		try {
			return JSON.stringify(this.viewer.getCameraLocationSettings());
		} catch {
			return '';
		}
	}

	/** Draws only the parts that changed, and says how many. Null when everything has to be drawn. */
	private updateShownParts(
		shapes: RenderedShapes,
		next: ReadonlyMap<string, string>,
		referencePartIds: string[],
	): number | null {
		if (!this.viewer || !this.display) return null;
		const update = planPartUpdate(this.shownParts, next);
		this.suppressPrefsNotify = true;
		try {
			if (!updateParts(this.viewer, this.display, shapes, update)) return null;
			const added = new Set(update.add);
			this.applyReferenceDisplay(referencePartIds.filter((id) => added.has(id)));
			return update.add.length;
		} catch (err) {
			console.warn('Drawing everything again, as changing only some parts failed:', err);
			return null;
		} finally {
			this.suppressPrefsNotify = false;
		}
	}

	/** Shows reference parts that were just drawn as the user wants them. */
	private applyReferenceDisplay(ids: string[]): void {
		if (!this.prefs.showReference) this.applyReferenceStates(ids);
		this.applyReferenceEdgeOpacity(ids);
	}

	/** Draws every part, keeping view state when `preserveState` and camera pose when `preserveCamera`. */
	private drawAll(
		modelId: string,
		shapes: RenderedShapes,
		preserveState: boolean,
		preserveCamera: boolean,
		referencePartIds: string[],
	): void {
		if (!this.viewer) return;

		let savedStates: Record<string, VisibilityState> | null = null;
		let renderOptions: RenderOptions;
		let viewerOptions: ViewerOptions & ZebraOptions;

		if (preserveState) {
			let savedCam: ReturnType<Viewer['getCameraLocationSettings']> | null = null;
			if (preserveCamera) {
				try {
					savedCam = this.viewer.getCameraLocationSettings();
				} catch {
					savedCam = null;
				}
			}
			try {
				savedStates = this.viewer.getStates();
			} catch {
				savedStates = null;
			}

			const activeTab = (this.viewer.state?.get('activeTab') as ActiveTab | undefined) ?? 'tree';
			const prevMid = this.viewer.gridSize > 0 ? this.viewer.gridSize / 2 : 0;

			const clipSlider = (idx: 0 | 1 | 2): number | undefined => {
				const v = this.viewer!.getClipSlider(idx);
				if (typeof v === 'number' && Number.isFinite(v) && v !== -1 && prevMid > 0 && v < prevMid - 1e-6) {
					return v;
				}
				return undefined;
			};

			const clipPlaneHelpers =
				activeTab === 'clip'
					? this.viewer.getClipPlaneHelpers()
					: Boolean((this.display as unknown as { lastPlaneState?: boolean } | null)?.lastPlaneState);

			renderOptions = {
				edgeColor: this.viewer.getEdgeColor(),
				ambientIntensity: this.viewer.getAmbientLight(),
				directIntensity: this.viewer.getDirectLight(),
				metalness: this.viewer.getMetalness(),
				roughness: this.viewer.getRoughness(),
				defaultOpacity: this.viewer.getOpacity(),
			};

			const camPos = savedCam ? toVec3(savedCam.position) : null;
			const camQuat = savedCam ? toQuat(savedCam.quaternion) : null;
			const camTarget = savedCam ? toVec3(savedCam.target) : null;
			const camZoom =
				savedCam && typeof savedCam.zoom === 'number' && Number.isFinite(savedCam.zoom) ? savedCam.zoom : 1;

			viewerOptions = {
				control: 'orbit',
				up: 'Z',
				axes: this.viewer.getAxes(),
				axes0: this.viewer.getAxes0(),
				grid: this.viewer.getGrids(),
				centerGrid: Boolean(this.viewer.state?.get('centerGrid') ?? this.prefs.centerGrid),
				ortho: this.viewer.getOrtho(),
				transparent: this.viewer.getTransparent(),
				blackEdges: this.viewer.getBlackEdges(),
				collapse: Number(this.viewer.state?.get('collapse') ?? 1),
				tab: activeTab,
				position: camPos,
				quaternion: camQuat,
				target: camTarget,
				zoom: camZoom,
				clipNormal0: this.viewer.getClipNormal(0),
				clipNormal1: this.viewer.getClipNormal(1),
				clipNormal2: this.viewer.getClipNormal(2),
				clipSlider0: clipSlider(0),
				clipSlider1: clipSlider(1),
				clipSlider2: clipSlider(2),
				clipIntersection: this.viewer.getClipIntersection(),
				clipObjectColors: this.viewer.getObjectColorCaps(),
				clipPlaneHelpers,
				zebraCount: this.viewer.getZebraCount(),
				zebraOpacity: this.viewer.getZebraOpacity(),
				zebraDirection: this.viewer.getZebraDirection(),
				zebraColorScheme: this.viewer.getZebraColorScheme(),
				zebraMappingMode: this.viewer.getZebraMappingMode(),
				studioEnvironment: 'studio',
				studio4kEnvMaps: false,
				studioEnvIntensity: this.viewer.getStudioEnvIntensity(),
				studioBackground: this.viewer.getStudioBackground(),
				studioToneMapping: this.viewer.getStudioToneMapping(),
				studioExposure: this.viewer.getStudioExposure(),
				studioTextureMapping: this.viewer.getStudioTextureMapping(),
				studioEnvRotation: this.viewer.getStudioEnvRotation(),
				studioShadowIntensity: this.viewer.getStudioShadowIntensity(),
				studioShadowSoftness: this.viewer.getStudioShadowSoftness(),
				studioAOIntensity: this.viewer.getStudioAOIntensity(),
			};
		} else {
			renderOptions = {
				edgeColor: this.prefs.edgeColor,
				ambientIntensity: this.prefs.ambientIntensity,
				directIntensity: this.prefs.directIntensity,
				metalness: this.prefs.metalness,
				roughness: this.prefs.roughness,
				defaultOpacity: this.prefs.defaultOpacity,
			};

			viewerOptions = {
				control: 'orbit',
				up: 'Z',
				axes: this.prefs.axes,
				axes0: this.prefs.axes0,
				grid: [...this.prefs.grid],
				centerGrid: this.prefs.centerGrid,
				ortho: this.prefs.ortho,
				transparent: this.prefs.transparent,
				blackEdges: this.prefs.blackEdges,
				collapse: 1,
				tab: 'tree',
				position: null,
				quaternion: null,
				target: null,
				zoom: 1,
				clipIntersection: false,
				clipPlaneHelpers: false,
				clipObjectColors: false,
				zebraCount: this.prefs.zebraCount,
				zebraOpacity: this.prefs.zebraOpacity,
				zebraDirection: this.prefs.zebraDirection,
				zebraColorScheme: this.prefs.zebraColorScheme,
				zebraMappingMode: this.prefs.zebraMappingMode,
				studioEnvironment: 'studio',
				studio4kEnvMaps: false,
				studioEnvIntensity: this.prefs.studioEnvIntensity,
				studioBackground: this.prefs.studioBackground,
				studioToneMapping: this.prefs.studioToneMapping,
				studioExposure: this.prefs.studioExposure,
				studioTextureMapping: this.prefs.studioTextureMapping,
				studioEnvRotation: this.prefs.studioEnvRotation,
				studioShadowIntensity: this.prefs.studioShadowIntensity,
				studioShadowSoftness: this.prefs.studioShadowSoftness,
				studioAOIntensity: this.prefs.studioAOIntensity,
			};
		}

		this.suppressPrefsNotify = true;
		try {
			if (this.hasRendered) {
				try {
					this.viewer.clear();
				} catch (err) {
					console.warn('viewer.clear warning:', err);
				}
			}

			this.viewer.render(shapes as unknown as Shapes, renderOptions, viewerOptions);
			this.applyPanelStates();
			this.hasRendered = true;
			this.lastModelId = modelId;

			if (savedStates) {
				const currentStates = this.viewer.getStates();
				const hasDiff = Object.entries(savedStates).some(([path, st]) => {
					const cur = currentStates[path];
					return cur && (cur[0] !== st[0] || cur[1] !== st[1]);
				});
				if (hasDiff) {
					this.viewer.setStates(savedStates);
				}
			}
			this.applyReferenceDisplay(referencePartIds);
		} finally {
			this.suppressPrefsNotify = false;
		}

		if (this.container.getAttribute('data-theme') !== this.theme) {
			try {
				this.viewer.setTheme(this.theme);
			} catch (err) {
				console.warn('setTheme warning:', err);
			}
		}
		document.body.removeAttribute('data-theme');
		this.syncSize();
	}

	clear(): void {
		this.resetDirectSelectionHighlight();
		if (this.viewer && this.hasRendered) {
			try {
				this.viewer.clear();
			} catch (err) {
				console.warn('viewer.clear warning:', err);
			}
		}
		this.hasRendered = false;
		this.lastModelId = null;
		this.shownParts.clear();
	}

	dispose(): void {
		this.resetDirectSelectionHighlight();
		if (this.keyDownAttached) {
			window.removeEventListener('keydown', this.onWindowKeyDown);
			this.keyDownAttached = false;
		}
		if (this.prefsSaveTimer) {
			clearTimeout(this.prefsSaveTimer);
			this.prefsSaveTimer = null;
			this.flushSavePrefs();
		}
		if (this.rafId !== null) {
			cancelAnimationFrame(this.rafId);
			this.rafId = null;
		}
		this.resizeObserver?.disconnect();
		this.resizeObserver = null;
		this.detachTreeResize?.();
		this.detachTreeResize = null;
		this.detachInfoHeaderListener();
		this.detachCanvasListeners();
		try {
			this.viewer?.dispose();
		} catch {
			// ignore viewer cleanup errors
		}
		try {
			this.display?.dispose();
		} catch {
			// ignore display cleanup errors
		}
		this.viewer = null;
		this.display = null;
		this.hasRendered = false;
		this.lastModelId = null;
	}
}
