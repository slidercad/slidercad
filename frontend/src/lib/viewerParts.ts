import type { Display, Shapes, Viewer } from 'three-cad-viewer';
import type { PartUpdate } from './partUpdates';
import type { RenderedShapes } from './types';

/** Tabs that need nothing done for a part that comes in while they are open. */
const PLAIN_TABS = ['tree', 'clip', 'material'];

/** Every part that was ever added takes an ID for picking, so many edits of one model wear them out. */
const SPARE_PICKING_IDS = 4096;

/** What three-cad-viewer keeps to itself and an update has to set. */
interface ViewerInternals {
	_stencilCSize: number;
}

interface GridInternals {
	niceBounds(start: number, end: number, ticks: number): [number, number, number];
}

interface Corner {
	x: number;
	y: number;
	z: number;
}

function canUpdateParts(viewer: Viewer, shapes: RenderedShapes): boolean {
	const { state } = viewer;
	if (!state || viewer.shapes?.id !== shapes.id) return false;
	if (!PLAIN_TABS.includes(state.get('activeTab')) || state.get('activeTool')) return false;
	// An exploded view has moved its parts, and a picked one has a frame around it.
	if (state.get('animationMode') === 'explode' || viewer.lastBbox) return false;
	const { registry } = viewer.rendered.nestedGroup;
	return registry.maxId <= 8 * registry.size + SPARE_PICKING_IDS;
}

/** The size of the grid that three-cad-viewer would draw for what is in the view now. */
function gridSizeFor(viewer: Viewer): number {
	const { nestedGroup, gridHelper } = viewer.rendered;
	nestedGroup.bbox = null;
	const { min, max } = nestedGroup.boundingBox() as unknown as { min: Corner; max: Corner };
	const reach = Math.max(...[min, max].flatMap(({ x, y, z }) => [Math.abs(x), Math.abs(y), Math.abs(z)]));
	const grid = gridHelper as unknown as GridInternals;
	const [start, end] = grid.niceBounds(-reach * 1.05, reach * 1.05, viewer.state.get('ticks'));
	return end - start;
}

/** Fits the clipping, the grid, the axes and the tree to the parts, as drawing everything again would. */
function refit(viewer: Viewer, display: Display): void {
	// three-cad-viewer otherwise leaves the cut faces of the parts that just came in undrawn.
	(viewer as unknown as ViewerInternals)._stencilCSize = 0;
	viewer.updateBounds();
	const { bbox, gridHelper, axesHelper } = viewer;
	if (bbox) {
		const axes0 = viewer.getAxes0();
		gridHelper.bbox = bbox;
		gridHelper.setCenter(axes0, true);
		axesHelper.center = bbox.center();
		axesHelper.setCenter(axes0);
	}
	display.setSliderLimits(viewer.gridSize / 2);
	display.syncClipSlidersFromState();
	viewer.update(viewer.updateMarker);
}

/**
 * Changes only the parts of `update` in a view that shows a model, for it to show `shapes`. The camera, the
 * clipping and what the user hid stay as they are.
 *
 * Returns false when the view has to be drawn again as a whole, which it may then be left halfway for.
 */
export function updateParts(viewer: Viewer, display: Display, shapes: RenderedShapes, update: PartUpdate): boolean {
	const parts = shapes.parts ?? [];
	if (!canUpdateParts(viewer, shapes) || parts.length === 0) return false;
	// The viewer makes the ID of a part it adds from its name.
	if (parts.some((part) => !part.mesh || part.id !== `${shapes.id}/${part.name}`)) return false;
	if (update.add.length + update.remove.length === 0) {
		// The tree only takes another order along with other parts.
		return parts.every((part, index) => part.id === viewer.shapes?.parts?.[index]?.id);
	}

	viewer.pickingController.reset();
	for (const id of update.remove) viewer.removePart(id, { skipBounds: true });
	const added = new Set(update.add);
	for (const part of parts) {
		if (added.has(part.id)) viewer.addPart(shapes.id, { ...part } as unknown as Shapes, { skipBounds: true });
	}
	// A larger or smaller grid takes a new scale everywhere.
	if (gridSizeFor(viewer) !== viewer.gridSize) return false;

	// The tree lists the parts in the model's order, not in the order they came in.
	const order = new Map(parts.map((part, index) => [part.id, index]));
	viewer.shapes?.parts?.sort((a, b) => (order.get(a.id) ?? 0) - (order.get(b.id) ?? 0));
	refit(viewer, display);
	return true;
}
