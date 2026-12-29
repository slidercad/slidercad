import { isValidDropTarget, type MovableItem, type MoveDestination, type MoveTarget } from './explorerDrag';
import type { TreeFolderNode } from './modelTree';

/** A library and the folders in it that something can be moved to. */
export interface DestinationGroup {
	libraryId: string;
	libraryName: string;
	destinations: MoveDestination[];
}

/** Where an item can go: the root and folders of each library in the tree that can be written to. */
export function moveDestinations(
	item: MovableItem,
	tree: readonly TreeFolderNode[],
	readOnlyIds: ReadonlySet<string>,
): DestinationGroup[] {
	const within = (folder: TreeFolderNode): MoveDestination[] => [
		{ libraryId: folder.libraryId, relPath: folder.relPath },
		...folder.children.flatMap((child) => (child.kind === 'folder' ? within(child) : [])),
	];
	return tree
		.filter((library) => !library.error)
		.map((library) => ({
			libraryId: library.libraryId,
			libraryName: library.label,
			destinations: within(library).filter((folder) => isValidDropTarget(item, folder, readOnlyIds)),
		}))
		.filter((group) => group.destinations.length > 0);
}

/** The one to offer first: where it was dropped, else the first in its own library, else the first of all. */
export function initialDestination(groups: readonly DestinationGroup[], target: MoveTarget): MoveDestination | null {
	const all = groups.flatMap((group) => group.destinations);
	return (
		all.find((d) => d.libraryId === target.initialTargetLibraryId && d.relPath === target.initialTargetFolder)
		?? all.find((d) => d.libraryId === target.libraryId)
		?? all[0]
		?? null
	);
}
