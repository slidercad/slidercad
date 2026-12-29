import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
	canDragItem,
	currentParentFolder,
	isValidDropTarget,
	movableItem,
	startExplorerDrag,
	type MovableItem,
} from './explorerDrag';
import { ExplorerState } from './explorerState.svelte';
import { buildModelTree, type TreeFolderNode } from './modelTree';
import { initialDestination, moveDestinations } from './moveDestinations';
import { makeHelper, makeModel } from './testing/studio';

const readOnly = new Set(['locked']);
const box = makeModel('lib/parts/box', { rel_path: 'parts/box/box.py', folders: ['parts'] });
const libraries = ['lib', 'other', 'locked'].map((id) => ({ id, name: id, path: `/${id}` }));
const models = [
	box,
	makeModel('lib/parts/clips/hook', { folders: ['parts', 'clips'] }),
	makeModel('lib/parts2/cap', { folders: ['parts2'] }),
	makeModel('other/lid', { folders: [] }),
	makeModel('locked/knob', { folders: [] }),
];
const tree = buildModelTree(libraries, models, {});
const parts = tree[0].children[0] as TreeFolderNode;

describe('currentParentFolder', () => {
	it("is the folder the Explorer shows an item in, not a model's own", () => {
		expect(currentParentFolder({ kind: 'model', model: box })).toBe('parts');
		expect(currentParentFolder({ kind: 'model', model: makeModel('lib/lid') })).toBe('');
		expect(currentParentFolder({ kind: 'helper', helper: makeHelper('lib', 'a/b/screws.py') })).toBe('a/b');
		expect(currentParentFolder({ kind: 'folder', node: parts })).toBe('');
		expect(currentParentFolder({ kind: 'folder', node: parts.children[0] as TreeFolderNode })).toBe('parts');
	});
});

describe('a drop target', () => {
	const model = movableItem({ kind: 'model', model: box });
	const folder = movableItem({ kind: 'folder', node: parts });
	const valid = (item: MovableItem, libraryId: string, relPath: string) =>
		isValidDropTarget(item, { libraryId, relPath }, readOnly);

	it('is any other folder of a library that can be written to', () => {
		expect(valid(model, 'lib', '')).toBe(true);
		expect(valid(model, 'lib', 'parts/clips')).toBe(true);
		expect(valid(model, 'other', 'parts')).toBe(true);
		expect(valid(folder, 'lib', 'parts2')).toBe(true);
		expect(valid(folder, 'other', 'parts/clips')).toBe(true);
	});

	it('is not where the item is, or a folder in itself', () => {
		expect(valid(model, 'lib', 'parts')).toBe(false);
		expect(valid(folder, 'lib', '')).toBe(false);
		expect(valid(folder, 'lib', 'parts')).toBe(false);
		expect(valid(folder, 'lib', 'parts/clips')).toBe(false);
	});

	it('is never in a read-only library, nor for something from one', () => {
		expect(valid(model, 'locked', '')).toBe(false);
		expect(valid({ ...model, libraryId: 'locked' }, 'lib', '')).toBe(false);
		expect(canDragItem('locked', readOnly)).toBe(false);
		expect(canDragItem('lib', readOnly)).toBe(true);
	});

	it('is what the move dialog lists, with the one it was dropped on first', () => {
		const groups = moveDestinations(folder, tree, readOnly);
		expect(groups.map((g) => [g.libraryId, g.destinations.map((d) => d.relPath)])).toEqual([
			['lib', ['parts2']],
			['other', ['']],
		]);
		expect(initialDestination(groups, folder)?.relPath).toBe('parts2');
		const dropped = { ...folder, initialTargetLibraryId: 'other', initialTargetFolder: '' };
		expect(initialDestination(groups, dropped)?.libraryId).toBe('other');
		expect(initialDestination([], folder)).toBeNull();
	});
});

