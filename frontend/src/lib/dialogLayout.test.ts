import { describe, expect, it } from 'vitest';
import {
  clampOffset,
  clampSize,
  loadSize,
  MIN_VISIBLE_PX,
  parseSize,
  saveSize,
  serializeSize,
  sizeStorageKey,
  type StoredSize,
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

describe('size serialisation', () => {
  it('round-trips a resized dialog', () => {
    const size: StoredSize = { w: 640, h: 520 };
    expect(parseSize(serializeSize(size))).toEqual(size);
  });

  it('round-trips an unresized dialog', () => {
    const size: StoredSize = { w: null, h: null };
    expect(parseSize(serializeSize(size))).toEqual(size);
  });

  it('never writes a position', () => {
    expect(serializeSize({ w: 640, h: 520 })).toBe('{"w":640,"h":520}');
  });

  it('keeps the size from an entry written before positions were dropped', () => {
    expect(parseSize('{"x":-40,"y":12,"w":640,"h":520}')).toEqual({ w: 640, h: 520 });
  });

  it.each([
    ['null', null],
    ['empty', ''],
    ['not json', '{nope'],
    ['array', '[1,2,3,4]'],
    ['string', '"x"'],
    ['missing size keys', '{"x":1,"y":2}'],
    ['string dimension', '{"w":"640","h":520}'],
    ['negative width', '{"w":-5,"h":10}'],
    ['zero height', '{"w":5,"h":0}'],
    ['half a size', '{"w":500,"h":null}'],
    ['absurd width', '{"w":1e12,"h":520}'],
  ])('rejects malformed input: %s', (_name, raw) => {
    expect(parseSize(raw)).toBeNull();
  });
});

describe('storage helpers', () => {
  const key = sizeStorageKey('settings');

  it('prefixes keys with the slidercad convention', () => {
    expect(key).toBe('slidercad-dialog-size-settings');
  });

  it('saves and loads', () => {
    const storage = memoryStorage();
    saveSize(key, { w: 700, h: 500 }, storage);
    expect(loadSize(key, storage)).toEqual({ w: 700, h: 500 });
  });

  it('removes the entry when the dialog is back at its content size', () => {
    const storage = memoryStorage();
    saveSize(key, { w: 700, h: 500 }, storage);
    saveSize(key, { w: null, h: null }, storage);
    expect(storage.data.has(key)).toBe(false);
  });

  it('ignores corrupt stored values', () => {
    expect(loadSize(key, memoryStorage({ [key]: '{"w":"bad"}' }))).toBeNull();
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
    expect(loadSize(key, broken)).toBeNull();
    expect(() => saveSize(key, { w: 700, h: 500 }, broken)).not.toThrow();
  });
});
