/** The opacity the worker gives reference geometry whose model sets no colour. */
const DEFAULT_REFERENCE_OPACITY = 0.25;
/** And the colour. */
const DEFAULT_REFERENCE_COLOR = '#8c94a3';
export const DEFAULT_SHOW_REFERENCE_EDGES = true;
export const DEFAULT_REFERENCE_EDGE_OPACITY = 0.2;

/** A reference part as the Reference menu lists it, with what the model gives it. */
export interface ReferencePartInfo {
	id: string;
	name: string;
	color: string;
	defaultOpacity: number;
}

export function clampReferenceOpacity(value: number): number {
	if (!Number.isFinite(value)) return DEFAULT_REFERENCE_OPACITY;
	const clamped = Math.min(1.0, Math.max(0.05, value));
	return Math.round(clamped * 100) / 100;
}

/** The same opacity for every one of these parts, by part ID. */
export function uniformOpacities(partIds: string[], opacity: number): Record<string, number> {
	const opacities: Record<string, number> = {};
	for (const id of partIds) opacities[id] = opacity;
	return opacities;
}

/** The reference parts in a render's shapes, in the order of `referencePartIds`. */
export function extractReferenceParts(shapes: unknown, referencePartIds: string[]): ReferencePartInfo[] {
	const wanted = new Set(referencePartIds);
	const nodes = new Map<string, Record<string, unknown>>();
	const visit = (node: unknown): void => {
		if (!node || typeof node !== 'object') return;
		const shape = node as Record<string, unknown>;
		if (typeof shape.id === 'string' && wanted.has(shape.id)) nodes.set(shape.id, shape);
		if (Array.isArray(shape.parts)) shape.parts.forEach(visit);
	};
	visit(shapes);
	return referencePartIds.map((id) => {
		const { name, color, alpha } = nodes.get(id) ?? {};
		return {
			id,
			name: typeof name === 'string' && name ? name : id.slice(id.lastIndexOf('/') + 1),
			color: typeof color === 'string' && color ? color : DEFAULT_REFERENCE_COLOR,
			defaultOpacity: typeof alpha === 'number' ? alpha : DEFAULT_REFERENCE_OPACITY,
		};
	});
}

/** The opacity the model gives each of its reference parts, by part ID. */
export function modelReferenceOpacities(parts: ReferencePartInfo[]): Record<string, number> {
	return Object.fromEntries(parts.map(({ id, defaultOpacity }) => [id, defaultOpacity]));
}

/** The lowest and highest of a model's reference opacities, which differ when its parts do. */
export function referenceOpacityRange(opacities: Record<string, number>): { min: number; max: number } {
	const values = Object.values(opacities);
	if (values.length === 0) return { min: DEFAULT_REFERENCE_OPACITY, max: DEFAULT_REFERENCE_OPACITY };
	return { min: Math.min(...values), max: Math.max(...values) };
}

export function formatOpacityRange({ min, max }: { min: number; max: number }): string {
	const low = Math.round(min * 100);
	const high = Math.round(max * 100);
	return low === high ? `${low}%` : `${low}–${high}%`;
}

export function isReferenceDisplayCustomized(
	opacityOverridden: boolean,
	showEdges: boolean,
	edgeOpacity: number,
): boolean {
	return (
		opacityOverridden
		|| showEdges !== DEFAULT_SHOW_REFERENCE_EDGES
		|| Math.round(edgeOpacity * 100) !== Math.round(DEFAULT_REFERENCE_EDGE_OPACITY * 100)
	);
}
