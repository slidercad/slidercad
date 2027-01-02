import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => {
	const disposeOrder: string[] = [];
	const state = {
		lastViewerInstance: null as MockViewer | null,
		lastDisplayInstance: null as MockDisplay | null,
		currentContainerEl: null as HTMLElement | null,
	};

	class MockDisplay {
		lastPlaneState = false;
		cadTool: { container: HTMLElement } | null = null;
		tools_shown = true;
		info_shown = false;
		setTheme = vi.fn();
		dispose = vi.fn(() => {
			disposeOrder.push('display');
		});
		// Arrow properties that look each other up on `this`, as in three-cad-viewer
		showToolsPanel = (flag: boolean) => {
			this.element('.tcv_cad_tree').style.display = flag ? '' : 'none';
			this.element('.tcv_toggle_tools').textContent = flag ? '▾' : '▸';
			this.tools_shown = flag;
		};
		toggleToolsPanel = () => this.showToolsPanel(!this.tools_shown);
		showInfo = (flag: boolean) => {
			this.element('.tcv_cad_info').style.display = flag ? 'block' : 'none';
			this.element('.tcv_toggle_info').textContent = flag ? '▾' : '▸';
			this.info_shown = flag;
		};
		toggleInfo = () => this.showInfo(!this.info_shown);

		private element(selector: string): HTMLElement {
			return this.container.querySelector<HTMLElement>(selector)!;
		}

		constructor(
			private container: HTMLElement,
			_options: Record<string, unknown>,
		) {
			state.currentContainerEl = container;
			state.lastDisplayInstance = this;
			container.innerHTML = `
        <select class="tcv_studio_environment">
          <optgroup label="Studio">
            <option value="studio">Studio</option>
            <option value="polyhaven_1">Poly Haven 1</option>
          </optgroup>
          <optgroup label="Outdoor">
            <option value="polyhaven_outdoor">Outdoor HDR</option>
          </optgroup>
        </select>
        <div class="tcv_toggle_tools_wrapper">
          <span class="tcv_toggle_tools"></span><span class="tcv_tools_label">Tools</span>
        </div>
        <div class="tcv_cad_tree"></div>
        <div class="tcv_toggle_info_wrapper">
          <span class="tcv_toggle_info"></span><span class="tcv_info_label">Info</span>
        </div>
        <div class="tcv_cad_info"></div>
        <div class="tcv_studio_4k_row">4K</div>
      `;
			this.element('.tcv_toggle_tools_wrapper').addEventListener('click', () => this.toggleToolsPanel());
			this.element('.tcv_toggle_info').addEventListener('click', () => this.toggleInfo());
		}
	}

	class MockViewer {
		cadWidth: number;
		height: number;
		treeWidth: number;
		gridSize = 100;
		lastRenderArgs: {
			shapes: unknown;
			renderOptions: Record<string, unknown>;
			viewerOptions: Record<string, unknown>;
		} | null = null;
		canvas: HTMLCanvasElement;
		notifyCallback: ((change: Record<string, { old: unknown; new: unknown }>) => void) | null;
		stateMap = new Map<string, unknown>([
			['activeTab', 'tree'],
			['centerGrid', true],
			['collapse', 1],
			['transparent', false],
		]);
		state = {
			get: (k: string) => this.stateMap.get(k),
		};
		updateMarker = true;
		update = vi.fn();
		studioActive = false;
		lastObject: unknown = null;
		pickingController = {
			pickUnderCursor: vi.fn<() => unknown>(() => null),
		};
		cadTools = {
			selectObject: {
				contextEnabled: false,
				selectedShapes: [] as Array<{
					backendId: string;
					topo: string;
					fromSolid: boolean;
					info?: { id: number; path: string; topo: string };
					clearHighlights: ReturnType<typeof vi.fn>;
				}>,
			},
		};
		shapes: { id: string; parts?: { id: string; name: string }[] } | null = null;
		rendered: {
			nestedGroup: {
				highlight: {
					setSelected: ReturnType<typeof vi.fn>;
				};
				groups: Record<
					string,
					{
						alpha: number;
						transparent: boolean;
						setTransparent: ReturnType<typeof vi.fn>;
						edgeMaterial: {
							opacity: number;
							transparent: boolean;
							depthWrite: boolean;
							needsUpdate: boolean;
						};
					}
				>;
			};
		} = {
			nestedGroup: {
				highlight: {
					setSelected: vi.fn(),
				},
				groups: {
					'/root/partB': {
						alpha: 0.25,
						transparent: false,
						setTransparent: vi.fn(),
						edgeMaterial: {
							opacity: 1.0,
							transparent: true,
							depthWrite: true,
							needsUpdate: false,
						},
					},
				},
			},
		};
		envManager: {
			_presetUrls: Record<string, string>;
			_resolveUrl: (name: string) => string | null;
			_load: (name: string, renderer: unknown) => Promise<unknown>;
			_loadRoomEnvironment: ReturnType<typeof vi.fn>;
			_currentTexture: object;
			setUse4kEnvMaps: (use4k: boolean) => Promise<unknown>;
			isPreset: (name: string) => boolean;
		};

		cameraSettings = {
			position: [10, 20, 30],
			quaternion: [0, 0, 0, 1],
			target: [1, 2, 3],
			zoom: 1.75,
		};
		states: Record<string, [number, number]> = {
			'/root/partA': [1, 1],
			'/root/partB': [1, 1],
		};
		nextRenderedStates: Record<string, [number, number]> | null = null;
		clipSliders: [number, number, number] = [50, 50, 50];
		clipNormals: [[number, number, number], [number, number, number], [number, number, number]] = [
			[-1, 0, 0],
			[0, -1, 0],
			[0, 0, -1],
		];
		clipIntersection = false;
		clipObjectColors = false;
		clipPlaneHelpers = false;
		ortho = true;
		axes = true;
		axes0 = true;
		grids: [boolean, boolean, boolean] = [true, false, false];
		transparent = false;
		blackEdges = false;
		edgeColor = 0x555555;
		ambientLight = 1.0;
		directLight = 1.1;
		metalness = 0.3;
		roughness = 0.65;
		opacity = 0.5;
		zebraCount = 9;
		zebraOpacity = 1.0;
		zebraDirection = 0;
		zebraColorScheme = 'blackwhite';
		zebraMappingMode = 'reflection';
		studioEnvIntensity = 0.5;
		studioBackground = 'environment';
		studioToneMapping = 'neutral';
		studioExposure = 1.0;
		studioTextureMapping = 'triplanar';
		studioEnvRotation = 0;
		studioShadowIntensity = 0;
		studioShadowSoftness = 0.3;
		studioAOIntensity = 0;

		clear = vi.fn();
		setTheme = vi.fn();
		resizeCadView = vi.fn((cw: number, tw: number, h: number) => {
			this.cadWidth = cw;
			this.treeWidth = tw;
			this.height = h;
		});
		render = vi.fn(
			(shapes: unknown, renderOptions: Record<string, unknown>, viewerOptions: Record<string, unknown>) => {
				this.lastRenderArgs = { shapes, renderOptions, viewerOptions };
				if (this.nextRenderedStates) {
					this.states = { ...this.nextRenderedStates };
					this.nextRenderedStates = null;
				}
				this.resetPanels();
			},
		);
		showToolsPanel = vi.fn((flag: boolean) => this.display.showToolsPanel(flag));
		showInfoPanel = vi.fn((flag: boolean) => this.display.showInfo(flag));
		/** What Display.glassMode(true) does, which every render() calls through updateUI(). */
		resetPanels = () => {
			this.display.showInfo(false);
			this.display.showToolsPanel(true);
		};
		setStates = vi.fn((s: Record<string, [number, number]>) => {
			this.states = { ...s };
		});
		getStates = vi.fn(() => ({ ...this.states }));
		getCameraLocationSettings = vi.fn(() => ({ ...this.cameraSettings }));
		getClipSlider = vi.fn((i: 0 | 1 | 2) => this.clipSliders[i]);
		getClipNormal = vi.fn((i: 0 | 1 | 2) => this.clipNormals[i]);
		getClipIntersection = vi.fn(() => this.clipIntersection);
		getObjectColorCaps = vi.fn(() => this.clipObjectColors);
		getClipPlaneHelpers = vi.fn(() => this.clipPlaneHelpers);
		getOrtho = vi.fn(() => this.ortho);
		getAxes = vi.fn(() => this.axes);
		getAxes0 = vi.fn(() => this.axes0);
		getGrids = vi.fn(() => this.grids);
		getTransparent = vi.fn(() => this.transparent);
		getBlackEdges = vi.fn(() => this.blackEdges);
		getEdgeColor = vi.fn(() => this.edgeColor);
		getAmbientLight = vi.fn(() => this.ambientLight);
		getDirectLight = vi.fn(() => this.directLight);
		getMetalness = vi.fn(() => this.metalness);
		getRoughness = vi.fn(() => this.roughness);
		getOpacity = vi.fn(() => this.opacity);
		getZebraCount = vi.fn(() => this.zebraCount);
		getZebraOpacity = vi.fn(() => this.zebraOpacity);
		getZebraDirection = vi.fn(() => this.zebraDirection);
		getZebraColorScheme = vi.fn(() => this.zebraColorScheme);
		getZebraMappingMode = vi.fn(() => this.zebraMappingMode);
		getStudioEnvIntensity = vi.fn(() => this.studioEnvIntensity);
		getStudioBackground = vi.fn(() => this.studioBackground);
		getStudioToneMapping = vi.fn(() => this.studioToneMapping);
		getStudioExposure = vi.fn(() => this.studioExposure);
		getStudioTextureMapping = vi.fn(() => this.studioTextureMapping);
		getStudioEnvRotation = vi.fn(() => this.studioEnvRotation);
		getStudioShadowIntensity = vi.fn(() => this.studioShadowIntensity);
		getStudioShadowSoftness = vi.fn(() => this.studioShadowSoftness);
		getStudioAOIntensity = vi.fn(() => this.studioAOIntensity);
		getCanvas = vi.fn(() => this.canvas);
		dispose = vi.fn(() => {
			disposeOrder.push('viewer');
		});

		constructor(
			private display: MockDisplay,
			options: { cadWidth: number; height: number; treeWidth: number },
			notifyCallback: ((change: Record<string, { old: unknown; new: unknown }>) => void) | null,
		) {
			state.lastViewerInstance = this;
			this.cadWidth = options.cadWidth;
			this.height = options.height;
			this.treeWidth = options.treeWidth;
			this.notifyCallback = notifyCallback;
			this.canvas = document.createElement('canvas');
			if (state.currentContainerEl) {
				state.currentContainerEl.appendChild(this.canvas);
			}
			this.envManager = {
				_presetUrls: { polyhaven_1: 'https://dl.polyhaven.org/test.hdr' },
				_resolveUrl: (name: string) => `https://dl.polyhaven.org/${name}.hdr`,
				_load: async () => null,
				_loadRoomEnvironment: vi.fn(async () => ({ room: true })),
				_currentTexture: { tex: true },
				setUse4kEnvMaps: async () => null,
				isPreset: () => true,
			};
		}
	}

	return { MockDisplay, MockViewer, disposeOrder, state };
});

