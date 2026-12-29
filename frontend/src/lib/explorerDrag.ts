import type { TreeFolderNode } from './modelTree';
import { startDrag } from './pointerDrag';
import type { ExplorerState } from './explorerState.svelte';
import type { HelperInfo, ModelInfo, RefactorRequest } from './types';

/** How long the pointer rests on a closed folder before it opens, in ms. */
const OPEN_DELAY_MS = 500;

/** A row of the Explorer that is a file or folder of a library, or the library itself. */
export type ExplorerItem =
	| { kind: 'model'; model: ModelInfo }
	| { kind: 'helper'; helper: HelperInfo }
	| { kind: 'folder'; node: TreeFolderNode };

/** A model, helper or folder that can be renamed or moved. */
export interface MovableItem {
	kind: ExplorerItem['kind'];
	libraryId: string;
	label: string;
	/** Of a model. */
	modelId?: string;
	/** Of a helper or folder, from its library's root with forward slashes. */
	relPath?: string;
	/** The folder the Explorer shows it in, '' for the library's root. */
	currentParent: string;
}

/** What the move dialog is open for, with the folder to offer first when it was dropped on one. */
export interface MoveTarget extends MovableItem {
	initialTargetLibraryId?: string;
	initialTargetFolder?: string;
}

/** A folder to move something to: its path from the library's root, '' for the root. */
export interface MoveDestination {
	libraryId: string;
	relPath: string;
}

export interface DropTarget extends MoveDestination {
	/** The key of the folder's row. */
	folderKey: string;
}

/** The folder the Explorer shows an item in, from the library's root, which is ''. */
export function currentParentFolder(item: ExplorerItem): string {
	if (item.kind === 'folder') return item.node.relPath.split('/').slice(0, -1).join('/');
	return (item.kind === 'model' ? item.model : item.helper).folders.join('/');
}

export function movableItem(item: ExplorerItem): MovableItem {
	const { kind } = item;
	const currentParent = currentParentFolder(item);
	if (kind === 'model') {
		const { id, library_id, name } = item.model;
		return { kind, libraryId: library_id, label: name, modelId: id, currentParent };
	}
	if (kind === 'helper') {
		const { library_id, name, rel_path } = item.helper;
		return { kind, libraryId: library_id, label: name, relPath: rel_path, currentParent };
	}
	const { libraryId, label, relPath } = item.node;
	return { kind, libraryId, label, relPath, currentParent };
}

/** What a rename or move request says it is about. */
export function refactorSubject({ kind, modelId, relPath }: MovableItem): RefactorRequest {
	return kind === 'model' ? { kind, model_id: modelId } : { kind, rel_path: relPath };
}

export function canDragItem(libraryId: string, readOnlyIds: ReadonlySet<string>): boolean {
	return !readOnlyIds.has(libraryId);
}

/** Whether a move there would change anything and can be done: not where it is, nor into itself. */
export function isValidDropTarget(
	dragged: MovableItem,
	target: MoveDestination,
	readOnlyIds: ReadonlySet<string>,
): boolean {
	if (!canDragItem(dragged.libraryId, readOnlyIds) || readOnlyIds.has(target.libraryId)) return false;
	if (target.libraryId !== dragged.libraryId) return true;
	if (target.relPath === dragged.currentParent) return false;
	return dragged.kind !== 'folder' || !`${target.relPath}/`.startsWith(`${dragged.relPath}/`);
}

/** The folder whose row is topmost at a point of the window. */
function folderAt(x: number, y: number): DropTarget | null {
	for (const element of document.elementsFromPoint(x, y)) {
		const row = element.closest<HTMLElement>('[data-drop-folder-key]');
		if (row) {
			const { dropFolderKey = '', dropLibraryId = '', dropRelPath = '' } = row.dataset;
			return { folderKey: dropFolderKey, libraryId: dropLibraryId, relPath: dropRelPath };
		}
	}
	return null;
}

interface ExplorerDragOptions {
	/** The key of the item's row. */
	key: string;
	explorer: ExplorerState;
	readOnlyIds: ReadonlySet<string>;
	onDrop: (item: MovableItem, target: DropTarget) => void;
}

/** Lets a press on an item's row drag it onto a folder, once the pointer has gone further than a click. */
export function startExplorerDrag(
	press: PointerEvent,
	item: MovableItem,
	{ key, explorer, readOnlyIds, onDrop }: ExplorerDragOptions,
): void {
	if (press.button !== 0 || !canDragItem(item.libraryId, readOnlyIds)) return;
	const list = (press.currentTarget as Element).closest('.nav-pane__scroll');
	let openTimer: ReturnType<typeof setTimeout> | undefined;

	const hover = (target: DropTarget | null) => {
		if (target?.folderKey === explorer.dropTarget?.folderKey) return;
		clearTimeout(openTimer);
		explorer.dropTarget = target;
		if (!target) return;
		openTimer = setTimeout(() => {
			if (explorer.isFolderCollapsed(target.folderKey)) explorer.toggleFolder(target.folderKey);
		}, OPEN_DELAY_MS);
	};

	startDrag(press, {
		onStart: () => {
			// The pointer keeps its grabbing shape wherever it goes.
			list?.setPointerCapture(press.pointerId);
			explorer.drag = { item, key };
		},
		onMove: ({ clientX: x, clientY: y }) => {
			explorer.dragPoint = { x, y };
			const folder = folderAt(x, y);
			hover(folder && isValidDropTarget(item, folder, readOnlyIds) ? folder : null);
		},
		onEnd: (cancelled) => {
			const target = explorer.dropTarget;
			hover(null);
			explorer.drag = null;
			// Once the release is over: a dialog opened by it would take it for a press outside, and close.
			if (target && !cancelled) setTimeout(() => onDrop(item, target));
		},
	});
}
