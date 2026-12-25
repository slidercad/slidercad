import * as api from './api';
import {
	BUILT_IN_LAYOUTS,
	BUILT_IN_NAMES,
	isCollapsed,
	PANE_IDS,
	readArrangement,
	sameArrangement,
	type Arrangement,
	type NamedLayout,
} from './layout';
import { readStored, writeStored } from './storage';
import { studio } from './studioState.svelte';
import type { SavedLayout } from './types';
import { workspaceLayout } from './workspaceLayout.svelte';

const PICKED_STORAGE_KEY = 'slidercad-layout-name';

export function cleanLayoutName(name: string): string {
	return name.replace(/\s+/g, ' ').trim();
}

/** Names differ only when they do in more than case and spaces. */
export function sameLayoutName(a: string, b: string): boolean {
	return cleanLayoutName(a).toLowerCase() === cleanLayoutName(b).toLowerCase();
}

function sameCollapsed(a: Arrangement, b: Arrangement): boolean {
	return PANE_IDS.every((pane) => isCollapsed(a, pane) === isCollapsed(b, pane));
}

/** The title bar's layout menu: SliderCAD's own layouts, and the user's, which are kept in config.json. */
class Layouts {
	/** Which of its dialogs is open. */
	dialog = $state<'save' | 'manage' | null>(null);

	/**
	 * The user's own. One that cannot be read, has no name or has another's stays in the settings, but not in
	 * the menu: only a hand-edited config has those.
	 */
	saved = $derived.by<NamedLayout[]>(() => {
		const listed: NamedLayout[] = [];
		for (const { name, arrangement } of this.stored) {
			const readable = readArrangement(arrangement);
			if (!readable || !name || listed.some((layout) => sameLayoutName(layout.name, name))) continue;
			listed.push({ name, arrangement: readable });
		}
		return listed;
	});

	/** The last one picked or saved, by name. */
	private picked = $state(readStored(PICKED_STORAGE_KEY) ?? '');

	/**
	 * The one that has the panes where they are. Of several, one that also has the same collapsed, then the
	 * one picked: they may differ in sizes.
	 */
	inUse = $derived.by<NamedLayout | undefined>(() => {
		const matching = [...BUILT_IN_LAYOUTS, ...this.saved].filter((layout) =>
			sameArrangement(layout.arrangement, workspaceLayout.arrangement),
		);
		const exact = matching.filter((layout) => sameCollapsed(layout.arrangement, workspaceLayout.arrangement));
		const best = exact.length > 0 ? exact : matching;
		return best.find((layout) => layout.name === this.picked) ?? best[0];
	});

	/** The user's own layout picked last, also when the panes have been moved since. */
	lastSaved = $derived(this.saved.find((layout) => layout.name === this.picked));

	pick({ name, arrangement }: NamedLayout): void {
		workspaceLayout.setArrangement(arrangement);
		this.setPicked(name);
	}

	/** The user's own layout with a name, if there is one. */
	findSaved(name: string): SavedLayout | undefined {
		return this.stored.find((layout) => sameLayoutName(layout.name, name));
	}

	isBuiltIn(name: string): boolean {
		return BUILT_IN_NAMES.some((own) => sameLayoutName(own, name));
	}

	/** Saves the panes as they are, in place of the user's layout with that name if there is one. */
	async save(name: string): Promise<void> {
		const layout = { name, arrangement: workspaceLayout.arrangement };
		const replaced = this.findSaved(name);
		await this.store(
			replaced ? this.stored.map((other) => (other === replaced ? layout : other)) : [...this.stored, layout],
		);
		this.setPicked(name);
	}

	async rename(name: string, newName: string): Promise<void> {
		await this.store(this.stored.map((layout) => (layout.name === name ? { ...layout, name: newName } : layout)));
		if (this.picked === name) this.setPicked(newName);
	}

	async delete(name: string): Promise<void> {
		await this.store(this.stored.filter((layout) => layout.name !== name));
	}

	private stored = $derived<SavedLayout[]>($state.snapshot(studio.config.layouts) ?? []);

	private async store(layouts: SavedLayout[]): Promise<void> {
		await api.saveLayouts(layouts);
		studio.config = { ...studio.config, layouts };
	}

	private setPicked(name: string): void {
		this.picked = name;
		writeStored(PICKED_STORAGE_KEY, name);
	}
}

export const layouts = new Layouts();