vi.mock('three-cad-viewer/css', () => ({}));
vi.mock('three-cad-viewer', () => ({
	Display: mocks.MockDisplay,
	Viewer: mocks.MockViewer,
}));

import { CadViewportController } from './cadViewer';

describe('CadViewportController', () => {
	let container: HTMLDivElement;
	let rectWidth = 800;

	beforeEach(() => {
		vi.useFakeTimers();
		localStorage.clear();
		mocks.disposeOrder.length = 0;
		mocks.state.lastViewerInstance = null;
		mocks.state.lastDisplayInstance = null;
		rectWidth = 800;
		container = document.createElement('div');
		vi.spyOn(container, 'getBoundingClientRect').mockImplementation(() => ({
			width: rectWidth,
			height: 600,
			top: 0,
			left: 0,
			right: rectWidth,
			bottom: 600,
			x: 0,
			y: 0,
			toJSON: () => ({}),
		}));
		document.body.appendChild(container);
		vi.stubGlobal(
			'ResizeObserver',
			class {
				observe = vi.fn();
				disconnect = vi.fn();
			},
		);
	});

	afterEach(() => {
		vi.useRealTimers();
		vi.restoreAllMocks();
		container.remove();
	});

	it('preserves camera, clip sliders (guarding open sliders on growth), lastPlaneState, and diffed tree states on same-model re-render', () => {
		const ctrl = new CadViewportController(container, 'dark');
		ctrl.renderShapes('lib/box', { id: '/root' }, 'reset');

		const v = mocks.state.lastViewerInstance!;
		const d = mocks.state.lastDisplayInstance!;
		expect(v.lastRenderArgs?.viewerOptions).toMatchObject({
			position: null,
			quaternion: null,
			target: null,
			zoom: 1,
			tab: 'tree',
		});
		// Dimensions match constructor: resizeCadView should NOT be called
		expect(v.resizeCadView).not.toHaveBeenCalled();

		// Simulate user inspection state on same model
		v.stateMap.set('activeTab', 'material');
		d.lastPlaneState = true; // remembered while not on 'clip' tab
		v.ortho = false;
		v.blackEdges = true;
		v.gridSize = 100; // prevMid = 50
		v.clipSliders = [12.5, 50, 49.9999995]; // slider0 is closed (< 50), slider1 & 2 are open
		v.clipNormals = [
			[1, 0, 0],
			[0, -1, 0],
			[0, 0, -1],
		];
		v.clipIntersection = true;
		v.clipObjectColors = true;
		v.states = { '/root/partA': [0, 1], '/root/partB': [1, 1] };
		// After Viewer.render() resets new tree defaults to [1, 1], partA differs -> setStates must run
		v.nextRenderedStates = { '/root/partA': [1, 1], '/root/partB': [1, 1] };

		ctrl.renderShapes('lib/box', { id: '/root' }, 'keep');
		expect(v.clear).toHaveBeenCalledTimes(1);
		expect(v.lastRenderArgs?.viewerOptions).toMatchObject({
			position: [10, 20, 30],
			quaternion: [0, 0, 0, 1],
			target: [1, 2, 3],
			zoom: 1.75,
			tab: 'material',
			ortho: false,
			blackEdges: true,
			clipSlider0: 12.5,
			clipSlider1: undefined,
			clipSlider2: undefined,
			clipNormal0: [1, 0, 0],
			clipIntersection: true,
			clipObjectColors: true,
			clipPlaneHelpers: true,
		});
		expect(v.setStates).toHaveBeenCalledTimes(1);
		expect(v.setStates).toHaveBeenCalledWith({ '/root/partA': [0, 1], '/root/partB': [1, 1] });
		expect(v.resizeCadView).not.toHaveBeenCalled();

		// Re-render when container width changed -> resizeCadView IS called
		rectWidth = 1000;
		v.nextRenderedStates = { '/root/partA': [0, 1], '/root/partB': [1, 1] };
		ctrl.renderShapes('lib/box', { id: '/root' }, 'keep');
		expect(v.setStates).toHaveBeenCalledTimes(1); // diffed: no change
		expect(v.resizeCadView).toHaveBeenCalledTimes(1);

		// Switching to another model resets camera/zoom/tab cleanly
		ctrl.renderShapes('lib/other', { id: '/root' }, 'keep');
		expect(v.lastRenderArgs?.viewerOptions).toMatchObject({
			position: null,
			quaternion: null,
			target: null,
			zoom: 1,
			tab: 'tree',
		});

		ctrl.dispose();
	});

	it('blocks Poly Haven HDRI requests and cleans studio dropdown DOM', async () => {
		const ctrl = new CadViewportController(container, 'dark');
		ctrl.renderShapes('lib/box', { id: '/root' }, 'reset');
		const v = mocks.state.lastViewerInstance!;

		expect(v.envManager._presetUrls).toEqual({});
		expect(v.envManager._resolveUrl('studio_small')).toBeNull();
		expect(v.envManager.isPreset('studio_small')).toBe(false);
		await v.envManager._load('polyhaven_1', {});
		expect(v.envManager._loadRoomEnvironment).toHaveBeenCalledWith('studio', {});

		const options = Array.from(container.querySelectorAll('.tcv_studio_environment option')).map(
			(o) => (o as HTMLOptionElement).value,
		);
		expect(options).toEqual(['studio']);
		expect(container.querySelectorAll('.tcv_studio_environment optgroup')).toHaveLength(1);
		expect((container.querySelector('.tcv_studio_4k_row') as HTMLElement).style.display).toBe('none');

		ctrl.dispose();
	});

	it('handles clear(), disposes viewer BEFORE display, detaches canvas listeners, and handles webglcontextlost', () => {
		const onContextLost = vi.fn();
		const onContextRestored = vi.fn();
		const ctrl = new CadViewportController(container, 'dark', {
			onContextLost,
			onContextRestored,
		});
		ctrl.renderShapes('lib/box', { id: '/root' }, 'reset');
		const v = mocks.state.lastViewerInstance!;

		// Trigger webglcontextlost
		const lostEvt = new Event('webglcontextlost', { cancelable: true });
		v.canvas.dispatchEvent(lostEvt);
		expect(lostEvt.defaultPrevented).toBe(true);
		expect(onContextLost).toHaveBeenCalledTimes(1);

		// Trigger webglcontextrestored
		v.canvas.dispatchEvent(new Event('webglcontextrestored'));
		expect(onContextRestored).toHaveBeenCalledTimes(1);

		// clear() invokes viewer.clear()
		ctrl.clear();
		expect(v.clear).toHaveBeenCalledTimes(1);

		// dispose() calls viewer.dispose() BEFORE display.dispose() and detaches listeners
		ctrl.dispose();
		expect(mocks.disposeOrder).toEqual(['viewer', 'display']);

		v.canvas.dispatchEvent(new Event('webglcontextlost', { cancelable: true }));
		expect(onContextLost).toHaveBeenCalledTimes(1); // detached
	});

	it('persists user display/material prefs via notifyCallback while ignoring studio_environment', () => {
		const ctrl = new CadViewportController(container, 'dark');
		ctrl.renderShapes('lib/box', { id: '/root' }, 'reset');
		const v = mocks.state.lastViewerInstance!;

		v.notifyCallback?.({
			ortho: { old: true, new: false },
			metalness: { old: 0.3, new: 0.8 },
			studio_environment: { old: 'studio', new: 'polyhaven_ignored' },
		});

		vi.advanceTimersByTime(200);
		const saved = JSON.parse(localStorage.getItem('slidercad-viewer-prefs') || '{}') as Record<string, unknown>;
		expect(saved.ortho).toBe(false);
		expect(saved.metalness).toBe(0.8);
		expect(saved.studioEnvironment).toBeUndefined();

		// New controller reads persisted prefs on cold start
		ctrl.dispose();
		const ctrl2 = new CadViewportController(container, 'dark');
		ctrl2.renderShapes('lib/other', { id: '/root' }, 'reset');
		expect(mocks.state.lastViewerInstance!.lastRenderArgs?.viewerOptions.ortho).toBe(false);
		expect(mocks.state.lastViewerInstance!.lastRenderArgs?.renderOptions.metalness).toBe(0.8);
		ctrl2.dispose();
	});

	it('defaults treeWidth to 280 and allows drag-resizing the tools tree panel', () => {
		vi.spyOn(container, 'getBoundingClientRect').mockReturnValue({
			width: 1000,
			height: 700,
			top: 0,
			left: 0,
			right: 1000,
			bottom: 700,
			x: 0,
			y: 0,
			toJSON: () => ({}),
		} as DOMRect);

		const ctrl = new CadViewportController(container, 'dark');
		ctrl.renderShapes('lib/box', { id: '/root' }, 'reset');
		const v = mocks.state.lastViewerInstance!;
		expect(v.treeWidth).toBe(280);

		const handle = container.querySelector('.tcv_tree_resize_handle') as HTMLElement | null;
		expect(handle).not.toBeNull();

		handle!.dispatchEvent(new PointerEvent('pointerdown', { clientX: 280, bubbles: true }));
		expect(handle!.classList.contains('dragging')).toBe(true);

		window.dispatchEvent(new PointerEvent('pointermove', { clientX: 360 }));
		expect(v.treeWidth).toBe(360);

		window.dispatchEvent(new PointerEvent('pointerup', { clientX: 360 }));
		expect(handle!.classList.contains('dragging')).toBe(false);

		ctrl.dispose();
		expect(container.querySelector('.tcv_tree_resize_handle')).toBeNull();
	});

	it('follows only the pointer that resizes the tools tree panel, until the window loses the focus', () => {
		const ctrl = new CadViewportController(container, 'dark');
		ctrl.renderShapes('lib/box', { id: '/root' }, 'reset');
		const v = mocks.state.lastViewerInstance!;
		const width = v.treeWidth;
		const handle = container.querySelector<HTMLElement>('.tcv_tree_resize_handle')!;
		const press = () => handle.dispatchEvent(new PointerEvent('pointerdown', { pointerId: 1, clientX: 280 }));
		const move = (pointerId: number) =>
			window.dispatchEvent(new PointerEvent('pointermove', { pointerId, clientX: 230 }));

		press();
		move(2);
		window.dispatchEvent(new PointerEvent('pointerup', { pointerId: 2 }));
		expect(handle.classList.contains('dragging')).toBe(true);
		window.dispatchEvent(new Event('blur'));
		expect(handle.classList.contains('dragging')).toBe(false);
		move(1);
		expect(v.treeWidth).toBe(width);

		press();
		ctrl.dispose();
		expect(handle.classList.contains('dragging')).toBe(false);
	});

	it('persists showReference preference and toggles reference part visibility in viewer', () => {
		const ctrl = new CadViewportController(container, 'dark');
		expect(ctrl.getShowReference()).toBe(true);

		ctrl.renderShapes('lib/lug', { id: '/root' }, 'reset', ['/root/partB']);
		const v = mocks.state.lastViewerInstance!;
		expect(v.setStates).not.toHaveBeenCalled();

		ctrl.setReferenceVisibility(['/root/partB'], false);
		expect(ctrl.getShowReference()).toBe(false);
		expect(v.setStates).toHaveBeenLastCalledWith({ '/root/partB': [0, 0] });

		vi.advanceTimersByTime(200);
		const saved = JSON.parse(localStorage.getItem('slidercad-viewer-prefs') || '{}') as Record<string, unknown>;
		expect(saved.showReference).toBe(false);

		// New controller reads persisted showReference=false and hides reference parts on renderShapes
		ctrl.dispose();
		const ctrl2 = new CadViewportController(container, 'dark');
		expect(ctrl2.getShowReference()).toBe(false);
		ctrl2.renderShapes('lib/lug', { id: '/root' }, 'reset', ['/root/partB']);
		expect(mocks.state.lastViewerInstance!.setStates).toHaveBeenLastCalledWith({
			'/root/partB': [0, 0],
		});
		ctrl2.dispose();
	});

	it('keeps the reference opacity a model sets, and persists edge visibility and edge opacity', () => {
		const ctrl = new CadViewportController(container, 'dark');
		expect(ctrl.getShowReferenceEdges()).toBe(true);
		expect(ctrl.getReferenceEdgeOpacity()).toBe(0.2);

		const rawShapes = {
			id: '/root',
			parts: [
				{ id: '/root/partA', name: 'partA', alpha: 1.0, state: [1, 1] },
				{ id: '/root/partB', name: 'partB', alpha: 0.3, state: [1, 1] },
				{ id: '/root/partC', name: 'partC', alpha: 0.5, state: [1, 1] },
			],
		};
		ctrl.renderShapes('lib/lug', rawShapes, 'reset', ['/root/partB']);
		const v = mocks.state.lastViewerInstance!;
		const rendered = v.lastRenderArgs!.shapes as {
			parts: Array<{ id: string; alpha: number; state: [number, number] }>;
		};
		expect(rendered.parts[0]).toEqual({ id: '/root/partA', name: 'partA', alpha: 1.0, state: [1, 1] });
		expect(rendered.parts[1]).toEqual({ id: '/root/partB', name: 'partB', alpha: 0.3, state: [1, 1] });
		// Edge material receives initial referenceEdgeOpacity and depthWrite=false on render
		expect(v.rendered.nestedGroup.groups['/root/partB'].edgeMaterial).toMatchObject({
			opacity: 0.2,
			transparent: true,
			depthWrite: false,
			needsUpdate: true,
		});

		// An override replaces one reference part's opacity, no other's, without changing the input payload
		ctrl.renderShapes('lib/lug', rawShapes, 'keep', ['/root/partB', '/root/partC'], {
			'/root/partA': 0.1,
			'/root/partB': 0.8,
		});
		const overridden = v.lastRenderArgs!.shapes as { parts: Array<{ alpha: number }> };
		expect(overridden.parts.map((p) => p.alpha)).toEqual([1.0, 0.8, 0.5]);
		expect(rawShapes.parts[1].alpha).toBe(0.3);

		// Live opacity update mutates the Three.js ObjectGroup and triggers redraw
		ctrl.setReferenceOpacities({ '/root/partB': 0.6 });
		expect(v.rendered.nestedGroup.groups['/root/partB'].alpha).toBe(0.6);
		expect(v.rendered.nestedGroup.groups['/root/partB'].setTransparent).toHaveBeenCalledWith(false);
		expect(v.update).toHaveBeenCalled();

		// Live edge opacity update mutates LineMaterial opacity and depthWrite
		ctrl.setReferenceEdgeOpacity(['/root/partB'], 0.45);
		expect(ctrl.getReferenceEdgeOpacity()).toBe(0.45);
		expect(v.rendered.nestedGroup.groups['/root/partB'].edgeMaterial.opacity).toBe(0.45);
		expect(v.rendered.nestedGroup.groups['/root/partB'].edgeMaterial.depthWrite).toBe(false);

		// Toggling reference edges off updates viewer state to [1, 0]
		ctrl.setReferenceEdges(['/root/partB'], false);
		expect(ctrl.getShowReferenceEdges()).toBe(false);
		expect(v.setStates).toHaveBeenLastCalledWith({ '/root/partB': [1, 0] });

		// Edge settings persist across controller instances; opacity belongs to the model
		vi.advanceTimersByTime(200);
		expect(localStorage.getItem('slidercad-viewer-prefs')).not.toContain('referenceOpacity');
		ctrl.dispose();
		const ctrl2 = new CadViewportController(container, 'dark');
		expect(ctrl2.getShowReferenceEdges()).toBe(false);
		expect(ctrl2.getReferenceEdgeOpacity()).toBe(0.45);
		ctrl2.dispose();
	});

	describe('Tools and Info panels', () => {
		const element = (selector: string) => container.querySelector<HTMLElement>(selector)!;
		const click = (selector: string) => element(selector).click();
		const openPanels = () => ({
			tools: element('.tcv_cad_tree').style.display !== 'none',
			info: element('.tcv_cad_info').style.display !== 'none',
		});
		const savedPrefs = () => {
			vi.advanceTimersByTime(200);
			return JSON.parse(localStorage.getItem('slidercad-viewer-prefs') || '{}') as Record<string, unknown>;
		};
		/** Changes the container's width, which the next render passes on to the viewer. */
		const resizeOnNextRender = () => {
			rectWidth += 100;
		};

		it('start collapsed, and stay so when rendering and resizing', () => {
			const ctrl = new CadViewportController(container, 'dark');
			ctrl.renderShapes('lib/box', { id: '/root' }, 'reset');
			const v = mocks.state.lastViewerInstance!;
			expect(v.showToolsPanel).toHaveBeenLastCalledWith(false);
			expect(v.showInfoPanel).toHaveBeenLastCalledWith(false);
			expect(openPanels()).toEqual({ tools: false, info: false });

			// Even if resizing resets the panels as rendering does
			v.resizeCadView.mockImplementation(() => v.resetPanels());
			resizeOnNextRender();
			ctrl.renderShapes('lib/box', { id: '/root' }, 'keep');
			expect(v.resizeCadView).toHaveBeenCalledTimes(1);
			expect(openPanels()).toEqual({ tools: false, info: false });

			// Nothing the viewer does by itself counts as the user's choice
			expect(savedPrefs()).toEqual({});
			ctrl.dispose();
		});

		it('keep and save what the user opens and closes', () => {
			const ctrl = new CadViewportController(container, 'dark');
			ctrl.renderShapes('lib/box', { id: '/root' }, 'reset');

			click('.tcv_tools_label');
			click('.tcv_info_label');
			expect(openPanels()).toEqual({ tools: true, info: true });
			expect(savedPrefs()).toMatchObject({ toolsPanelOpen: true, infoPanelOpen: true });

			// The arrow has the viewer's own listener, so the header's must not toggle it back
			click('.tcv_toggle_info');
			expect(openPanels()).toEqual({ tools: true, info: false });
			click('.tcv_toggle_info');
			click('.tcv_toggle_tools');
			expect(openPanels()).toEqual({ tools: false, info: true });

			ctrl.renderShapes('lib/box', { id: '/root' }, 'keep');
			expect(openPanels()).toEqual({ tools: false, info: true });
			resizeOnNextRender();
			ctrl.renderShapes('lib/other', { id: '/root' }, 'keep');
			expect(openPanels()).toEqual({ tools: false, info: true });
			expect(savedPrefs()).toMatchObject({ toolsPanelOpen: false, infoPanelOpen: true });
			ctrl.dispose();

			const ctrl2 = new CadViewportController(container, 'dark');
			ctrl2.renderShapes('lib/box', { id: '/root' }, 'reset');
			expect(openPanels()).toEqual({ tools: false, info: true });
			ctrl2.dispose();
		});

		it('stop listening to the Info header on dispose', () => {
			const ctrl = new CadViewportController(container, 'dark');
			ctrl.renderShapes('lib/box', { id: '/root' }, 'reset');
			const toggleInfo = vi.spyOn(mocks.state.lastDisplayInstance!, 'toggleInfo');
			click('.tcv_info_label');
			expect(toggleInfo).toHaveBeenCalledTimes(1);

			ctrl.dispose();
			click('.tcv_info_label');
			expect(toggleInfo).toHaveBeenCalledTimes(1);
			expect(openPanels().info).toBe(true);
		});
	});

	it('preserves visibility, active tab and clipping when progressive settle re-frames the camera', () => {
		const ctrl = new CadViewportController(container, 'dark');
		ctrl.renderShapes(
			'lib/box',
			{ id: '/root', parts: [{ id: '/root/partA', name: 'partA', mesh: 'a' }] },
			'reset',
		);
		const v = mocks.state.lastViewerInstance!;

		// User hides partA and sets clip slider without moving the camera.
		v.stateMap.set('activeTab', 'clip');
		v.clipSliders = [5, 50, 50];
		v.clipPlaneHelpers = true;
		v.states = { '/root/partA': [0, 1] };
		v.nextRenderedStates = { '/root/partA': [1, 1], '/root/partB': [1, 0] };

		ctrl.renderShapes(
			'lib/box',
			{
				id: '/root',
				parts: [
					{ id: '/root/partA', name: 'partA', mesh: 'a' },
					{ id: '/root/partB', name: 'partB', mesh: 'b' },
				],
			},
			'settle',
			['/root/partB'],
		);

		// Camera re-frames (position/quaternion/target null), while tab, clip and visibility are preserved.
		expect(v.lastRenderArgs?.viewerOptions).toMatchObject({
			position: null,
			quaternion: null,
			target: null,
			zoom: 1,
			tab: 'clip',
			clipSlider0: 5,
			clipPlaneHelpers: true,
		});
		expect(v.setStates).toHaveBeenCalledWith({ '/root/partA': [0, 1] });
		ctrl.dispose();
	});

	/** A model that the viewer can change part by part, so that showing it again draws nothing. */
	function renderUpdatable(ctrl: CadViewportController) {
		const shapes = { id: '/root', parts: [{ id: '/root/partA', name: 'partA', mesh: 'a' }] };
		const show = (camera: 'reset' | 'keep' | 'settle') => ctrl.renderShapes('lib/box', shapes, camera);
		show('reset');
		const v = mocks.state.lastViewerInstance!;
		v.stateMap.set('activeTab', 'tree');
		Object.assign(v, { shapes });
		Object.assign(v.rendered.nestedGroup, { registry: { maxId: 1, size: 1 } });
		return { v, show };
	}

	it('draws everything again after a lost WebGL context, with the camera and what was hidden as they were', () => {
		const ctrl = new CadViewportController(container, 'dark');
		const { v, show } = renderUpdatable(ctrl);
		expect(show('keep')).toMatchObject({ kept: 1, drawn: 0 });
		expect(v.render).toHaveBeenCalledTimes(1);

		v.states = { '/root/partA': [0, 1] };
		v.nextRenderedStates = { '/root/partA': [1, 1] };
		v.canvas.dispatchEvent(new Event('webglcontextlost', { cancelable: true }));
		v.canvas.dispatchEvent(new Event('webglcontextrestored'));
		expect(show('keep')).toMatchObject({ kept: 0, drawn: 1 });
		expect(v.render).toHaveBeenCalledTimes(2);
		expect(v.lastRenderArgs?.viewerOptions).toMatchObject({ position: [10, 20, 30], zoom: 1.75 });
		expect(v.states).toEqual({ '/root/partA': [0, 1] });

		// Only the first render has to.
		show('keep');
		expect(v.render).toHaveBeenCalledTimes(2);
		ctrl.dispose();
	});

	it.each([
		['still frames everything', false, null],
		['leaves a camera that the user moved', true, [7, 20, 30]],
	])('%s after a full redraw that rounded the camera', (_, moved, position) => {
		const ctrl = new CadViewportController(container, 'dark');
		const { v, show } = renderUpdatable(ctrl);
		if (moved) v.cameraSettings.position = [7, 20, 30];
		v.stateMap.set('activeTab', 'zebra');
		v.render.mockImplementationOnce(() => {
			v.cameraSettings = { ...v.cameraSettings, zoom: 1.7500000000000002 };
		});
		show('keep');
		show('settle');
		expect(v.lastRenderArgs?.viewerOptions.position).toEqual(position);
		ctrl.dispose();
	});

	describe('viewport face and edge selection', () => {
		const clickCanvas = (
			canvas: HTMLCanvasElement,
			down: PointerEventInit = { button: 0, clientX: 100, clientY: 100 },
			up: PointerEventInit = down,
		) => {
			canvas.dispatchEvent(new PointerEvent('pointerdown', down));
			canvas.dispatchEvent(new PointerEvent('pointerup', up));
		};

		const facePick = (id: number, path: string) => ({
			backendId: path,
			topo: 'face',
			fromSolid: false,
			info: { id, path, topo: 'face' },
		});

		const edgePick = (id: number, path: string) => ({
			backendId: path,
			topo: 'edge',
			fromSolid: false,
			info: { id, path, topo: 'edge' },
		});

		it('selects faces and edges on left-click, swaps highlights, toggles off on re-click, and clears on empty click', () => {
			const onSelectionChange = vi.fn();
			const ctrl = new CadViewportController(container, 'dark', { onSelectionChange });
			ctrl.renderShapes('lib/box', { id: '/root' }, 'reset');
			const v = mocks.state.lastViewerInstance!;
			const setSelected = v.rendered.nestedGroup.highlight.setSelected;

			// Click face via viewer.lastObject
			v.lastObject = facePick(11, '/Box/Body/faces/faces_4');
			clickCanvas(v.canvas);
			expect(setSelected).toHaveBeenCalledWith(11, true);
			expect(onSelectionChange).toHaveBeenLastCalledWith({
				partId: '/Box/Body',
				part: 'Body',
				kind: 'face',
				index: 4,
			});

			// Click another element via pickingController.pickUnderCursor fallback: swaps highlight
			v.lastObject = null;
			v.pickingController.pickUnderCursor.mockReturnValueOnce({
				id: 22,
				info: { id: 22, path: '/Box/Body/edges/edges_7', topo: 'edge' },
			});
			clickCanvas(v.canvas);
			expect(setSelected).toHaveBeenCalledWith(11, false);
			expect(setSelected).toHaveBeenCalledWith(22, true);
			expect(onSelectionChange).toHaveBeenLastCalledWith({
				partId: '/Box/Body',
				part: 'Body',
				kind: 'edge',
				index: 7,
			});

			// Re-clicking the same element toggles it off
			v.lastObject = edgePick(22, '/Box/Body/edges/edges_7');
			clickCanvas(v.canvas);
			expect(setSelected).toHaveBeenLastCalledWith(22, false);
			expect(onSelectionChange).toHaveBeenLastCalledWith(null);

			// Selecting again then clicking empty space clears selection
			clickCanvas(v.canvas);
			expect(onSelectionChange).toHaveBeenLastCalledWith({
				partId: '/Box/Body',
				part: 'Body',
				kind: 'edge',
				index: 7,
			});
			v.lastObject = null;
			clickCanvas(v.canvas);
			expect(onSelectionChange).toHaveBeenLastCalledWith(null);
			ctrl.dispose();
		});

		it('suppresses clicks after drag, camera orbit, modifiers, active tools, studio mode, and non-face/edge picks', () => {
			const onSelectionChange = vi.fn();
			const ctrl = new CadViewportController(container, 'dark', { onSelectionChange });
			ctrl.renderShapes('lib/box', { id: '/root' }, 'reset');
			const v = mocks.state.lastViewerInstance!;
			v.lastObject = facePick(11, '/Box/Body/faces/faces_2');

			// Pointer drag > 4px
			clickCanvas(v.canvas, { button: 0, clientX: 100, clientY: 100 }, { button: 0, clientX: 110, clientY: 100 });
			// Camera moved between pointerdown and pointerup
			v.canvas.dispatchEvent(new PointerEvent('pointerdown', { button: 0, clientX: 100, clientY: 100 }));
			v.cameraSettings.position = [12, 20, 30];
			v.canvas.dispatchEvent(new PointerEvent('pointerup', { button: 0, clientX: 100, clientY: 100 }));
			// Modifier keys and right button
			clickCanvas(v.canvas, { button: 0, clientX: 100, clientY: 100, shiftKey: true });
			clickCanvas(v.canvas, { button: 0, clientX: 100, clientY: 100, metaKey: true });
			clickCanvas(v.canvas, { button: 2, clientX: 100, clientY: 100 });
			// Active viewer tool
			v.stateMap.set('activeTool', 'distance');
			clickCanvas(v.canvas);
			v.stateMap.delete('activeTool');
			// Studio mode
			v.studioActive = true;
			clickCanvas(v.canvas);
			v.studioActive = false;
			// Vertex pick and solid-filter pick
			v.lastObject = {
				backendId: '/Box/Body/vertices/vertices_0',
				topo: 'vertex',
				fromSolid: false,
				info: { id: 33, path: '/Box/Body/vertices/vertices_0', topo: 'vertex' },
			};
			clickCanvas(v.canvas);
			v.lastObject = { ...facePick(11, '/Box/Body/faces/faces_2'), fromSolid: true };
			clickCanvas(v.canvas);

			expect(onSelectionChange).not.toHaveBeenCalled();

			// Double-click clears an active direct selection
			v.lastObject = facePick(11, '/Box/Body/faces/faces_2');
			clickCanvas(v.canvas);
			expect(onSelectionChange).toHaveBeenCalledTimes(1);
			v.canvas.dispatchEvent(new MouseEvent('dblclick'));
			expect(onSelectionChange).toHaveBeenLastCalledWith(null);
			ctrl.dispose();
		});

		it('clears direct and Select-tool selection on Escape unless a dialog or input has focus, and detaches on dispose', () => {
			const onSelectionChange = vi.fn();
			const ctrl = new CadViewportController(container, 'dark', { onSelectionChange });
			ctrl.renderShapes('lib/box', { id: '/root' }, 'reset');
			const v = mocks.state.lastViewerInstance!;

			// Direct selection ignored while a dialog is open or an input is focused
			v.lastObject = facePick(11, '/Box/Body/faces/faces_1');
			clickCanvas(v.canvas);
			const dialog = document.createElement('dialog');
			dialog.setAttribute('open', '');
			document.body.appendChild(dialog);
			window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
			expect(onSelectionChange).toHaveBeenCalledTimes(1);
			dialog.remove();

			const input = document.createElement('input');
			document.body.appendChild(input);
			input.focus();
			window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
			expect(onSelectionChange).toHaveBeenCalledTimes(1);
			input.addEventListener('keydown', () => input.blur(), { once: true });
			input.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
			expect(onSelectionChange).toHaveBeenCalledTimes(1);
			input.remove();

			// A menu that closes with Escape keeps the key for itself
			const usedEscape = new KeyboardEvent('keydown', { key: 'Escape', cancelable: true });
			usedEscape.preventDefault();
			window.dispatchEvent(usedEscape);
			expect(onSelectionChange).toHaveBeenCalledTimes(1);

			// Escape clears direct selection when nothing blocks it
			window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
			expect(onSelectionChange).toHaveBeenLastCalledWith(null);

			// Escape also clears Select-tool selection
			const toolClear = vi.fn();
			v.cadTools.selectObject.contextEnabled = true;
			v.cadTools.selectObject.selectedShapes = [
				{ ...facePick(41, '/Box/Body/faces/faces_0'), clearHighlights: toolClear },
			];
			window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
			expect(toolClear).toHaveBeenCalledTimes(1);
			expect(v.cadTools.selectObject.selectedShapes).toEqual([]);
			expect(onSelectionChange).toHaveBeenLastCalledWith(null);

			// dispose() detaches the global keydown listener
			v.cadTools.selectObject.selectedShapes = [
				{ ...facePick(42, '/Box/Body/faces/faces_3'), clearHighlights: toolClear },
			];
			ctrl.dispose();
			const callsBefore = onSelectionChange.mock.calls.length;
			window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
			expect(onSelectionChange).toHaveBeenCalledTimes(callsBefore);
		});

		it('coordinates activeTool changes, collapses Select-tool multi-selection to one item, and clears highlights on renderShapes and clear', () => {
			const onSelectionChange = vi.fn();
			const ctrl = new CadViewportController(container, 'dark', { onSelectionChange });
			const { v, show } = renderUpdatable(ctrl);
			const setSelected = v.rendered.nestedGroup.highlight.setSelected;

			// Activating a tool clears direct selection and notifies null
			v.lastObject = facePick(11, '/Box/Body/faces/faces_1');
			clickCanvas(v.canvas);
			v.notifyCallback?.({ activeTool: { old: null, new: 'SelectObjects' } });
			expect(setSelected).toHaveBeenLastCalledWith(11, false);
			expect(onSelectionChange).toHaveBeenLastCalledWith(null);

			// Select tool multi-selection collapses to the latest face/edge and clears earlier highlights
			const firstClear = vi.fn();
			const secondClear = vi.fn();
			const first = { ...facePick(51, '/Box/Body/faces/faces_0'), clearHighlights: firstClear };
			const second = { ...edgePick(52, '/Box/Body/edges/edges_3'), clearHighlights: secondClear };
			v.cadTools.selectObject.contextEnabled = true;
			v.cadTools.selectObject.selectedShapes = [first, second];
			v.notifyCallback?.({ selected: { old: ['0'], new: ['0', '3'] } });
			expect(firstClear).toHaveBeenCalledTimes(1);
			expect(secondClear).not.toHaveBeenCalled();
			expect(v.cadTools.selectObject.selectedShapes).toEqual([second]);
			expect(onSelectionChange).toHaveBeenLastCalledWith({
				partId: '/Box/Body',
				part: 'Body',
				kind: 'edge',
				index: 3,
			});

			// Incremental renderShapes clears both direct and Select-tool highlights
			show('keep');
			expect(secondClear).toHaveBeenCalledTimes(1);
			expect(v.cadTools.selectObject.selectedShapes).toEqual([]);

			// clear() clears direct highlight too
			v.lastObject = facePick(15, '/Box/Body/faces/faces_5');
			clickCanvas(v.canvas);
			ctrl.clear();
			expect(setSelected).toHaveBeenCalledWith(15, false);
			ctrl.dispose();
		});
	});
});
