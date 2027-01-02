import { deepClone, paramsEqual } from './params';
import type { ParamsRecord } from './types';

/** What one undo step puts back: the values, presets, and variable links. */
export interface ParamSnapshot {
	params: ParamsRecord;
	selectedPresetKey: string;
	selectedComponentPresets: Record<string, string>;
	links: Record<string, string>;
}

/** Changes to the same thing this close together are one step: a slider drag, or quick nudges. */
export const COALESCE_MS = 1000;
const LIMIT = 100;

function sameSnapshot(a: ParamSnapshot, b: ParamSnapshot): boolean {
	return (
		a.selectedPresetKey === b.selectedPresetKey
		&& paramsEqual(a.params, b.params)
		&& paramsEqual(a.selectedComponentPresets, b.selectedComponentPresets)
		&& paramsEqual(a.links, b.links)
	);
}

function copy(s: ParamSnapshot): ParamSnapshot {
	return {
		params: deepClone(s.params),
		selectedPresetKey: s.selectedPresetKey,
		selectedComponentPresets: { ...s.selectedComponentPresets },
		links: { ...s.links },
	};
}

/**
 * Undo and redo for one model's parameters. The caller records the state just
 * before each change the user makes; undo hands back the state to restore.
 */
export class ParamHistory {
	private past: ParamSnapshot[] = [];
	private future: ParamSnapshot[] = [];
	private lastKey = '';
	private lastAt = Number.NEGATIVE_INFINITY;

	constructor(private readonly now: () => number = () => Date.now()) {}

	get canUndo(): boolean {
		return this.past.length > 0;
	}

	get canRedo(): boolean {
		return this.future.length > 0;
	}

	/**
	 * Records `before`, the state about to change. `key` names what is changing
	 * (a parameter path); a change to the same key within COALESCE_MS of the last
	 * one joins its step instead of starting a new one.
	 */
	record(before: ParamSnapshot, key = ''): void {
		const at = this.now();
		const joins = key !== '' && key === this.lastKey && at - this.lastAt < COALESCE_MS;
		this.lastKey = key;
		this.lastAt = at;
		this.future = [];
		if (joins) return;
		const last = this.past[this.past.length - 1];
		if (last && sameSnapshot(last, before)) return;
		this.past.push(copy(before));
		if (this.past.length > LIMIT) this.past.shift();
	}

	/** The state to restore, or null when there is nothing to undo. Steps that changed nothing are skipped. */
	undo(current: ParamSnapshot): ParamSnapshot | null {
		return this.step(this.past, this.future, current);
	}

	redo(current: ParamSnapshot): ParamSnapshot | null {
		return this.step(this.future, this.past, current);
	}

	clear(): void {
		this.past = [];
		this.future = [];
		this.lastKey = '';
	}

	/** Rewrites every recorded link referencing `oldName` to `newName` across past and future stacks. */
	renameLink(oldName: string, newName: string): void {
		if (!oldName || !newName || oldName === newName) return;
		for (const stack of [this.past, this.future]) {
			for (const snap of stack) {
				for (const [path, linked] of Object.entries(snap.links)) {
					if (linked === oldName) snap.links[path] = newName;
				}
			}
		}
	}

	/** Removes every recorded link referencing `name` across past and future stacks. */
	removeLink(name: string): void {
		if (!name) return;
		for (const stack of [this.past, this.future]) {
			for (const snap of stack) {
				for (const [path, linked] of Object.entries(snap.links)) {
					if (linked === name) delete snap.links[path];
				}
			}
		}
	}

	private step(from: ParamSnapshot[], to: ParamSnapshot[], current: ParamSnapshot): ParamSnapshot | null {
		this.lastKey = '';
		let target = from.pop();
		while (target && sameSnapshot(target, current)) target = from.pop();
		if (!target) return null;
		to.push(copy(current));
		return target;
	}
}
