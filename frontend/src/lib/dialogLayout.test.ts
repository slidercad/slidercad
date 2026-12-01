import { describe, expect, it } from 'vitest';
import {
  clampOffset,
  clampSize,
  isFullyOffscreen,
  layoutStorageKey,
  loadLayout,
  MIN_VISIBLE_PX,
  parseLayout,
  saveLayout,
  serializeLayout,
  type DialogLayout,
} from './dialogLayout';

const viewport = { width: 1200, height: 800 };
const size = { w: 600, h: 400 };

function memoryStorage(initial: Record<string, string> = {}) {
  const data = new Map(Object.entries(initial));
  return {
    data,
    getItem: (k: string) => data.get(k) ?? null,
    setItem: (k: string, v: string) => void data.set(k, v),
    removeItem: (k: string) => void data.delete(k),
  };
}

describe('clampOffset', () => {
  it('leaves an on-screen offset untouched', () => {
    expect(clampOffset({ x: 120, y: -80 }, size, viewport)).toEqual({ x: 120, y: -80 });
  });

  it('never lets the top edge leave the viewport', () => {
    // Centred top is 200, so -200 puts the top edge at 0.
    expect(clampOffset({ x: 0, y: -5000 }, size, viewport).y).toBe(-200);
  });

  it('keeps at least MIN_VISIBLE_PX of the dialog on the right and left', () => {
    const right = clampOffset({ x: 5000, y: 0 }, size, viewport);
    // Left edge may sit at viewport.width - MIN_VISIBLE_PX.
    expect((viewport.width - size.w) / 2 + right.x).toBe(viewport.width - MIN_VISIBLE_PX);

    const left = clampOffset({ x: -5000, y: 0 }, size, viewport);
    // Right edge may sit at MIN_VISIBLE_PX.
    expect((viewport.width - size.w) / 2 + left.x + size.w).toBe(MIN_VISIBLE_PX);
  });

  it('keeps the header reachable at the bottom', () => {
    const r = clampOffset({ x: 0, y: 5000 }, size, viewport);
    expect((viewport.height - size.h) / 2 + r.y).toBe(viewport.height - MIN_VISIBLE_PX);
  });

  it('does not throw or return NaN for a viewport smaller than the dialog', () => {
    const r = clampOffset({ x: 10, y: 10 }, { w: 900, h: 900 }, { width: 300, height: 300 });
    expect(Number.isFinite(r.x)).toBe(true);
    expect(Number.isFinite(r.y)).toBe(true);
  });
});

describe('isFullyOffscreen', () => {
  it('is false for a centred dialog and a partly visible one', () => {
    expect(isFullyOffscreen({ x: 0, y: 0 }, size, viewport)).toBe(false);
    expect(isFullyOffscreen({ x: 500, y: 0 }, size, viewport)).toBe(false);
  });

  it('is true once the rect no longer intersects the viewport', () => {
    expect(isFullyOffscreen({ x: 5000, y: 0 }, size, viewport)).toBe(true);
    expect(isFullyOffscreen({ x: -5000, y: 0 }, size, viewport)).toBe(true);
    expect(isFullyOffscreen({ x: 0, y: 5000 }, size, viewport)).toBe(true);
    expect(isFullyOffscreen({ x: 0, y: -5000 }, size, viewport)).toBe(true);
  });
});

describe('clampSize', () => {
  const min = { w: 400, h: 300 };

  it('keeps a valid size', () => {
    expect(clampSize({ w: 700, h: 500 }, viewport, min)).toEqual({ w: 700, h: 500 });
  });

  it('shrinks to fit the viewport minus the margin', () => {
    expect(clampSize({ w: 5000, h: 5000 }, viewport, min)).toEqual({ w: 1168, h: 768 });
  });

  it('enforces the minimum', () => {
    expect(clampSize({ w: 10, h: 10 }, viewport, min)).toEqual(min);
  });
});

describe('layout serialisation', () => {
  it('round-trips a layout', () => {
    const layout: DialogLayout = { x: -40, y: 12.5, w: 640, h: 520 };
    expect(parseLayout(serializeLayout(layout))).toEqual(layout);
  });

  it('round-trips an unresized layout', () => {
    const layout: DialogLayout = { x: 10, y: 20, w: null, h: null };
    expect(parseLayout(serializeLayout(layout))).toEqual(layout);
  });

  it.each([
    ['null', null],
    ['empty', ''],
    ['not json', '{nope'],
    ['array', '[1,2,3,4]'],
    ['string', '"x"'],
    ['missing y', '{"x":1,"w":null,"h":null}'],
    ['missing size keys', '{"x":1,"y":2}'],
    ['string coordinate', '{"x":"1","y":2,"w":null,"h":null}'],
    ['negative width', '{"x":1,"y":2,"w":-5,"h":10}'],
    ['zero height', '{"x":1,"y":2,"w":5,"h":0}'],
    ['half a size', '{"x":1,"y":2,"w":500,"h":null}'],
    ['absurd offset', '{"x":1e12,"y":2,"w":null,"h":null}'],
  ])('rejects malformed input: %s', (_name, raw) => {
    expect(parseLayout(raw)).toBeNull();
  });
});

describe('storage helpers', () => {
  const key = layoutStorageKey('settings');

  it('prefixes keys with the slidercad convention', () => {
    expect(key).toBe('slidercad-dialog-layout-settings');
  });

  it('saves and loads', () => {
    const storage = memoryStorage();
    saveLayout(key, { x: 5, y: 6, w: 700, h: 500 }, storage);
    expect(loadLayout(key, storage)).toEqual({ x: 5, y: 6, w: 700, h: 500 });
  });

  it('removes the entry when the layout is back at the default', () => {
    const storage = memoryStorage();
    saveLayout(key, { x: 5, y: 6, w: null, h: null }, storage);
    saveLayout(key, { x: 0, y: 0, w: null, h: null }, storage);
    expect(storage.data.has(key)).toBe(false);
  });

  it('ignores corrupt stored values', () => {
    expect(loadLayout(key, memoryStorage({ [key]: '{"x":"bad"}' }))).toBeNull();
  });

  it('survives a throwing storage', () => {
    const broken = {
      getItem: () => {
        throw new Error('blocked');
      },
      setItem: () => {
        throw new Error('blocked');
      },
      removeItem: () => {
        throw new Error('blocked');
      },
    };
    expect(loadLayout(key, broken)).toBeNull();
    expect(() => saveLayout(key, { x: 1, y: 1, w: null, h: null }, broken)).not.toThrow();
  });
});
