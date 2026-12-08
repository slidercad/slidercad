export const DEFAULT_REFERENCE_OPACITY = 0.25;
export const DEFAULT_SHOW_REFERENCE_EDGES = true;
export const DEFAULT_REFERENCE_EDGE_OPACITY = 0.2;

export function clampReferenceOpacity(value: number): number {
  if (!Number.isFinite(value)) return DEFAULT_REFERENCE_OPACITY;
  const clamped = Math.min(1.0, Math.max(0.05, value));
  return Math.round(clamped * 100) / 100;
}

export function isReferenceDisplayCustomized(
  opacity: number,
  showEdges: boolean,
  edgeOpacity: number
): boolean {
  return (
    Math.round(opacity * 100) !== Math.round(DEFAULT_REFERENCE_OPACITY * 100) ||
    showEdges !== DEFAULT_SHOW_REFERENCE_EDGES ||
    Math.round(edgeOpacity * 100) !== Math.round(DEFAULT_REFERENCE_EDGE_OPACITY * 100)
  );
}
