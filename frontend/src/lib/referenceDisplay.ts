/** The opacity the worker gives reference geometry whose model sets no colour. */
export const DEFAULT_REFERENCE_OPACITY = 0.25;
export const DEFAULT_SHOW_REFERENCE_EDGES = true;
export const DEFAULT_REFERENCE_EDGE_OPACITY = 0.2;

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

/** The opacity the model gives each of its reference parts, by part ID, read from a render's shapes. */
export function modelReferenceOpacities(shapes: unknown, referencePartIds: string[]): Record<string, number> {
	const opacities = uniformOpacities(referencePartIds, DEFAULT_REFERENCE_OPACITY);
	const visit = (node: unknown): void => {
		if (!node || typeof node !== 'object') return;
		const { id, alpha, parts } = node as Record<string, unknown>;
		if (typeof id === 'string' && id in opacities && typeof alpha === 'number') {
			opacities[id] = alpha;
		}
		if (Array.isArray(parts)) parts.forEach(visit);
	};
	visit(shapes);
	return opacities;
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
