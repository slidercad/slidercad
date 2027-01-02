import { describe, expect, it } from 'vitest';
import { COALESCE_MS, ParamHistory, type ParamSnapshot } from './paramHistory';

function snap(width: number, preset = 'base', links: Record<string, string> = {}): ParamSnapshot {
	return { params: { width }, selectedPresetKey: preset, selectedComponentPresets: {}, links };
}

function clock() {
	let t = 0;
	return { now: () => t, advance: (ms: number) => (t += ms) };
}

describe('ParamHistory', () => {
	it('undoes and redoes one change at a time', () => {
		const c = clock();
		const h = new ParamHistory(c.now);
		h.record(snap(10));
		c.advance(5000);
		h.record(snap(20), 'height');
		expect(h.undo(snap(30))).toEqual(snap(20));
		expect(h.undo(snap(20))).toEqual(snap(10));
		expect(h.undo(snap(10))).toBeNull();
		expect(h.redo(snap(10))).toEqual(snap(20));
		expect(h.redo(snap(20))).toEqual(snap(30));
		expect(h.canRedo).toBe(false);
	});

	it('joins quick changes to the same parameter into one step', () => {
		const c = clock();
		const h = new ParamHistory(c.now);
		for (const w of [10, 11, 12, 13]) {
			h.record(snap(w), 'width');
			c.advance(COALESCE_MS / 4);
		}
		expect(h.undo(snap(14))).toEqual(snap(10));
		expect(h.canUndo).toBe(false);
	});

	it('starts a new step after a pause or for another parameter', () => {
		const c = clock();
		const h = new ParamHistory(c.now);
		h.record(snap(10), 'width');
		c.advance(COALESCE_MS + 1);
		h.record(snap(11), 'width');
		h.record(snap(12), 'height');
		expect(h.undo(snap(13))).toEqual(snap(12));
		expect(h.undo(snap(12))).toEqual(snap(11));
		expect(h.undo(snap(11))).toEqual(snap(10));
	});

	it('drops redo once a new change is made', () => {
		const h = new ParamHistory(clock().now);
		h.record(snap(10));
		h.undo(snap(20));
		expect(h.canRedo).toBe(true);
		h.record(snap(10));
		expect(h.canRedo).toBe(false);
	});

	it('skips steps that would change nothing', () => {
		const h = new ParamHistory(clock().now);
		h.record(snap(10));
		h.record(snap(10, 'small'));
		// Re-selecting the preset already shown records the same state twice; one undo is enough.
		h.record(snap(10, 'small'));
		expect(h.undo(snap(10, 'small'))).toEqual(snap(10));
	});

	it('keeps its own copies', () => {
		const h = new ParamHistory(clock().now);
		const before = snap(10, 'base', { width: 'wall_t' });
		h.record(before);
		(before.params as { width: number }).width = 99;
		before.links.width = 'other';
		expect(h.undo(snap(20))).toEqual(snap(10, 'base', { width: 'wall_t' }));
	});

	it('restores variable links on undo and redo after unlinking or editing', () => {
		const c = clock();
		const h = new ParamHistory(c.now);
		const linked = snap(10, 'base', { width: 'wall_t' });
		const unlinkedSameValue = snap(10, 'base', {});
		const editedValue = snap(12, 'base', {});

		// Unlinking while keeping the same numeric value is still a distinct undoable step.
		h.record(linked, 'width');
		c.advance(COALESCE_MS + 1);
		h.record(unlinkedSameValue, 'width');

		expect(h.undo(editedValue)).toEqual(unlinkedSameValue);
		expect(h.undo(unlinkedSameValue)).toEqual(linked);
		expect(h.redo(linked)).toEqual(unlinkedSameValue);
		expect(h.redo(unlinkedSameValue)).toEqual(editedValue);
	});

	it('rewrites and removes variable links across both past and future stacks', () => {
		const c = clock();
		const h = new ParamHistory(c.now);
		h.record(snap(10, 'base', { width: 'gap', depth: 'other' }), 'width');
		c.advance(COALESCE_MS + 1);
		h.record(snap(20, 'base', { depth: 'other' }), 'width');
		// Undo once so `future` holds a snapshot with `gap` as well.
		h.undo(snap(15, 'base', { width: 'gap' }));

		h.updateLinks(({ links }) => (links.width === 'gap' ? { ...links, width: 'clearance' } : links));
		expect(h.undo(snap(20, 'base', { depth: 'other' }))?.links).toEqual({ width: 'clearance', depth: 'other' });
		expect(h.redo(snap(10, 'base', { width: 'clearance', depth: 'other' }))?.links).toEqual({ depth: 'other' });
		expect(h.redo(snap(20, 'base', { depth: 'other' }))?.links).toEqual({ width: 'clearance' });

		// Move back one step so both past and future contain `clearance`, then remove it.
		h.undo(snap(15, 'base', { width: 'clearance' }));
		h.updateLinks(({ links }) =>
			Object.fromEntries(Object.entries(links).filter(([, link]) => link !== 'clearance')),
		);
		expect(h.undo(snap(20, 'base', { depth: 'other' }))?.links).toEqual({ depth: 'other' });
		expect(h.redo(snap(10, 'base', { depth: 'other' }))?.links).toEqual({ depth: 'other' });
		expect(h.redo(snap(20, 'base', { depth: 'other' }))?.links).toEqual({});
	});
});
