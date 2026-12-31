import type { RenderedPart, RenderedShapes } from './types';

/** What makes a part look as it does and be where it is. Its visibility is the user's, and not in it. */
function partSignature({ mesh, loc, color, alpha }: RenderedPart, isReference: boolean): string {
	return JSON.stringify([mesh, loc, color, alpha, isReference]);
}

/** Every part of `shapes` by its ID, with its signature. */
export function partSignatures(shapes: RenderedShapes, referenceIds: string[]): Map<string, string> {
	const references = new Set(referenceIds);
	return new Map((shapes.parts ?? []).map((part) => [part.id, partSignature(part, references.has(part.id))]));
}

export interface PartUpdate {
	/** The IDs of the parts to take off the screen, those that change included. */
	remove: string[];
	/** The IDs of the parts to put on it. */
	add: string[];
}

/** What to change on a screen that shows the parts of `shown`, by ID and signature, for it to show `next`. */
export function planPartUpdate(shown: ReadonlyMap<string, string>, next: ReadonlyMap<string, string>): PartUpdate {
	return {
		remove: [...shown.keys()].filter((id) => shown.get(id) !== next.get(id)),
		add: [...next.keys()].filter((id) => shown.get(id) !== next.get(id)),
	};
}

/**
 * New parts together with the reference geometry on screen, which stays until its replacement is built.
 * `shown` is what is on screen, and `referenceIds` which of its parts are references.
 */
export function withShownReferences(
	shapes: RenderedShapes,
	shown: RenderedShapes | null,
	referenceIds: string[],
): { shapes: RenderedShapes; referenceIds: string[] } {
	const taken = new Set((shapes.parts ?? []).map((part) => part.id));
	const wanted = new Set(referenceIds.filter((id) => !taken.has(id)));
	const references = shown?.id === shapes.id ? (shown.parts ?? []).filter((part) => wanted.has(part.id)) : [];
	return {
		shapes: references.length > 0 ? { ...shapes, parts: [...(shapes.parts ?? []), ...references] } : shapes,
		referenceIds: references.map((part) => part.id),
	};
}
