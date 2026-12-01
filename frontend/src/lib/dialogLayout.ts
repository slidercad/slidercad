/**
 * Pure layout helpers for draggable / resizable dialogs (see DialogShell.svelte).
 *
 * A dialog is centred by the browser; the user's drag is stored as an offset
 * (`x`, `y`) from that centred position and applied as a CSS translate on the
 * <dialog> element. `w` / `h` are the panel's explicit size once the user has
 * resized it, or null while it still follows its content.
 */

export interface Offset {
  x: number;
  y: number;
}

export interface Size {
  w: number;
  h: number;
}

export interface Viewport {
  width: number;
  height: number;
}

export interface DialogLayout extends Offset {
  w: number | null;
  h: number | null;
}

/** How much of the dialog must stay on screen so it can always be grabbed again. */
export const MIN_VISIBLE_PX = 32;
/** Gap kept between a resized dialog and the viewport edge (matches the 2rem CSS caps). */
export const VIEWPORT_MARGIN_PX = 32;

const STORAGE_PREFIX = 'slidercad-dialog-layout-';
const MAX_ABS_PX = 100_000;

export function layoutStorageKey(name: string): string {
  return `${STORAGE_PREFIX}${name}`;
}

function clamp(value: number, min: number, max: number): number {
  // When the range is inverted (tiny viewport) prefer the lower bound.
  return Math.max(min, Math.min(value, Math.max(min, max)));
}

/**
 * Keeps a dragged dialog reachable: its top edge may not leave the viewport, and
 * at least `minVisible` px of it must remain inside on every other side.
 */
export function clampOffset(
  offset: Offset,
  size: Size,
  viewport: Viewport,
  minVisible: number = MIN_VISIBLE_PX
): Offset {
  const centreLeft = (viewport.width - size.w) / 2;
  const centreTop = (viewport.height - size.h) / 2;
  return {
    x: clamp(offset.x, minVisible - size.w - centreLeft, viewport.width - minVisible - centreLeft),
    y: clamp(offset.y, -centreTop, viewport.height - minVisible - centreTop),
  };
}

/** True when the dialog would not intersect the viewport at all. */
export function isFullyOffscreen(offset: Offset, size: Size, viewport: Viewport): boolean {
  const left = (viewport.width - size.w) / 2 + offset.x;
  const top = (viewport.height - size.h) / 2 + offset.y;
  return (
    left + size.w <= 0 || left >= viewport.width || top + size.h <= 0 || top >= viewport.height
  );
}

/** Keeps a stored size between `min` and what fits in the viewport. */
export function clampSize(
  size: Size,
  viewport: Viewport,
  min: Size,
  margin: number = VIEWPORT_MARGIN_PX
): Size {
  return {
    w: clamp(size.w, min.w, viewport.width - margin),
    h: clamp(size.h, min.h, viewport.height - margin),
  };
}

export function serializeLayout(layout: DialogLayout): string {
  return JSON.stringify({ x: layout.x, y: layout.y, w: layout.w, h: layout.h });
}

function isCoordinate(v: unknown): v is number {
  return typeof v === 'number' && Number.isFinite(v) && Math.abs(v) <= MAX_ABS_PX;
}

function isDimension(v: unknown): v is number | null {
  return v === null || (isCoordinate(v) && v > 0);
}

/** Parses a stored layout; returns null for anything malformed. */
export function parseLayout(raw: string | null | undefined): DialogLayout | null {
  if (!raw) return null;
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return null;
  }
  if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed)) return null;
  const obj = parsed as Record<string, unknown>;
  if (!isCoordinate(obj.x) || !isCoordinate(obj.y)) return null;
  if (!('w' in obj) || !('h' in obj) || !isDimension(obj.w) || !isDimension(obj.h)) return null;
  // A size is only meaningful as a pair.
  if ((obj.w === null) !== (obj.h === null)) return null;
  return { x: obj.x, y: obj.y, w: obj.w, h: obj.h };
}

function defaultStorage(): Storage | null {
  try {
    return globalThis.localStorage ?? null;
  } catch {
    return null;
  }
}

export function loadLayout(
  key: string,
  storage: Pick<Storage, 'getItem'> | null = defaultStorage()
): DialogLayout | null {
  try {
    return parseLayout(storage?.getItem(key));
  } catch {
    return null;
  }
}

/** A layout equal to the default (centred, content-sized) is removed, not stored. */
export function saveLayout(
  key: string,
  layout: DialogLayout,
  storage: Pick<Storage, 'setItem' | 'removeItem'> | null = defaultStorage()
): void {
  try {
    if (layout.x === 0 && layout.y === 0 && layout.w === null && layout.h === null) {
      storage?.removeItem(key);
    } else {
      storage?.setItem(key, serializeLayout(layout));
    }
  } catch {
    // ignore storage errors
  }
}
