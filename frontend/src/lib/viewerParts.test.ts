import type { Display, Viewer } from 'three-cad-viewer';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { RenderedPart, RenderedShapes } from './types';
import { updateParts } from './viewerParts';

const part = (name: string, mesh = 'k'): RenderedPart => ({ id: `/m/${name}`, name, mesh, shape: {} });
const model = (...names: string[]): RenderedShapes => ({ id: '/m', parts: names.map((name) => part(name)) });

/** As much of three-cad-viewer as an update touches. */
function makeViewer() {
	const calls: string[] = [];
	const state = new Map<string, unknown>([
		['activeTab', 'tree'],
		['activeTool', null],
		['animationMode', 'none'],
		['ticks', 5],
	]);
	const extent = { x: 10, y: 10, z: 10 };
	const viewer = {
		state: { get: (key: string) => state.get(key) },
		shapes: model('a', 'b', 'c') as RenderedShapes,
		lastBbox: null as object | null,
		gridSize: 21,
		_stencilCSize: 50,
		bbox: { center: () => [1, 2, 3] },
		updateMarker: true,
		pickingController: { reset: vi.fn() },
		gridHelper: { bbox: null as unknown, setCenter: vi.fn() },
		axesHelper: { center: null as unknown, setCenter: vi.fn() },
		rendered: {
			nestedGroup: {
				bbox: null as unknown,
				boundingBox: () => ({ min: { x: 0, y: 0, z: 0 }, max: extent }),
				registry: { maxId: 10, size: 10 },
			},
			gridHelper: { niceBounds: (start: number, end: number, ticks: number) => [start, end, ticks] },
		},
		getAxes0: () => true,
		removePart: vi.fn((id: string) => {
			calls.push(`remove ${id}`);
			viewer.shapes.parts = viewer.shapes.parts!.filter((p) => p.id !== id);
		}),
		addPart: vi.fn((_parent: string, added: RenderedPart) => {
			calls.push(`add ${added.id}`);
			viewer.shapes.parts!.push(added);
		}),
		updateBounds: vi.fn(() => calls.push(`bounds ${viewer._stencilCSize}`)),
		update: vi.fn(),
	};
	return { viewer, state, extent, calls };
}

describe('updateParts', () => {
	let fake: ReturnType<typeof makeViewer>;
	const display = { setSliderLimits: vi.fn(), syncClipSlidersFromState: vi.fn() };
	const update = (shapes: RenderedShapes, remove: string[], add: string[]) =>
		updateParts(fake.viewer as unknown as Viewer, display as unknown as Display, shapes, { remove, add });

	beforeEach(() => {
		vi.clearAllMocks();
		fake = makeViewer();
	});

	it('changes only the parts it is told to, and lists them in the order of the model', () => {
		expect(update(model('a', 'b', 'd'), ['/m/b', '/m/c'], ['/m/b', '/m/d'])).toBe(true);
		// The cut faces are drawn again for the new parts, which three-cad-viewer skips while the size fits.
		expect(fake.calls).toEqual(['remove /m/b', 'remove /m/c', 'add /m/b', 'add /m/d', 'bounds 0']);
		expect(fake.viewer.shapes.parts!.map(({ name }) => name)).toEqual(['a', 'b', 'd']);
		expect(fake.viewer.axesHelper.center).toEqual([1, 2, 3]);
		expect(display.setSliderLimits).toHaveBeenCalledWith(10.5);
	});

	it('does nothing when nothing changed', () => {
		expect(update(model('a', 'b', 'c'), [], [])).toBe(true);
		expect(fake.calls).toEqual([]);
		expect(fake.viewer.updateBounds).not.toHaveBeenCalled();
	});

	it('leaves the same parts in another order to be drawn as a whole', () => {
		expect(update(model('b', 'a', 'c'), [], [])).toBe(false);
		expect(fake.calls).toEqual([]);
	});

	it('leaves a model that needs another grid to be drawn as a whole', () => {
		fake.extent.x = 30;
		expect(update(model('a', 'b', 'd'), ['/m/c'], ['/m/d'])).toBe(false);
		expect(fake.viewer.updateBounds).not.toHaveBeenCalled();
	});

	it.each<[string, () => void]>([
		['a tool is in use', () => fake.state.set('activeTool', 'distance')],
		['a tab with drawing of its own is open', () => fake.state.set('activeTab', 'studio')],
		['the parts are pulled apart', () => fake.state.set('animationMode', 'explode')],
		['a part is picked', () => (fake.viewer.lastBbox = {})],
		['another model is shown', () => (fake.viewer.shapes = { id: '/other', parts: [] })],
		['picking has run through its IDs', () => (fake.viewer.rendered.nestedGroup.registry.maxId = 5000)],
	])('does not start when %s', (_, change) => {
		change();
		expect(update(model('a', 'b'), ['/m/c'], [])).toBe(false);
		expect(fake.calls).toEqual([]);
	});
});
