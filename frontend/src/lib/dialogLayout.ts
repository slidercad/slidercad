/**
 * Pure layout helpers for draggable / resizable dialogs (see DialogShell.svelte).
 *
 * A dialog is centred by the browser; a drag is held as an offset (`x`, `y`)
 * from that centred position and applied as a CSS translate on the <dialog>
 * element. The offset lasts as long as the dialog is open and is never stored:
 * a modal always reopens centred on the window. Only the size is remembered —
 * `w` / `h` are the panel's explicit size once the user has resized it, or null
 * while it still follows its content.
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

/** The part of a dialog's geometry that is worth remembering between opens. */
export interface StoredSize {
  w: number | null;
  h: number | null;
}

/** How much of the dialog must stay on screen so it can always be grabbed again. */
export const MIN_VISIBLE_PX = 32;
/** Gap kept between a resized dialog and the viewport edge (matches the 2rem CSS caps). */
export const VIEWPORT_MARGIN_PX = 32;

const STORAGE_PREFIX = 'slidercad-dialog-size-';
const MAX_ABS_PX = 100_000;

export function sizeStorageKey(name: string): string {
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

export function serializeSize(size: StoredSize): string {
  return JSON.stringify({ w: size.w, h: size.h });
}

function isCoordinate(v: unknown): v is number {
  return typeof v === 'number' && Number.isFinite(v) && Math.abs(v) <= MAX_ABS_PX;
}

function isDimension(v: unknown): v is number | null {
  return v === null || (isCoordinate(v) && v > 0);
}

/** Parses a stored size; returns null for anything malformed. */
export function parseSize(raw: string | null | undefined): StoredSize | null {
  if (!raw) return null;
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return null;
  }
  if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed)) return null;
  const obj = parsed as Record<string, unknown>;
  if (!('w' in obj) || !('h' in obj) || !isDimension(obj.w) || !isDimension(obj.h)) return null;
  // A size is only meaningful as a pair.
  if ((obj.w === null) !== (obj.h === null)) return null;
  return { w: obj.w, h: obj.h };
}

function defaultStorage(): Storage | null {
  try {
    return globalThis.localStorage ?? null;
  } catch {
    return null;
  }
}

export function loadSize(
  key: string,
  storage: Pick<Storage, 'getItem'> | null = defaultStorage()
): StoredSize | null {
  try {
    return parseSize(storage?.getItem(key));
  } catch {
    return null;
  }
}

/** A content-sized dialog is the default, so it is removed rather than stored. */
export function saveSize(
  key: string,
  size: StoredSize,
  storage: Pick<Storage, 'setItem' | 'removeItem'> | null = defaultStorage()
): void {
  try {
    if (size.w === null && size.h === null) {
      storage?.removeItem(key);
    } else {
      storage?.setItem(key, serializeSize(size));
    }
  } catch {
    // ignore storage errors
  }
}