describe('dragging a row', () => {
	const item = movableItem({ kind: 'model', model: box });
	const onDrop = vi.fn();
	const click = vi.fn();
	let explorer: ExplorerState;
	let row: HTMLElement;
	const pointer = (type: string, clientX: number) =>
		window.dispatchEvent(new PointerEvent(type, { pointerId: 1, clientX }));

	function press(button = 0) {
		row.addEventListener(
			'pointerdown',
			(e) => startExplorerDrag(e, item, { key: box.id, explorer, readOnlyIds: readOnly, onDrop }),
			{ once: true },
		);
		row.dispatchEvent(new PointerEvent('pointerdown', { pointerId: 1, button }));
	}

	beforeEach(() => {
		vi.useFakeTimers();
		vi.clearAllMocks();
		localStorage.clear();
		explorer = new ExplorerState({
			config: { libraries },
			models,
			emptyFolders: [],
			helpers: [],
			libraryErrors: {},
		});
		document.body.innerHTML = `<div class="nav-pane__scroll">
			<button id="row"></button>
			<button data-drop-folder-key="folder:lib:parts" data-drop-library-id="lib" data-drop-rel-path="parts"></button>
			<button data-drop-folder-key="folder:lib:parts2" data-drop-library-id="lib" data-drop-rel-path="parts2"></button>
		</div>`;
		(document.querySelector('.nav-pane__scroll') as HTMLElement).setPointerCapture = () => {};
		row = document.getElementById('row')!;
		row.addEventListener('click', click);
		// The first folder is at 100, the second at 200.
		document.elementsFromPoint = (x) => {
			const folder = document.querySelectorAll('[data-drop-folder-key]')[x / 100 - 1];
			return folder ? [folder] : [];
		};
	});

	afterEach(() => {
		vi.useRealTimers();
		document.body.innerHTML = '';
	});

	it('drops it on the folder under the pointer, and is not a click', () => {
		press();
		pointer('pointermove', 100);
		expect(explorer.drag?.key).toBe(box.id);
		expect(explorer.dropTarget).toBeNull();
		pointer('pointermove', 200);
		expect(explorer.dropTarget?.folderKey).toBe('folder:lib:parts2');
		pointer('pointerup', 200);
		row.click();
		expect(onDrop).not.toHaveBeenCalled();
		vi.runAllTimers();

		expect(onDrop).toHaveBeenCalledWith(item, {
			folderKey: 'folder:lib:parts2',
			libraryId: 'lib',
			relPath: 'parts2',
		});
		expect(click).not.toHaveBeenCalled();
		expect(explorer.drag).toBeNull();
		expect(explorer.dropTarget).toBeNull();
	});

	it('leaves a click, another button and a drop on nothing alone', () => {
		press();
		pointer('pointermove', 3);
		pointer('pointerup', 3);
		row.click();
		expect(click).toHaveBeenCalledTimes(1);
		press(2);
		pointer('pointermove', 200);
		expect(explorer.drag).toBeNull();
		press();
		pointer('pointermove', 50);
		pointer('pointerup', 50);
		vi.runAllTimers();
		expect(onDrop).not.toHaveBeenCalled();
	});

	it('is given up with Escape', () => {
		press();
		pointer('pointermove', 200);
		window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
		expect(explorer.drag).toBeNull();
		pointer('pointerup', 200);
		vi.runAllTimers();
		expect(onDrop).not.toHaveBeenCalled();
	});

	it('opens a closed folder it rests on', () => {
		explorer.toggleFolder('folder:lib:parts2');
		press();
		pointer('pointermove', 200);
		vi.advanceTimersByTime(400);
		expect(explorer.isFolderCollapsed('folder:lib:parts2')).toBe(true);
		vi.advanceTimersByTime(100);
		expect(explorer.isFolderCollapsed('folder:lib:parts2')).toBe(false);
	});

	it('drops onto an expanded folder or library root when hovering over one of its children', () => {
		document.body.innerHTML = `<div class="nav-pane__scroll">
			<div data-drop-folder-key="lib:lib" data-drop-library-id="lib" data-drop-rel-path="">
				<button id="root-model"></button>
				<div data-drop-folder-key="folder:lib:parts2" data-drop-library-id="lib" data-drop-rel-path="parts2">
					<button id="child-in-parts2"></button>
				</div>
			</div>
			<button id="row"></button>
		</div>`;
		(document.querySelector('.nav-pane__scroll') as HTMLElement).setPointerCapture = () => {};
		row = document.getElementById('row')!;
		const rootModel = document.getElementById('root-model')!;
		const childInParts2 = document.getElementById('child-in-parts2')!;
		document.elementsFromPoint = (x) => (x === 100 ? [childInParts2] : x === 200 ? [rootModel] : []);

		press();
		pointer('pointermove', 100);
		expect(explorer.dropTarget).toEqual({
			folderKey: 'folder:lib:parts2',
			libraryId: 'lib',
			relPath: 'parts2',
		});
		pointer('pointermove', 200);
		expect(explorer.dropTarget).toEqual({
			folderKey: 'lib:lib',
			libraryId: 'lib',
			relPath: '',
		});
		pointer('pointerup', 200);
		vi.runAllTimers();
		expect(onDrop).toHaveBeenCalledWith(item, {
			folderKey: 'lib:lib',
			libraryId: 'lib',
			relPath: '',
		});
	});
});
